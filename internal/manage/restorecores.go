package manage

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/manage/backup"
	"github.com/backpack/backpack/internal/singboxcore"
	"github.com/backpack/backpack/internal/xraycore"
)

// Restore commits the backup first, keeping tunnels that need an additional
// core registered but stopped until the operator installs it.
func Restore(r io.Reader) (backup.RestoreResult, error) {
	return restoreBackup(r, false)
}

// RestoreFromPanel keeps the panel reachable at the destination's address.
func RestoreFromPanel(r io.Reader) (backup.RestoreResult, error) {
	return restoreBackup(r, true)
}

func restoreBackup(r io.Reader, keepPanelAccess bool) (backup.RestoreResult, error) {
	var available map[string]bool
	return backup.Restore(r, keepPanelAccess, func(t Tunnel) string {
		cfg, err := LoadTunnelConfig(t.Name)
		if err != nil {
			return ""
		}
		name, binary := restoredCore(t, cfg)
		if name == "" {
			return ""
		}
		if binary != "" && binary != panelHelperPath(coreHelperID(name)) {
			if executable(xraycore.Resolve(binary)) {
				return ""
			}
			return name
		}
		if available == nil {
			available = CoreAvailability(context.Background())
		}
		if !available[name] {
			return name
		}
		return ""
	})
}

func coreHelperID(name string) string {
	switch name {
	case "NaiveProxy":
		return "naive"
	case "GOST 3":
		return "gost"
	default:
		return strings.ToLower(name)
	}
}

func restoredCore(t Tunnel, cfg config.Config) (name, binary string) {
	transport := strings.TrimPrefix(t.Transport, "l3/")
	switch {
	case strings.HasPrefix(transport, "native/"):
		return "", ""
	case strings.HasPrefix(transport, "backhaul/"):
		return "Backhaul", ""
	case strings.HasPrefix(transport, "dagger/"):
		return "DaggerConnect", ""
	case strings.HasPrefix(transport, "pengu/"):
		return "PenguTunnel", ""
	case strings.HasPrefix(transport, "omni/") || strings.HasPrefix(transport, "omni-"):
		return "OmniTunnel", ""
	case strings.HasPrefix(transport, "pahlavi/"):
		return "Pahlavi", ""
	case strings.HasPrefix(transport, "eztunnel/"):
		return "EZTunnel", ""
	case strings.HasPrefix(transport, "udp2raw/"):
		return "udp2raw", ""
	case strings.HasPrefix(transport, "paqet/"):
		return "Paqet", ""
	}
	switch transport {
	case "matrix":
		return "Matrix (Tinc)", ""
	case "gretap":
		if cfg.L3.GRETAPCore {
			return "Gretap", ""
		}
	case "l2tpv3":
		if cfg.L3.L2TPVortex {
			return "VortexL2", ""
		}
	case "easytier":
		return "Easy-Mesh v2", ""
	case "waterwall-packet":
		return "WaterWall", ""
	case "udp-padder":
		return "UDP Padder", ""
	case "gost-direct":
		return "GOST 3", ""
	case "gost-direct-v2":
		return "GOST 2", ""
	}
	switch t.Role {
	case "server":
		switch {
		case cfg.Server.Naive.Enabled():
			return singboxcore.Label, cfg.Server.Naive.Binary
		case cfg.Server.Xray.Enabled():
			return "Xray", cfg.Server.Xray.Binary
		case cfg.Server.Gost.Enabled():
			return "GOST 3", cfg.Server.Gost.Binary
		}
	case "client":
		switch {
		case cfg.Client.Naive.Enabled():
			if cfg.Client.Naive.Mode == "anytls" {
				return singboxcore.Label, cfg.Client.Naive.Binary
			}
			return "NaiveProxy", cfg.Client.Naive.Binary
		case cfg.Client.Xray.Enabled():
			return "Xray", cfg.Client.Xray.Binary
		case cfg.Client.Gost.Enabled():
			return "GOST 3", cfg.Client.Gost.Binary
		}
	}
	return "", ""
}

// RequireInstalledCore checks the local inventory before a panel form can
// start preparing an external core. This is independent of form freshness.
func RequireInstalledCore(ctx context.Context, name string) error {
	if CoreAvailability(ctx)[name] {
		return nil
	}
	return fmt.Errorf("the %s core is not installed. Download and install it first in Overview > Health check", name)
}
