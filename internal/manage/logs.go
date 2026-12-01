package manage

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage/core"
)

// Logs returns the last n journal lines for a tunnel's service.
//
// It lives here rather than in the web panel because the Telegram bot needs the
// same thing, and the panel imports the bot — so the bot cannot reach back for
// it. Both now ask the same question in the same place, which is also the only
// way "the logs" means one thing across the two interfaces.
func Logs(name string, n int) string {
	if err := core.CheckName(name); err != nil {
		return "Could not read logs: " + err.Error()
	}
	if n <= 0 {
		n = 100
	}
	n = min(n, 1000)
	// Shared and briefly cached, because the panel's log drawer polls this on a
	// two-second timer and every caller used to get its own journalctl. See
	// logscache.go for what that did to journald.
	return journalCache.Get(name+"\x00"+strconv.Itoa(n), func() string {
		return readLogs(name, n)
	})
}

// journalctl runs journalctl; a variable so a test can answer instead.
var journalctl = func(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "journalctl", args...).CombinedOutput()
}

// ansiEscape matches the colour codes the engine's text log wraps its level in.
var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// readLogs is the uncached read, and the only place that runs journalctl.
//
// --all, because the engine colours its level tag and journalctl up to systemd
// 254 — Ubuntu 20.04 and 22.04 — prints "[63B blob data]" for any line holding
// a control character when no terminal is attached. Every line in the panel's
// log and the bot's was a blob there, while the CLI's Live Log, which runs in
// a terminal, read the same journal fine. The codes are then taken out, since
// neither a browser nor Telegram draws them.
func readLogs(name string, n int) string {
	if err := core.CheckName(name); err != nil {
		return "Could not read logs: " + err.Error()
	}
	// Helper-owned tunnels do not all use backpack-NAME.service. Query their
	// exact unit names together so historical and current output stay visible.
	args := []string{"-u", app.ServiceName(name),
		"-u", "backpack-omni-" + name + ".service",
		"-u", "bp-gost-direct-" + name + ".service",
		"-n", strconv.Itoa(min(max(n, 1), 1000)), "--no-pager", "--all", "-o", "short-iso"}
	out, err := journalctl(args...)
	text := ansiEscape.ReplaceAllString(string(out), "")
	if err != nil {
		return fmt.Sprintf("Could not read logs for %s: %v\n%s", name, err, text)
	}
	if strings.TrimSpace(text) == "" || strings.TrimSpace(text) == "-- No entries --" {
		return "No journal entries yet for " + name + ". The tunnel may be idle or has not written a log yet.\n"
	}
	return text
}
