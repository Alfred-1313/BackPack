package webui

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"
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
