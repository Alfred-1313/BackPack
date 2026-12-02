package webui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestNetSpeedPreparesMissingSysctlWithoutOverwritingSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sysctl.conf")
	if err := prepareNetSpeedSysctl(path); err != nil {
		t.Fatal(err)
	}
	content := []byte("net.ipv4.ip_forward=1\n")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareNetSpeedSysctl(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != string(content) {
		t.Fatal("existing sysctl settings were overwritten")
	}
}

func TestNetSpeedKeepsRealCommandFailures(t *testing.T) {
	for _, line := range []string{
		"wget: unable to resolve host address 'raw.githubusercontent.com'",
		"ERROR 404: Not Found.",
		"sysctl: setting key \"net.core.default_qdisc\": Invalid argument",
		"dpkg: error processing archive kernel.deb (--install):",
		"/bin/bash: make: command not found",
		"E: Could not get lock /var/lib/dpkg/lock",
		"[错误] BBR kernel is unsupported",
	} {
		if got := netSpeedFailure("Starting\n\x1b[31m" + line + "\x1b[0m\nBBR started successfully!\n"); got != line {
			t.Errorf("lost actual error %q: %q", line, got)
		}
	}
	for _, line := range []string{"No errors reported", "0 failed checks", "Building successfully", "make: Entering directory '/build'", "6. 使用暴力BBR魔改版加速(不支持部分系统)"} {
		if got := netSpeedFailure(line); got != "" {
			t.Errorf("marked successful or menu output as a failure: %q", got)
		}
	}
}

func TestNetSpeedRejectsInvalidStartBeforeRunningAnything(t *testing.T) {
	s := &server{}
	r := httptest.NewRequest(http.MethodPost, "/api/network/netspeed", strings.NewReader(`{"action":"start","answer":"4\nreboot"}`))
	w := httptest.NewRecorder()
	s.handleNetSpeed(w, r)
	if w.Code != http.StatusBadRequest || s.netSpeed.cancel != nil {
		t.Fatalf("invalid selection was accepted: HTTP %d", w.Code)
	}
}

func TestNetSpeedLogLimitPreservesUnicode(t *testing.T) {
	j := &netSpeedRunner{}
	j.appendLocked(strings.Repeat("中", netSpeedLogLimit))
	if len(j.state.Output) > netSpeedLogLimit || !utf8.ValidString(j.state.Output) || !j.state.Omitted {
		t.Fatal("bounded log lost its Unicode boundary")
	}
}

func TestNetSpeedAutomaticallySelectsTheOriginalMenu(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("pseudo-terminals require Linux")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	j := &netSpeedRunner{choice: "11", pendingChoice: "11", cancel: cancel}
	// Match Bash read -p in the supplied tcp.sh. A split write reproduces
	// prompts arriving across PTY reads.
	script := []byte("printf '请输入数字 [0-'; sleep 0.05; read -p '11]:' choice; printf '\\nChosen=%s\\n' \"$choice\"; exit 1\n")
	code, err := j.executeScript(ctx, script)
	if err != nil || code != 1 || !strings.Contains(j.state.Output, "Chosen=11") || j.pendingChoice != "" {
		t.Fatalf("could not run the selected menu action: code=%d err=%v log=%s", code, err, j.state.Output)
	}
}

func TestNetSpeedDisplayOmitsMenusAndTranslatesMessages(t *testing.T) {
	raw := "[BackPack] Downloaded.\n TCP加速 一键安装管理脚本 [v1.4.0]\n4. 使用BBR加速\n 当前状态: 已安装 BBR\n请输入数字 [0-11]:\n4\n[信息]BBR启动成功！\nsysctl: Invalid argument\n"
	got := netSpeedDisplay(raw)
	if strings.Contains(got, "TCP加速") || strings.Contains(got, "使用BBR") || strings.Contains(got, "请输入") {
		t.Fatal("CLI menu leaked into the installation log")
	}
	if !strings.Contains(got, "[INFO]BBR activation command finished.") || !strings.Contains(got, "sysctl: Invalid argument") {
		t.Fatalf("lost translated output or original errors: %s", got)
	}
}

func TestNetSpeedDefersRebootUntilInstallationCompletes(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("pseudo-terminals require Linux")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	j := &netSpeedRunner{choice: "1", pendingChoice: "1", cancel: cancel}
	script := []byte("read -p '请输入数字 [0-11]:' choice; read -p '需要重启VPS后，才能开启BBR，是否现在重启 ? [Y/n] :' answer; printf '\\nReboot answer=%s\\n' \"$answer\"\n")
	code, err := j.executeScript(ctx, script)
	if err != nil || code != 0 || !j.state.RebootRequired || !strings.Contains(j.state.Output, "Reboot answer=n") {
		t.Fatalf("reboot was not deferred: %d %v %s", code, err, j.state.Output)
	}
}

func TestNetSpeedKeepsErrorsEvenWhenScriptExitsZero(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("pseudo-terminals require Linux")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	j := &netSpeedRunner{choice: "4", pendingChoice: "4", cancel: cancel}
	script := []byte("read -p '请输入数字 [0-11]:' choice; printf '\\nsysctl: Invalid argument\\n[信息]BBR启动成功！\\n'; exit 0\n")
	code, err := j.executeScript(ctx, script)
	if err != nil || code != 0 || j.failure != "sysctl: Invalid argument" {
		t.Fatalf("lost error before upstream success: %d %v %q", code, err, j.failure)
	}
}

func TestNetSpeedRebootRequiresCompletedInstallation(t *testing.T) {
	oldPath := netSpeedStatePath
	netSpeedStatePath = filepath.Join(t.TempDir(), "netspeed.json")
	defer func() { netSpeedStatePath = oldPath }()
	previous := scheduleNetSpeedReboot
	defer func() { scheduleNetSpeedReboot = previous }()
	calls := 0
	scheduleNetSpeedReboot = func() error { calls++; return nil }
	s := &server{}
	s.netSpeed.state = netSpeedState{ID: 5, Phase: "running"}
	post := func() int {
		r := httptest.NewRequest(http.MethodPost, "/api/network/netspeed", strings.NewReader(`{"action":"reboot","id":5}`))
		w := httptest.NewRecorder()
		s.handleNetSpeed(w, r)
		return w.Code
	}
	if post() != http.StatusConflict || calls != 0 {
		t.Fatal("a running installation could reboot")
	}
	s.netSpeed.state.Phase = "finished"
	if post() != http.StatusConflict || calls != 0 {
		t.Fatal("a historical result without a reboot offer could reboot")
	}
	s.netSpeed.state.RebootOffered = true
	if post() != http.StatusOK || calls != 1 || s.netSpeed.state.Phase != "rebooting" {
		t.Fatal("explicit reboot was not scheduled")
	}
	if post() != http.StatusConflict || calls != 1 {
		t.Fatal("repeated reboot scheduled another job")
	}
}

func TestNetSpeedOffersOptionalRebootAfterSuccessfulInstallation(t *testing.T) {
	result := netSpeedState{Phase: "finished"}
	offerNetSpeedReboot(&result, "4")
	if !canRebootNetSpeed(result) || result.RebootRequired || result.Phase != "finished" {
		t.Fatalf("BBR activation should offer an optional reboot: %+v", result)
	}
	for _, tc := range []struct{ phase, choice string }{{"failed", "4"}, {"stopped", "6"}, {"finished", "9"}, {"finished", "11"}} {
		result := netSpeedState{Phase: tc.phase}
		offerNetSpeedReboot(&result, tc.choice)
		if canRebootNetSpeed(result) {
			t.Errorf("unexpected reboot offer after %s action %s", tc.phase, tc.choice)
		}
	}
}

func TestNetSpeedRemoteTokensCarryOnlyTheSelectedAction(t *testing.T) {
	commands := netSpeedPeerCommands()
	if len(commands) != 10 {
		t.Fatalf("expected a command for each panel action, got %d", len(commands))
	}
	for choice, command := range commands {
		token, ok := strings.CutPrefix(command, "sudo backpack network netspeed apply '")
		token, closed := strings.CutSuffix(token, "'")
		parsed, err := parseNetSpeedToken(token)
		if !ok || !closed || err != nil || parsed != choice {
			t.Fatalf("command %q did not carry choice %s: %q, %v", command, choice, parsed, err)
		}
	}
	for _, invalid := range []string{"", "bp-netspeed://2.AQQ", "bp-netspeed://1.AQs", "bp-netspeed://1.AQA", "bp-netspeed://1.AQQ; reboot"} {
		if _, err := parseNetSpeedToken(invalid); err == nil {
			t.Errorf("accepted invalid TCP acceleration token %q", invalid)
		}
	}
}

func TestNetSpeedResultsSurvivePanelRestart(t *testing.T) {
	oldPath := netSpeedStatePath
	netSpeedStatePath = filepath.Join(t.TempDir(), "netspeed.json")
	defer func() { netSpeedStatePath = oldPath }()
	j := &netSpeedRunner{choice: "4", loaded: true, state: netSpeedState{ID: 3, Phase: "finished", Output: "BBR enabled"}}
	j.rememberLocked()
	next := &netSpeedRunner{}
	next.loadLocked()
	if next.choice != "4" || next.state.ID != 3 || next.results["4"].Output != "BBR enabled" {
		t.Fatal("installation result was lost after reopening the panel")
	}
	next.state.Phase = "running"
	next.saveLocked()
	restarted := &netSpeedRunner{}
	restarted.loadLocked()
	if restarted.state.Phase != "failed" {
		t.Fatal("interrupted installation appeared to be still running")
	}
}

func TestNetSpeedClosesReturnedMenus(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("pseudo-terminals require Linux")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	j := &netSpeedRunner{choice: "8", pendingChoice: "8", cancel: cancel}
	script := []byte("read -p '请输入数字 [0-11]:' choice; printf '\\nInstallation finished\\n'; read -p '请输入数字 [0-11]:' final; printf '\\nClosed=%s\\n' \"$final\"; exit 1\n")
	code, err := j.executeScript(ctx, script)
	if err != nil || code != 1 || !j.menuExit || j.choice != "8" || !strings.Contains(j.state.Output, "Closed=11") {
		t.Fatalf("installer remained at its CLI menu: %d %v %s", code, err, j.state.Output)
	}
}

func TestNetSpeedChecksKernelBeforeRunningLegacyActions(t *testing.T) {
	modules := func(name string) bool { return name == "tcp_bbr" }
	blocked := netSpeedCompatibility("6.8.0-31-generic", "cubic", []string{"reno", "cubic"}, "ID=ubuntu\nVERSION_ID=\"24.04\"", true, modules)
	for _, choice := range []string{"1", "3", "5", "6", "7", "8"} {
		if blocked[choice] == "" {
			t.Errorf("expected action %s to have a compatibility explanation", choice)
		}
	}
	if blocked["4"] != "" || blocked["2"] != "" || blocked["10"] != "" {
		t.Fatalf("preflight rejected an available action: %v", blocked)
	}
	loaded := netSpeedCompatibility("4.14.129-bbrplus", "bbrplus", []string{"bbrplus"}, "ID=ubuntu\nVERSION_ID=18.04", true, func(string) bool { return false })
	if loaded["7"] != "" || loaded["5"] != "" || loaded["6"] != "" || loaded["3"] != "" {
		t.Fatalf("preflight rejected an action on a compatible setup: %v", loaded)
	}
}

func TestNetSpeedExposesOnlyInstallerErrorsForFailedJob(t *testing.T) {
	state := netSpeedState{Phase: "failed", Output: "Starting installer\n/bin/sh: gcc-4.9: not found\n/bin/sh: gcc-4.9: not found\nmake: build failed: missing compiler\n[BackPack 00:00:00 UTC] The script reported an error: gcc-4.9 not found"}
	details := netSpeedErrorDetails(state)
	if len(details) != 2 || details[0] != "/bin/sh: gcc-4.9: not found" || !strings.HasPrefix(details[1], "make: build failed:") {
		t.Fatalf("wrong installation error details: %v", details)
	}
	state.Phase = "finished"
	if got := netSpeedErrorDetails(state); len(got) != 0 {
		t.Fatalf("a completed job exposed error details: %v", got)
	}
}
