package health

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/pengutunnel"
)

func readPenguHealth(t core.Tunnel, h *Health) {
	mode := strings.TrimPrefix(t.Transport, "pengu/")
	status, err := pengutunnel.ReadHealth(context.Background(), t.PenguHealthPort, mode)
	switch {
	case err != nil:
		h.State, h.Detail = "running", "PenguTunnel health is unavailable. Check the health port and tunnel logs."
	case status.Connected():
		h.State, h.Detail, h.Connected = "online", "PenguTunnel reports an authenticated peer", true
	default:
		h.State, h.Detail = "offline", "PenguTunnel is waiting for an authenticated peer. Check both ends' logs if it stays offline."
	}
}

// PenguStartupError reports the reason for a licensing exit without reading
// credentials or stale journal lines from a previous service run.
func PenguStartupError(service string) error {
	if service == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "show", "-p", "ExecMainStatus", "--value", service).Output()
	if err != nil {
		return nil
	}
	exit, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	switch exit {
	case pengutunnel.LicenseExitCode:
		return pengutunnel.ErrLicenseRejected
	case pengutunnel.LicenseCooldownExitCode:
		return pengutunnel.ErrLicenseCooldown
	case pengutunnel.LicenseUnreachableExitCode:
		return pengutunnel.ErrLicenseUnreachable
	default:
		return nil
	}
}
