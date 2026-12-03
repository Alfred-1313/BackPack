package webui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHostToolLocationAndConfirmation(t *testing.T) {
	tests := []struct {
		request       hostToolRequest
		iran, allowed bool
	}{
		{hostToolRequest{Tool: "optimizer", Action: "run"}, true, false},
		{hostToolRequest{Tool: "optimizer", Action: "run", Confirm: true}, false, true},
		{hostToolRequest{Tool: "speedtest", Action: "install"}, false, false},
		{hostToolRequest{Tool: "speedtest", Action: "servers"}, true, false},
		{hostToolRequest{Tool: "speedtest", Action: "run", Confirm: true, ServerID: 42}, true, true},
		{hostToolRequest{Tool: "benchmark", Action: "run"}, false, true},
		{hostToolRequest{Tool: "benchmark", Action: "run", Network: true, Confirm: true}, false, false},
		{hostToolRequest{Tool: "benchmark", Action: "run", Network: true, Confirm: true}, true, true},
	}
	for _, tc := range tests {
		if got := hostToolAllowed(tc.request, tc.iran) == nil; got != tc.allowed {
			t.Errorf("action %+v in Iran=%t: allowed=%t, want %t", tc.request, tc.iran, got, tc.allowed)
		}
	}
}

func TestBenchmarkMetadataErrorsStayOutOfResults(t *testing.T) {
	fixture := `_blue() { printf '%s' "$1"; }
_red() { printf '%s' "$1"; }
ipv4_info() {
  org="$(${ip_check_cmd} http://ipinfo.io/org)"
  if [[ -n "$org" ]]; then echo "Organization: $org"; else echo "No ISP detected"; fi
}
ipv4_info
echo 'Disk benchmark finished'
`
	script := prepareHostBenchmark([]byte(fixture), false)
	for _, tc := range []struct{ curl, want string }{
		{`curl() { printf '<html><h1>403 Forbidden</h1></html>'; }`, "Location lookup unavailable"},
		{`curl() { return 22; }`, "Location lookup unavailable"},
		{`curl() { printf 'Example ISP'; }`, "Organization: Example ISP"},
	} {
		out, err := exec.Command("bash", "-c", tc.curl+"\n"+string(script)).CombinedOutput()
		if err != nil || !strings.Contains(string(out), tc.want) || strings.Contains(string(out), "<html>") ||
			!strings.Contains(string(out), "Disk benchmark finished") {
			t.Fatalf("metadata result %q: %v", out, err)
		}
	}
}

func TestHostToolOutputPreservesLogLines(t *testing.T) {
	jobs := hostToolJobs{states: map[string]hostToolState{"benchmark": {Tool: "benchmark"}}}
	out := hostToolOutput{jobs: &jobs, tool: "benchmark"}
	for _, part := range []string{"CPU: example\r\n", "\033[32mDisk: 184 MB/s\033[0m\n", "Finished\n"} {
		if _, err := io.WriteString(out, part); err != nil {
			t.Fatal(err)
		}
	}
	if got := netSpeedText(jobs.states["benchmark"].Output); got != "CPU: example\nDisk: 184 MB/s\nFinished\n" {
		t.Fatalf("log formatting changed: %q", got)
	}
}

func TestHostToolRejectsOptimizerTokenBeforeExecution(t *testing.T) {
	if err := UbuntuOptimizerCommand(context.Background(), []string{"apply", optimizerToken + " extra"}, strings.NewReader("yes\n"), io.Discard); err == nil || !strings.Contains(err.Error(), "Invalid optimizer token") {
		t.Fatalf("got %v", err)
	}
}

func TestHostToolOptimizerStopRemainsBusyUntilTheJobEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &server{hostTools: hostToolJobs{
		active: "optimizer", cancel: cancel,
		states: map[string]hostToolState{"optimizer": {Phase: "running"}},
	}}
	request := func(tool string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		s.handleHostTools(response, httptest.NewRequest(http.MethodPost, "/api/host-tools?tool="+tool,
			strings.NewReader(`{"action":"stop"}`)))
		return response
	}
	if r := request("benchmark"); r.Code != http.StatusConflict || ctx.Err() != nil {
		t.Fatalf("the wrong stop request reached the optimizer: %d", r.Code)
	}
	for range 2 {
		if r := request("optimizer"); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"phase":"stopping"`) {
			t.Fatalf("stop request: %d %s", r.Code, r.Body)
		}
	}
	if ctx.Err() != context.Canceled || s.hostTools.active != "optimizer" || s.hostTools.states["optimizer"].CanReboot {
		t.Fatal("the optimizer must remain the active job until it stops at a checkpoint")
	}
}

func TestUbuntuOptimizerStopWaitsForAptAndSkipsRemainingSteps(t *testing.T) {
	dir := t.TempDir()
	fixture := `apt() {
  printf 'apt %s\n' "$*"
  if [[ "$*" == "-y upgrade" ]]; then
    touch upgrading
    while [[ ! -e proceed ]]; do sleep 0.01; done
    touch transaction_finished
  fi
}
complete_update() {
  apt update
  apt -y upgrade
  apt -y dist-upgrade
}
check_if_running_as_root() { :; }
fix_dns() { :; }
check_ubuntu() { :; }
installations() { touch next_stage; }
enable_packages() { :; }
swap_maker() { :; }
enable_ipv6_support() { :; }
remove_old_sysctl() { :; }
sysctl_optimizations() { :; }
remove_old_ssh_conf() { :; }
update_sshd_conf() { :; }
limits_optimizations() { :; }
ufw_optimizations() { :; }
# RUN BABY, RUN
check_if_running_as_root
fix_dns
check_ubuntu
complete_update
installations
enable_packages
swap_maker
enable_ipv6_support
remove_old_sysctl
sysctl_optimizations
remove_old_ssh_conf
update_sshd_conf
limits_optimizations
ufw_optimizations
# Outro
`
	script, err := prepareUbuntuOptimizer(fixture)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "optimizer.sh")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gate := filepath.Join(dir, "proceed")
	defer os.WriteFile(gate, nil, 0600)
	done := make(chan error, 1)
	var log strings.Builder
	go func() { done <- runUbuntuOptimizerScript(ctx, dir, path, &log) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "upgrading")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture never reached its package transaction")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		t.Fatalf("stopped during the package transaction: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected a cooperative stop, got %v with output %q", err, log.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the optimizer did not stop after the package transaction")
	}
	if _, err := os.Stat(filepath.Join(dir, "transaction_finished")); err != nil {
		t.Fatalf("apt did not finish: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "next_stage")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("optimizer ran its next stage: %v", err)
	}
	if !strings.Contains(log.String(), "Stopped at a safe point") || strings.Contains(log.String(), "dist-upgrade") {
		t.Fatalf("unexpected output: %s", log.String())
	}
}
