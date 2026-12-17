package webui

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/backpack/backpack/internal/app"
)

const (
	netSpeedURL      = "https://raw.githubusercontent.com/Chikage0o0/Linux-NetSpeed/351f4c53e5153c511de4e737ff54e35c73abb1a5/tcp.sh"
	netSpeedSHA256   = "427b7e97c25404dfde248549975474f84ca7d50f38319744a05a0fb2bf37afcb"
	netSpeedLogLimit = 64 << 10
)

// netSpeedRunner keeps one local run and its recent output across panel visits.
// Closing the browser must not interrupt an apt or kernel operation.
type netSpeedRunner struct {
	mu            sync.Mutex
	state         netSpeedState
	cancel        context.CancelFunc
	pty           *os.File
	choice        string
	pendingChoice string
	failure       string
	menuExit      bool
	transient     bool
	loaded        bool
	results       map[string]netSpeedState
}

type netSpeedState struct {
	ID              uint64                   `json:"id"`
	Phase           string                   `json:"phase"`
	Stage           string                   `json:"stage"`
	Prompt          string                   `json:"prompt"`
	Output          string                   `json:"output"`
	ErrorDetails    []string                 `json:"errorDetails,omitempty"`
	Omitted         bool                     `json:"omitted"`
	ServerTime      int64                    `json:"serverTime"`
	Started         int64                    `json:"started"`
	Updated         int64                    `json:"updated"`
	Finished        int64                    `json:"finished"`
	Message         string                   `json:"message"`
	BBRChoices      []string                 `json:"bbrChoices,omitempty"`
	BootKernels     []string                 `json:"bootKernels,omitempty"`
	BBRActive       bool                     `json:"bbrActive"`
	XanRunning      bool                     `json:"xanRunning"`
	TargetKernel    string                   `json:"targetKernel,omitempty"`
	BBRVersion      string                   `json:"bbrVersion,omitempty"`
	Congestion      string                   `json:"congestion"`
	Kernel          string                   `json:"kernel"`
	Qdisc           string                   `json:"qdisc"`
	Choice          string                   `json:"choice"`
	RebootRequired  bool                     `json:"rebootRequired"`
	Results         map[string]netSpeedState `json:"results,omitempty"`
	RebootOffered   bool                     `json:"rebootOffered,omitempty"`
	PeerCommands    map[string]string        `json:"peerCommands,omitempty"`
	BlockedActions  map[string]string        `json:"blockedActions,omitempty"`
	RestoreDefaults *netSpeedRestore         `json:"restoreDefaults,omitempty"`
	BootID          string                   `json:"bootID,omitempty"`
}

var netSpeedStatePath = filepath.Join(app.ConfigDir, "netspeed.json")

func netSpeedBootID() string {
	raw, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(raw))
}

func (j *netSpeedRunner) saveLocked() {
	if j.transient {
		return
	}
	data, err := json.Marshal(struct {
		State   netSpeedState            `json:"state"`
		Results map[string]netSpeedState `json:"results"`
	}{j.state, j.results})
	if err == nil {
		err = app.WriteFileAtomic(netSpeedStatePath, data, 0600)
	}
	if err != nil {
		j.noteLocked("Could not save this installation result: " + err.Error())
	}
}

// Do not let an SSH command silently replace a selection awaiting reboot.
func lockNetSpeedCLI() (*os.File, error) {
	lock, err := lockNetSpeed()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(netSpeedStatePath)
	var saved struct {
		State netSpeedState `json:"state"`
	}
	if err == nil && json.Unmarshal(data, &saved) == nil && pendingBBRBoot(saved.State, netSpeedBootID()) {
		lock.Close()
		return nil, errors.New("A kernel change is pending. Reboot or cancel the switch in TCP acceleration first.")
	}
	return lock, nil
}

func pendingBBRBoot(s netSpeedState, boot string) bool {
	return (s.Choice == switchKernel || s.Choice == bbr3Action) && (s.Phase == "reboot-required" || s.Phase == "rebooting") && (boot == "" || s.BootID == "" || s.BootID == boot)
}

func (j *netSpeedRunner) loadLocked() {
	if j.loaded {
		return
	}
	j.loaded = true
	data, err := os.ReadFile(netSpeedStatePath)
	if err != nil {
		return
	}
	var saved struct {
		State   netSpeedState            `json:"state"`
		Results map[string]netSpeedState `json:"results"`
	}
	if len(data) > 1<<20 || json.Unmarshal(data, &saved) != nil {
		return
	}
	j.state, j.results = saved.State, saved.Results
	j.choice = j.state.Choice
	for choice, result := range j.results {
		j.results[choice] = netSpeedAfterRestart(result)
	}
	j.state = netSpeedAfterRestart(j.state)
	j.saveLocked()
}

func netSpeedAfterRestart(state netSpeedState) netSpeedState {
	switch state.Phase {
	case "downloading", "running", "stopping":
		state.Phase, state.Message = "failed", "The installation was interrupted by a panel or server restart. Check the server before retrying."
		state.Finished = time.Now().Unix()
	case "rebooting", "reboot-required":
		if boot := netSpeedBootID(); boot != "" && state.BootID != "" && boot != state.BootID {
			raw, _ := os.ReadFile("/proc/sys/kernel/osrelease")
			kernel := strings.TrimSpace(string(raw))
			expected := map[string]string{"1": "4.11.8", "2": "4.14.129"}
			state.Phase, state.Message = "finished", "Server reboot completed. Running Linux "+kernel+"."
			if version := expected[state.Choice]; version != "" && !strings.HasPrefix(kernel, version) {
				state.Phase, state.Message = "failed", "The server rebooted but did not load the installed kernel. Running Linux "+kernel+"."
			}
			if state.Choice == bbr3Action || state.Choice == switchKernel {
				if state.Choice == switchKernel && stockKernel(state.TargetKernel) {
					if netSpeedCongestion() != "bbr" || !probeTCP("bbr") {
						state.Phase, state.Message = "failed", "Booted Linux "+kernel+". Enable BBR on the running kernel."
					} else {
						state.Message = "BBR is active on Linux " + kernel + "."
					}
				} else {
					state.Phase, state.Message = bbrBootResult(kernel, runningBBRVersion(), netSpeedCongestion())
				}
				if state.TargetKernel != "" && kernel != state.TargetKernel {
					state.Phase, state.Message = "failed", "Expected Linux "+state.TargetKernel+". Running "+kernel+". Check the selected GRUB entry."
				}
			}
			state.RebootRequired, state.RebootOffered = false, false
		} else if state.Phase == "rebooting" {
			state.Phase, state.Message = "finished", "The server has not completed the requested reboot. You can retry when ready."
			if state.RebootRequired {
				state.Phase = "reboot-required"
			}
		}
	}
	return state
}

func netSpeedCongestion() string {
	raw, _ := os.ReadFile("/proc/sys/net/ipv4/tcp_congestion_control")
	return strings.TrimSpace(string(raw))
}

func netSpeedKernel() string {
	raw, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.TrimSpace(string(raw))
}

func netSpeedModuleAvailable(name string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "modinfo", "-n", name).Run() == nil || exec.CommandContext(ctx, "modprobe", "-n", name).Run() == nil
}

var netSpeedEscape = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")
var netSpeedControls = regexp.MustCompile("[\\x00-\\x08\\x0b\\x0c\\x0e-\\x1f\\x7f]")

// The upstream script prints success even after failed wget, dpkg and sysctl
// commands. Preserve their actual failure instead of trusting its final exit.
var netSpeedError = regexp.MustCompile(`(?im)(^|\n)([^\n]*(error[ :]|failed:|failed to |cannot |can't |permission denied|operation not permitted|unable to |no such file|not found|not supported|invalid argument|errors were encountered|dpkg: error|^E: |错误)[^\n]*)`)

func netSpeedFailure(output string) string {
	if m := netSpeedError.FindStringSubmatch(netSpeedText(output)); len(m) > 2 {
		return strings.TrimSpace(m[2])
	}
	return ""
}

func netSpeedErrorDetails(state netSpeedState) []string {
	if state.Phase != "failed" {
		return nil
	}
	var details []string
	for _, line := range strings.Split(state.Output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[BackPack ") || !netSpeedError.MatchString(line) || slices.Contains(details, line) {
			continue
		}
		details = append(details, line)
		if len(details) == 8 {
			break
		}
	}
	return details
}

func netSpeedText(s string) string {
	s = netSpeedEscape.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return netSpeedControls.ReplaceAllString(strings.ReplaceAll(s, "\r", "\n"), "")
}

// Keep the script unchanged on disk. Translate its presentation and omit its
// CLI menu, whose options are exposed by the panel's tabs.
var netSpeedEnglish = strings.NewReplacer(
	"本脚本不支持当前系统", "This operating system is unsupported:",
	"BBRplus内核不支持当前系统", "BBRplus kernel does not support this operating system:",
	"BBR内核不支持当前系统", "BBR kernel does not support this operating system:",
	"Lotsever不支持当前系统", "LotServer does not support this operating system:",
	"检测到 内核 数量不正确，请检查 !", "Unexpected kernel package count. Check the installed kernels.",
	"重启VPS后，请重新运行脚本开启", "After reboot, enable",
	"魔改版BBR启动成功！", "Modified BBR activation command finished.",
	"BBRplus启动成功！", "BBRplus activation command finished.",
	"BBR启动成功！", "BBR activation command finished.",
	"清除加速完成。", "Acceleration settings removed.",
	"需要重启VPS后，才能生效系统优化配置，是否现在重启 ? [Y/n] :", "System tuning completed. Reboot now? [Y/n]",
	"需要重启VPS后，才能开启", "A reboot is required to enable ",
	"，是否现在重启 ? [Y/n] :", ". Reboot now? [Y/n]",
	"VPS 重启中...", "Reboot requested.",
	"检测到 ", "Detected ",
	" 个其余内核，开始卸载...", " other kernel packages. Removing them...",
	"开始卸载 ", "Removing ",
	" 内核卸载完成，继续...", " kernel package removed.",
	" 内核...", " kernel package...",
	"卸载 ", "Removed ",
	"内核卸载完毕，继续...", "Kernel package removal finished.",
	" 找不到，请检查.", " could not be found.",
	"[信息]", "[INFO]", "[错误]", "[ERROR]", "[注意]", "[NOTICE]",
	"BBR魔改版", "modified BBR",
)

func netSpeedDisplay(output string) string {
	var lines []string
	menu := false
	for _, line := range strings.Split(netSpeedText(output), "\n") {
		if strings.Contains(line, "TCP加速") {
			menu = true
		}
		if strings.Contains(line, "请输入数字 [0-11]:") {
			menu = false
			continue
		}
		if menu || strings.TrimSpace(line) == "" {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && n >= 0 && n <= 11 {
			continue // terminal echo of the selected menu option
		}
		lines = append(lines, netSpeedEnglish.Replace(line))
	}
	return strings.Join(lines, "\n")
}

func netSpeedPrompt(s string) string {
	lines := strings.TrimSpace(netSpeedText(s))
	line := lines[strings.LastIndexByte(lines, '\n')+1:]
	switch {
	case strings.HasSuffix(line, "请输入数字 [0-11]:"):
		return "menu"
	case strings.Contains(line, "重启") && strings.HasSuffix(line, "[Y/n] :"):
		return "reboot"
	case strings.HasSuffix(line, "[Y/n]"), strings.HasSuffix(line, "[y/N]"),
		strings.HasSuffix(line, "[y/n]"), strings.HasSuffix(line, "(yes/no)"):
		return "confirm"
	}
	return ""
}

func (j *netSpeedRunner) appendLocked(out string) {
	j.state.Output += out
	if len(j.state.Output) > netSpeedLogLimit {
		j.state.Output = j.state.Output[len(j.state.Output)-netSpeedLogLimit:]
		for len(j.state.Output) > 0 && !utf8.RuneStart(j.state.Output[0]) {
			j.state.Output = j.state.Output[1:]
		}
		j.state.Omitted = true
	}
	j.state.Updated = time.Now().Unix()
}

func (j *netSpeedRunner) noteLocked(message string) {
	j.appendLocked(fmt.Sprintf("\n[BackPack %s UTC] %s\n", time.Now().UTC().Format("15:04:05"), message))
}

func (j *netSpeedRunner) snapshotLocked() netSpeedState {
	state := j.state
	state.Output = netSpeedDisplay(state.Output)
	state.ErrorDetails = netSpeedErrorDetails(state)
	state.ServerTime = time.Now().Unix()
	state.Congestion = netSpeedCongestion()
	state.BBRVersion = runningBBRVersion()
	state.Kernel = netSpeedKernel()
	state.BootKernels = kernelChoices(state.Kernel)
	state.BBRActive = isBBR(state.Congestion)
	state.XanRunning = xanKernel.MatchString(state.Kernel)
	state.BlockedActions = make(map[string]string)
	state.BBRChoices = currentBBRChoices(registeredTCP(), probeTCP)
	if state.BBRVersion != "3" && !(state.Choice == bbr3Action && j.cancel != nil) {
		if _, err := bbr3Preflight(); err != nil {
			state.BlockedActions[bbr3Action] = err.Error()
		}
	}
	state.Qdisc = netSpeedQdisc()
	if state.Congestion != "" && state.Qdisc != "" {
		content, _ := os.ReadFile(netSpeedTCPPath)
		restore := netSpeedRestorePreview(string(content), state.Kernel, netSpeedTCPDefaults{state.Congestion, state.Qdisc})
		state.RestoreDefaults = &restore
	}
	state.Choice = j.choice
	state.PeerCommands = verifiedPeerCommands(state)
	state.Results = make(map[string]netSpeedState, len(j.results))
	for choice, result := range j.results {
		result.Output = netSpeedDisplay(result.Output)
		result.ErrorDetails = netSpeedErrorDetails(result)
		state.Results[choice] = result
	}
	return state
}

func fetchNetSpeed(ctx context.Context, url, expected string) ([]byte, error) {
	return fetchVerifiedHostAsset(ctx, url, expected, 256<<10)
}

func fetchVerifiedHostAsset(ctx context.Context, url, expected string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Download server returned %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit || fmt.Sprintf("%x", sha256.Sum256(data)) != expected {
		return nil, errors.New("the download did not match the expected SHA-256")
	}
	return data, nil
}

func (j *netSpeedRunner) run(ctx context.Context) {
	code, err := j.execute(ctx)
	j.mu.Lock()
	defer j.mu.Unlock()
	defer j.cancel()
	j.cancel, j.pty = nil, nil
	if code == 1 && j.menuExit {
		code = 0 // upstream option 11 deliberately exits with status 1
	}
	j.state.Finished = time.Now().Unix()
	j.state.Prompt = ""
	if err == nil && (code == 0 || code == 1 && j.choice == "11") {
		j.state.Stage = "verify"
	}
	switch {
	case ctx.Err() != nil && !(j.choice == bbr3Action && j.state.Phase == "running"):
		j.state.Phase, j.state.Message = "stopped", "The run was interrupted. Review the log for any changes already applied."
	case err != nil:
		j.state.Phase, j.state.Message = "failed", err.Error()
	case code == 1 && j.choice == "11":
		j.state.Phase, j.state.Message = "finished", "Linux-NetSpeed menu closed."
	case j.failure != "":
		j.state.Phase, j.state.Message = "failed", "The script reported an error: "+netSpeedEnglish.Replace(j.failure)
	case code != 0:
		j.state.Phase, j.state.Message = "failed", fmt.Sprintf("tcp.sh exited with code %d.", code)
	default:
		j.state.Phase = "finished"
		switch j.choice {
		case bbr3Action, switchKernel:
			j.state.Phase, j.state.RebootRequired = "reboot-required", true
			if j.choice == switchKernel {
				j.state.Message = "Restart into Linux " + j.state.TargetKernel + " to use BBR. The current kernel stays active until restart."
			}
		case disableBBR:
			j.state.Message = "BBR is off. New TCP connections use " + netSpeedCongestion() + "."
		case removeXan:
			j.state.Message = "Removed XanMod " + j.state.TargetKernel + ". The running kernel was kept."
		case cancelBoot:
			delete(j.results, bbr3Action)
			delete(j.results, switchKernel)
			j.state.Message = "Kept the current kernel and its TCP settings."
		case "9":
			j.state.Message = fmt.Sprintf("TCP defaults restored. TCP: %s. Queue: %s.", netSpeedCongestion(), netSpeedQdisc())
		case prepareBBR:
			j.state.Message = "Kernel modules checked. Choose a BBR algorithm."
		case "4", "5", "6", "7", "bbr2-native", "bbr3-native":
			expected := netSpeedAlgorithms[j.choice]
			if actual := netSpeedCongestion(); actual != expected || !probeTCP(expected) {
				j.state.Phase, j.state.Message = "failed", fmt.Sprintf("The kernel did not switch to %s. Current algorithm: %s.", expected, actual)
			} else {
				j.state.Message = fmt.Sprintf("The kernel reports %s as the active TCP congestion algorithm.", expected)
			}
		default:
			j.state.Message = "tcp.sh exited with code 0. Review the output for details."
		}
		offerNetSpeedReboot(&j.state, j.choice)
	}
	if j.choice == cancelBoot && j.state.Phase == "failed" {
		// A failed cancellation keeps the pending selection and can be retried.
		for _, id := range []string{switchKernel, bbr3Action} {
			if previous := j.results[id]; previous.Phase == "reboot-required" && previous.TargetKernel == j.state.TargetKernel {
				j.state.Choice, j.choice = id, id
				j.state.Phase, j.state.RebootRequired = "reboot-required", true
				j.state.Message = "Could not cancel the switch. " + j.state.Message
				break
			}
		}
	}
	j.noteLocked(j.state.Message)
	j.rememberLocked()
}

func offerNetSpeedReboot(state *netSpeedState, choice string) {
	if state.Phase != "finished" {
		return
	}
	if state.RebootRequired {
		state.Phase, state.Message = "reboot-required", "The script completed. Reboot to load the new kernel or finish applying the settings."
		return
	}
	state.RebootOffered = choice == "10"
}

func canRebootNetSpeed(state netSpeedState) bool {
	return state.Phase == "reboot-required" || state.Phase == "finished" && state.RebootOffered
}

func netSpeedActionStatus(choice string) (active bool, reason string) {
	if choice == bbr3Action {
		if _, err := bbr3Preflight(); err != nil {
			return false, err.Error()
		}
		return false, ""
	}
	if choice == prepareBBR || choice == "9" || choice == "10" {
		return false, ""
	}
	name := netSpeedAlgorithms[choice]
	if name == "" {
		return false, "This legacy installer has been retired. Choose a supported BBR in TCP acceleration."
	}
	if choice == "4" && !slices.Contains(registeredTCP(), name) {
		return false, ""
	} // legacy CLI can load tcp_bbr on demand
	if !slices.Contains(currentBBRChoices(registeredTCP(), probeTCP), choice) {
		return false, "This kernel cannot use the selected BBR algorithm."
	}
	return name == netSpeedCongestion(), ""
}

func (j *netSpeedRunner) beginLocked(parent context.Context, choice string) context.Context {
	ctx, cancel := context.WithCancel(parent)
	j.cancel = cancel
	j.choice, j.pendingChoice, j.failure = choice, choice, ""
	j.menuExit = false
	j.state = netSpeedState{ID: j.state.ID + 1, Phase: "downloading", Stage: "download", Started: time.Now().Unix(), Choice: choice, BootID: netSpeedBootID()}
	if choice == bbr3Action {
		j.noteLocked("Preparing the signed XanMod kernel packages.")
	} else if choice == prepareBBR || choice == switchKernel || choice == removeXan || choice == cancelBoot {
		j.state.Phase, j.state.Stage = "running", "run"
		j.noteLocked(map[string]string{prepareBBR: "Checking TCP modules for the running kernel.", switchKernel: "Checking the boot entry.", removeXan: "Checking XanMod packages.", cancelBoot: "Restoring the current boot selection."}[choice])
	} else if netSpeedNativeTCP(choice) {
		j.state.Phase, j.state.Stage = "running", "run"
		j.noteLocked("Applying and saving TCP defaults.")
	} else {
		j.noteLocked("Downloading the pinned Linux-NetSpeed v1.4.0 script from GitHub.")
	}
	j.saveLocked()
	return ctx
}

func (j *netSpeedRunner) rememberLocked() {
	if j.results == nil {
		j.results = make(map[string]netSpeedState)
	}
	j.state.Choice = j.choice
	if j.choice != "" {
		j.results[j.choice] = j.state
	}
	j.saveLocked()
}

func (j *netSpeedRunner) execute(ctx context.Context) (int, error) {
	switch j.choice {
	case switchKernel:
		return 0, switchBBRKernel(j.state.TargetKernel)
	case removeXan:
		return 0, removeXanMod(ctx, j.state.TargetKernel)
	case cancelBoot:
		return 0, cancelKernelSwitch()
	}
	if j.choice == bbr3Action {
		return 0, j.installXanMod(ctx)
	}
	if j.choice == prepareBBR {
		return 0, prepareCurrentBBR(ctx)
	}
	if netSpeedNativeTCP(j.choice) {
		return 0, j.applyTCPDefaults(ctx)
	}
	data, err := fetchNetSpeed(ctx, netSpeedURL, netSpeedSHA256)
	if err != nil {
		return 0, fmt.Errorf("download tcp.sh: %w", err)
	}
	j.mu.Lock()
	j.noteLocked("SHA-256 verified. Opening the Linux-NetSpeed menu.")
	j.state.Stage = "run"
	j.mu.Unlock()

	// Newer Debian installations can omit this file. tcp.sh edits it with
	// sed before appending settings, so prepare the expected input first.
	if j.choice != "11" {
		if err := prepareNetSpeedSysctl("/etc/sysctl.conf"); err != nil {
			return 0, fmt.Errorf("prepare sysctl.conf: %w", err)
		}
	}
	return j.executeScript(ctx, data)
}

func prepareNetSpeedSysctl(path string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return file.Close()
}

func (j *netSpeedRunner) executeScript(ctx context.Context, data []byte) (int, error) {
	dir, err := os.MkdirTemp("", "backpack-netspeed-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "tcp.sh")
	if err := os.WriteFile(path, data, 0600); err != nil {
		return 0, err
	}
	// The original Bash script defaults to reboot on a blank answer and on
	// some failed reads. Keep reboot a separate, deliberate console action.
	const launcher = "reboot() { printf '\\n[BackPack] Reboot requested; reboot manually from the server console.\\n'; }; export -f reboot; exec /bin/bash \"$1\""
	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", launcher, "linux-netspeed", path)
	cmd.Dir = dir
	cmd.Env = []string{
		"HOME=/root", "LANG=C.UTF-8", "LC_ALL=C.UTF-8", "TERM=xterm",
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	pty, err := startPTY(cmd, 30, 100)
	if err != nil {
		return 0, fmt.Errorf("start tcp.sh: %w", err)
	}
	defer pty.Close()
	j.mu.Lock()
	j.pty = pty
	if ctx.Err() == nil {
		j.state.Phase = "running"
	}
	j.mu.Unlock()

	drained := make(chan struct{})
	go func() {
		defer close(drained)
		buf := make([]byte, 4096)
		for {
			n, err := pty.Read(buf)
			if n > 0 {
				j.mu.Lock()
				j.appendLocked(string(buf[:n]))
				out := j.state.Output
				if j.choice != "" && j.pendingChoice == "" && j.failure == "" {
					j.failure = netSpeedFailure(out[max(0, len(out)-8192):])
				}
				j.state.Prompt = netSpeedPrompt(out[max(0, len(out)-512):])
				if j.state.Prompt == "reboot" {
					j.state.RebootRequired = true
					// Finish verification first, then let the operator reboot
					// explicitly from the panel after the process has exited.
					if _, err := io.WriteString(pty, "n\n"); err != nil {
						j.failure = "Could not defer the script's reboot request."
						j.cancel()
					}
					j.state.Prompt = ""
					j.noteLocked("A reboot is required. Waiting for the installation to finish.")
				}
				if j.state.Prompt == "menu" && j.pendingChoice != "" {
					answer := j.pendingChoice
					j.pendingChoice = ""
					if _, err := io.WriteString(pty, answer+"\n"); err != nil {
						j.failure = "Could not send the selected action to tcp.sh."
						j.cancel()
					} else {
						j.state.Prompt = ""
						j.noteLocked("Selected menu option " + answer + ".")
					}
				} else if j.state.Prompt == "menu" && j.choice != "" && !j.menuExit {
					// LotServer returns to start_menu after its installer. The
					// selected action is finished, so close that menu as well.
					j.menuExit = true
					j.state.Prompt = ""
					if _, err := io.WriteString(pty, "11\n"); err != nil {
						j.failure = "Could not close the completed installer."
						j.cancel()
					}
				}
				j.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	err = cmd.Wait()
	select {
	case <-drained:
	case <-time.After(time.Second):
		_ = pty.Close()
		<-drained
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return 0, err
}

var scheduleNetSpeedReboot = func() error {
	return exec.Command("systemd-run", "--quiet", "--collect",
		"--unit=backpack-netspeed-reboot", "--on-active=5s", "systemctl", "reboot").Run()
}

func allowedNetSpeedAnswer(prompt, answer string) bool {
	switch prompt {
	case "menu":
		n, err := strconv.Atoi(answer)
		return err == nil && n >= 1 && n <= 11 && answer == strconv.Itoa(n)
	case "reboot":
		return answer == "n"
	case "confirm":
		return answer == "y" || answer == "n"
	}
	return false
}

func (s *server) handleNetSpeed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if bearer(r) != "" {
		http.Error(w, "Linux-NetSpeed requires a signed-in browser session", http.StatusForbidden)
		return
	}
	j := &s.netSpeed
	var body struct {
		Action string `json:"action"`
		ID     uint64 `json:"id"`
		Answer string `json:"answer"`
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "send one Linux-NetSpeed action", http.StatusBadRequest)
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	j.mu.Lock()
	defer j.mu.Unlock()
	j.loadLocked()
	if r.Method == http.MethodGet {
		writeJSON(w, j.snapshotLocked())
		return
	}
	switch body.Action {
	case disableBBR, switchKernel, removeXan, cancelBoot:
		if j.cancel != nil || j.state.Phase == "rebooting" || body.ID != j.state.ID || runtime.GOOS != "linux" || os.Geteuid() != 0 {
			http.Error(w, "Refresh TCP acceleration and review the current settings.", http.StatusConflict)
			return
		}
		pending := j.state.Phase == "reboot-required" && (j.choice == switchKernel || j.choice == bbr3Action)
		current := netSpeedKernel()
		ok := false
		switch body.Action {
		case disableBBR:
			ok = body.Answer == netSpeedCongestion() && isBBR(body.Answer)
		case switchKernel:
			ok = (stockKernel(current) && xanKernel.MatchString(body.Answer) || xanKernel.MatchString(current) && stockKernel(body.Answer)) && slices.Contains(kernelChoices(current), body.Answer)
		case removeXan:
			ok = stockKernel(current) && xanKernel.MatchString(body.Answer) && slices.Contains(kernelChoices(current), body.Answer)
		case cancelBoot:
			ok = body.Answer == j.state.TargetKernel && body.Answer != ""
		}
		if !ok || pending != (body.Action == cancelBoot) {
			http.Error(w, "The selected kernel or TCP setting changed. Refresh and retry.", http.StatusConflict)
			return
		}
		lease, err := lockNetSpeed()
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		ctx := j.beginLocked(context.Background(), body.Action)
		if body.Action != disableBBR {
			j.state.TargetKernel = body.Answer
			j.saveLocked()
		}
		go func() { defer lease.Close(); j.run(ctx) }()
	case "start", "install-bbr3", "prepare-bbr":
		if j.results[bbr3Action].Phase == "reboot-required" || j.results[switchKernel].Phase == "reboot-required" {
			http.Error(w, "Reboot into the installed kernel before changing TCP settings.", http.StatusConflict)
			return
		}
		if j.cancel != nil || j.state.Phase == "rebooting" {
			http.Error(w, "Linux-NetSpeed is already running or the server is about to reboot", http.StatusConflict)
			return
		}
		if body.Action == "install-bbr3" {
			if body.Answer != bbr3Action || body.ID != j.state.ID || j.results[bbr3Action].Phase == "reboot-required" || runningBBRVersion() == "3" {
				http.Error(w, "Review the current kernel status before installing BBRv3", http.StatusConflict)
				return
			}
		} else if body.Action == prepareBBR {
			if body.Answer != prepareBBR || body.ID != j.state.ID {
				http.Error(w, "Review the current kernel before setup", http.StatusConflict)
				return
			}
		} else if body.Answer != "9" && body.Answer != "10" && netSpeedAlgorithms[body.Answer] == "" {
			http.Error(w, "Choose an action from the Linux-NetSpeed menu", http.StatusBadRequest)
			return
		}
		if runtime.GOOS != "linux" || os.Geteuid() != 0 {
			http.Error(w, "Linux-NetSpeed requires root on Linux", http.StatusServiceUnavailable)
			return
		}
		lease, err := lockNetSpeed()
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if body.Action == "start" && body.Answer == "4" && !slices.Contains(registeredTCP(), "bbr") {
			lease.Close()
			http.Error(w, "Prepare BBR for the current kernel first.", http.StatusConflict)
			return
		}
		active, reason := netSpeedActionStatus(body.Answer)
		if active || reason != "" {
			lease.Close()
			if reason != "" {
				http.Error(w, reason, http.StatusUnprocessableEntity)
			} else {
				writeJSON(w, j.snapshotLocked())
			}
			return
		}
		parent := s.ctx
		if parent == nil {
			parent = context.Background()
		}
		ctx := j.beginLocked(parent, body.Answer)
		go func() {
			defer lease.Close()
			j.run(ctx)
		}()
	case "reboot":
		target := j.state
		if body.ID != target.ID {
			target = netSpeedState{}
			for _, result := range j.results {
				if result.ID == body.ID {
					target = result
					break
				}
			}
		}
		if j.cancel != nil || !canRebootNetSpeed(target) || j.state.Phase == "rebooting" || target.ID != j.state.ID ||
			target.BootID != "" && target.BootID != netSpeedBootID() {
			http.Error(w, "No installation on this boot is waiting for a reboot decision", http.StatusConflict)
			return
		}
		lease, err := lockNetSpeed()
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		defer lease.Close()
		if err := scheduleNetSpeedReboot(); err != nil {
			http.Error(w, "Could not schedule the server reboot: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		j.state, j.choice = target, target.Choice
		j.state.RebootRequired = target.Phase == "reboot-required"
		j.state.Phase = "rebooting"
		j.state.Message = "Server reboot scheduled in 5 seconds."
		j.noteLocked(j.state.Message)
		j.rememberLocked()
	case "answer":
		if body.ID != j.state.ID || j.state.Phase != "running" || j.pty == nil || j.state.Prompt == "menu" || !allowedNetSpeedAnswer(j.state.Prompt, body.Answer) {
			http.Error(w, "The script is no longer waiting for that answer. Check the current prompt.", http.StatusConflict)
			return
		}
		if _, err := io.WriteString(j.pty, body.Answer+"\n"); err != nil {
			http.Error(w, "Could not send the answer to tcp.sh", http.StatusConflict)
			return
		}
		if j.state.Prompt == "menu" {
			j.choice = body.Answer
			j.noteLocked("Selected menu option " + body.Answer + ".")
		}
		j.state.Prompt = ""
	case "stop":
		if body.ID != j.state.ID || j.cancel == nil || j.state.Finished != 0 {
			http.Error(w, "That run is no longer active", http.StatusConflict)
			return
		}
		if (j.choice == bbr3Action || j.choice == prepareBBR || j.choice == switchKernel || j.choice == removeXan || j.choice == cancelBoot || j.choice == disableBBR) && j.state.Phase == "running" {
			http.Error(w, "Package installation has started. Wait for verification.", http.StatusConflict)
			return
		}
		j.state.Phase = "stopping"
		j.state.Prompt = ""
		j.cancel()
	default:
		http.Error(w, "unknown Linux-NetSpeed action", http.StatusBadRequest)
		return
	}
	writeJSON(w, j.snapshotLocked())
}
