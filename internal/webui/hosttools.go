package webui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/backpack/backpack/internal/utils/subproc"
)

const optimizerToken = "bp-ubuntu-optimize://1.aa65754d"
const optimizerCommand = "sudo backpack network optimizer apply '" + optimizerToken + "'"

type hostToolRequest struct {
	Tool     string "json:\"tool\""
	Action   string "json:\"action\""
	ServerID uint32 "json:\"serverId,omitempty\""
	Confirm  bool   "json:\"confirm,omitempty\""
	Network  bool   "json:\"network,omitempty\""
}

type hostToolState struct {
	Tool             string          "json:\"tool\""
	Action           string          "json:\"action\""
	Phase            string          "json:\"phase\""
	Output           string          "json:\"output\""
	Error            string          "json:\"error,omitempty\""
	Started          int64           "json:\"started,omitempty\""
	Servers          []speedtestHost "json:\"servers,omitempty\""
	NetworkAvailable bool            `json:"networkAvailable"`
	CanReboot        bool            "json:\"canReboot,omitempty\""
	Installed        bool            "json:\"installed,omitempty\""
	Command          string          "json:\"command,omitempty\""
}

type hostToolJobs struct {
	mu     sync.Mutex
	states map[string]hostToolState
	active string
	cancel context.CancelFunc
}

type hostToolOutput struct {
	jobs *hostToolJobs
	tool string
}

func (w hostToolOutput) Write(data []byte) (int, error) {
	w.jobs.mu.Lock()
	defer w.jobs.mu.Unlock()
	state := w.jobs.states[w.tool]
	state.Output += string(data)
	if len(state.Output) > 32<<10 {
		state.Output = state.Output[len(state.Output)-(32<<10):]
	}
	w.jobs.states[w.tool] = state
	return len(data), nil
}

func validHostTool(tool string) bool {
	return tool == "optimizer" || tool == "speedtest" || tool == "benchmark"
}

func hostToolAllowed(req hostToolRequest, iran bool) error {
	switch req.Tool {
	case "optimizer":
		if req.Action == "run" && req.Confirm {
			return nil
		}
	case "speedtest":
		if !iran {
			return errors.New("Speedtest runs from the Iran panel")
		}
		if req.Action == "install" || req.Action == "remove" || (req.Action == "run" || req.Action == "servers") && req.Confirm {
			return nil
		}
	case "benchmark":
		if req.Action == "run" && (!req.Network || iran && req.Confirm) {
			return nil
		}
	}
	return errors.New("Choose an action and confirm its requirements")
}

func (s *server) handleHostTools(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if bearer(r) != "" {
		http.Error(w, "A signed-in browser session is required", http.StatusForbidden)
		return
	}
	tool := r.URL.Query().Get("tool")
	if !validHostTool(tool) {
		http.Error(w, "Unknown server tool", http.StatusBadRequest)
		return
	}
	iran := hostToolIran()
	jobs := &s.hostTools
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	if r.Method == http.MethodPost {
		var req hostToolRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "Expected one server-tool action", http.StatusBadRequest)
			return
		}
		req.Tool = tool
		switch req.Action {
		case "stop":
			if jobs.active != tool {
				http.Error(w, "No cancellable job is running", http.StatusConflict)
				return
			}
			if tool == "optimizer" {
				state := jobs.states[tool]
				state.Phase = "stopping"
				jobs.states[tool] = state
			}
			jobs.cancel()
		case "reboot":
			state := jobs.states[tool]
			if jobs.active != "" || !state.CanReboot || !req.Confirm {
				http.Error(w, "Confirm a reboot after the optimizer completes", http.StatusConflict)
				return
			}
			if err := scheduleNetSpeedReboot(); err != nil {
				http.Error(w, "Could not schedule the reboot: "+err.Error(), http.StatusServiceUnavailable)
				return
			}
			state.CanReboot, state.Phase = false, "rebooting"
			jobs.states[tool] = state
		default:
			if err := hostToolAllowed(req, iran); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if runtime.GOOS != "linux" || os.Geteuid() != 0 {
				http.Error(w, "Server tools require root on Linux", http.StatusServiceUnavailable)
				return
			}
			if jobs.active != "" {
				http.Error(w, "Another server tool is running", http.StatusConflict)
				return
			}
			if tool == "optimizer" && !onUbuntu() {
				http.Error(w, "Ubuntu Optimizer requires Ubuntu", http.StatusUnprocessableEntity)
				return
			}
			parent := s.ctx
			if parent == nil {
				parent = context.Background()
			}
			duration := 12 * time.Minute
			if tool == "optimizer" {
				duration = 45 * time.Minute
			}
			ctx, cancel := context.WithTimeout(parent, duration)
			jobs.active, jobs.cancel = tool, cancel
			if jobs.states == nil {
				jobs.states = make(map[string]hostToolState)
			}
			jobs.states[tool] = hostToolState{Tool: tool, Action: req.Action, Phase: "running", Started: time.Now().Unix()}
			go jobs.run(ctx, req)
		}
	} else if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	state := jobs.states[tool]
	state.Tool, state.NetworkAvailable = tool, iran
	if tool == "speedtest" || tool == "benchmark" {
		state.Installed = iran && speedtestInstalled()
	}
	if tool == "optimizer" {
		state.Command = optimizerCommand
	}
	state.Output = netSpeedText(state.Output)
	writeJSON(w, state)
}

func (j *hostToolJobs) run(ctx context.Context, req hostToolRequest) {
	out := hostToolOutput{j, req.Tool}
	var servers []speedtestHost
	var err error
	switch req.Tool {
	case "optimizer":
		err = applyUbuntuOptimizer(ctx, out)
	case "benchmark":
		err = runHostBenchmark(ctx, out, req.Network)
	case "speedtest":
		servers, err = runHostSpeedtest(ctx, out, req)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	state := j.states[req.Tool]
	state.Phase, state.Servers = "completed", servers
	// A stop that arrives just after the final checkpoint can race with normal
	// completion. The optimizer reports cancellation only if it acted on it.
	cause := ctx.Err()
	if req.Tool == "optimizer" {
		cause = err
	}
	switch {
	case errors.Is(cause, context.Canceled):
		state.Phase = "stopped"
	case errors.Is(cause, context.DeadlineExceeded) && errors.Is(ctx.Err(), context.DeadlineExceeded):
		state.Phase, state.Error = "failed", "The job reached its time limit."
	case err != nil:
		state.Phase, state.Error = "failed", err.Error()
	default:
		state.CanReboot = req.Tool == "optimizer"
	}
	j.states[req.Tool] = state
	j.cancel()
	j.active, j.cancel = "", nil
}

func hostToolCommand(ctx context.Context, dir string, out io.Writer, program string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C", "TERM=xterm", "DEBIAN_FRONTEND=noninteractive")
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

func hostToolProcess(ctx context.Context, dir string, out io.Writer, program string, args ...string) error {
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C", "TERM=xterm", "DEBIAN_FRONTEND=noninteractive")
	cmd.Stdout, cmd.Stderr = out, out
	if err := subproc.Run(ctx, cmd, 4*time.Second); err != nil {
		return fmt.Errorf("%s: %w", program, err)
	}
	return nil
}

func onUbuntu() bool {
	raw, _ := os.ReadFile("/etc/os-release")
	return strings.EqualFold(netSpeedConfigValue(string(raw), "ID"), "ubuntu")
}

// UbuntuOptimizerCommand runs the version selected in the panel on this host.
func UbuntuOptimizerCommand(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) != 2 || args[0] != "apply" || args[1] != optimizerToken {
		return errors.New("Invalid optimizer token. Copy the command from Overview")
	}
	if runtime.GOOS != "linux" || os.Geteuid() != 0 || !onUbuntu() {
		return errors.New("Ubuntu Optimizer requires root on Ubuntu")
	}
	fmt.Fprintln(out, "Ubuntu Optimizer upgrades packages and changes DNS, SSH, firewall, swap and kernel settings.")
	input := bufio.NewScanner(in)
	if !netSpeedTerminalYes(ctx, input, out, "Apply the optimizer on this server?") {
		return ctx.Err()
	}
	run, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	if err := applyUbuntuOptimizer(run, out); err != nil {
		return err
	}
	fmt.Fprintln(out, "Ubuntu Optimizer completed.")
	if !netSpeedTerminalYes(ctx, input, out, "Reboot this server now? Active connections will pause.") {
		return ctx.Err()
	}
	if err := scheduleNetSpeedReboot(); err != nil {
		return fmt.Errorf("schedule the reboot: %w", err)
	}
	fmt.Fprintln(out, "Server reboot scheduled in 5 seconds.")
	return nil
}
