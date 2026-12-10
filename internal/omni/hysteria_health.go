package omni

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/backpack/backpack/internal/app"
)

// HysteriaPeerOnline uses the original client's authenticated QUIC handshake.
// The ping command does not bind the existing forwarders. Its loopback target
// carries no user data and need not be listening.
func HysteriaPeerOnline(parent context.Context, name string) bool {
	if !namePattern.MatchString(name) {
		return false
	}
	manager, err := helperPath()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 3500*time.Millisecond)
	defer cancel()
	config := filepath.Join(app.ConfigDir, "omnitunnel", "inst", name, "hy.yaml")
	path := filepath.Join(filepath.Dir(manager), "bin", "hysteria")
	output, _ := exec.CommandContext(ctx, path, "ping", "--disable-update-check",
		"--log-format", "json", "--log-level", "info", "--config", config, "127.0.0.1:1").CombinedOutput()
	for line := range bytes.Lines(output) {
		var event struct{ Msg string }
		if json.Unmarshal(line, &event) == nil && event.Msg == "connected to server" {
			return true
		}
	}
	return false
}
