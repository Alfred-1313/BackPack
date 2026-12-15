package cmd

import (
	"errors"
	"fmt"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/nativebackhaul"
	"github.com/backpack/backpack/internal/pahlavi"
	"github.com/backpack/backpack/internal/paqetcore"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/udp2rawcore"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

// checkEngine reports whether the engine this configuration selects can be
// built from it — the checks the engines themselves make before opening
// anything, run early so a reload can refuse a file instead of dying on it.
func checkEngine(cfg *config.Config) error {
	if cfg.CPTunnel.Present() {
		if cfg.EZTunnel.Present() || cfg.UDP2Raw.Present() || cfg.CTunnel.Present() || cfg.WatTunnel.Present() || cfg.Paqet.Present() ||
			cfg.Pahlavi.Present() || cfg.Pengu.Present() || cfg.Matrix.Present() || cfg.Backhaul.Present() || cfg.Dagger.Present() ||
			cfg.Server.BindAddr != "" || cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[cptunnel] must be the only tunnel in the file")
		}
		return cptunnelcore.Validate(cfg.CPTunnel)
	}
	if cfg.EZTunnel.Present() {
		if cfg.UDP2Raw.Present() || cfg.CTunnel.Present() || cfg.WatTunnel.Present() || cfg.Paqet.Present() ||
			cfg.Pahlavi.Present() || cfg.Pengu.Present() || cfg.Matrix.Present() || cfg.Backhaul.Present() || cfg.Dagger.Present() ||
			cfg.Server.BindAddr != "" || cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[eztunnel] must be the only tunnel in the file")
		}
		return eztunnelcore.Validate(cfg.EZTunnel)
	}
	if cfg.UDP2Raw.Present() {
		if cfg.CTunnel.Present() || cfg.WatTunnel.Present() || cfg.Paqet.Present() || cfg.Pahlavi.Present() ||
			cfg.Pengu.Present() || cfg.Matrix.Present() || cfg.Backhaul.Present() || cfg.Dagger.Present() ||
			cfg.Server.BindAddr != "" || cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[udp2raw] must be the only tunnel in the file")
		}
		return udp2rawcore.Validate(cfg.UDP2Raw)
	}
	if cfg.CTunnel.Present() {
		if cfg.WatTunnel.Present() || cfg.Paqet.Present() || cfg.Pahlavi.Present() || cfg.Pengu.Present() || cfg.Matrix.Present() || cfg.Backhaul.Present() || cfg.Dagger.Present() || cfg.Server.BindAddr != "" || cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[ctunnel] must be the only tunnel in the file")
		}
		return ctunnelcore.Validate(cfg.CTunnel)
	}
	if cfg.WatTunnel.Present() {
		if cfg.Paqet.Present() || cfg.Pahlavi.Present() || cfg.Pengu.Present() || cfg.Matrix.Present() || cfg.Backhaul.Present() || cfg.Dagger.Present() || cfg.Server.BindAddr != "" || cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[wattunnel] must be the only tunnel in the file")
		}
		return wattunnelcore.Validate(cfg.WatTunnel)
	}
	if cfg.Paqet.Present() {
		if cfg.Pahlavi.Present() || cfg.Pengu.Present() || cfg.Matrix.Present() || cfg.Backhaul.Present() || cfg.Dagger.Present() || cfg.Server.BindAddr != "" || cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[paqet] must be the only tunnel in the file")
		}
		return paqetcore.Validate(cfg.Paqet)
	}
	if cfg.Pahlavi.Present() {
		if cfg.Pengu.Present() || cfg.Matrix.Present() || cfg.Backhaul.Present() || cfg.Dagger.Present() || cfg.Server.BindAddr != "" || cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[pahlavi] must be the only tunnel in the file")
		}
		return pahlavi.Validate(cfg.Pahlavi)
	}
	if cfg.Pengu.Present() {
		if cfg.Matrix.Present() || cfg.Backhaul.Present() || cfg.Dagger.Present() || cfg.Server.BindAddr != "" ||
			cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[pengu] must be the only tunnel in the file")
		}
		return pengutunnel.Validate(cfg.Pengu)
	}
	if cfg.Matrix.Present() {
		if cfg.Backhaul.Present() || cfg.Dagger.Present() || cfg.Server.BindAddr != "" || cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[matrix] must be the only tunnel in the file")
		}
		return matrix.Validate(cfg.Matrix)
	}
	if cfg.Backhaul.Present() {
		if cfg.Dagger.Present() || cfg.Server.BindAddr != "" || cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[backhaul] must be the only tunnel in the file")
		}
		if cfg.Backhaul.Native {
			return nativebackhaul.Validate(cfg.Backhaul)
		}
		return backhaulpremium.Validate(cfg.Backhaul)
	}
	if cfg.Dagger.Present() {
		if cfg.Server.BindAddr != "" || cfg.Client.RemoteAddr != "" || cfg.L3.Enabled() || cfg.Direct.Present() {
			return errors.New("[dagger] must be the only tunnel in the file")
		}
		_, err := daggerconnect.Build("check", cfg.Dagger)
		return err
	}
	switch {
	case cfg.L3.Enabled():
		tunnelCfg, err := l3ConfigOf(cfg)
		if err != nil {
			return fmt.Errorf("layer-3 tunnel: %w", err)
		}
		if _, err := l3.New(tunnelCfg, nil); err != nil {
			return fmt.Errorf("layer-3 tunnel configuration is not usable: %w", err)
		}
		if _, err := l3.NewForwarder(tunnelCfg, nil); err != nil {
			return fmt.Errorf("layer-3 tunnel port mappings are not usable: %w", err)
		}
		return nil

	case cfg.Direct.Present():
		// Removed in v2.0.0, with no engine left to ask. Refused here, which is
		// what start, reload and `backpack check` all go through, so the three
		// say the same thing — see docs/adr/0002.
		return config.ErrDirectRemoved
	}

	switch {
	case cfg.Server.BindAddr != "":
		if !config.IsReverseTransport(cfg.Server.Transport) {
			return fmt.Errorf("[server] transport %q is not one this engine has", cfg.Server.Transport)
		}
	case cfg.Client.RemoteAddr != "":
		if !config.IsReverseTransport(cfg.Client.Transport) {
			return fmt.Errorf("[client] transport %q is not one this engine has", cfg.Client.Transport)
		}
	default:
		return errors.New("neither server nor client configuration is properly set")
	}
	return nil
}
