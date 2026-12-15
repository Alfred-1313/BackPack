package manage

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/manage/tunnelspec"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/pahlavi"
	"github.com/backpack/backpack/internal/pengutunnel"
)

// ApplyMTProxyForward changes one forwarding rule on the Iran endpoint. The
// full config is retained, including keys not represented by the panel.
func ApplyMTProxyForward(t Tunnel, rule string, remove bool) error {
	raw, err := os.ReadFile(app.ConfigPath(t.Name))
	if err != nil {
		return err
	}
	body, err := mtProxyForwardBody(raw, t, rule, remove)
	if err != nil || body == string(raw) {
		return err
	}
	if !core.IsActive(t.Service) {
		return app.WriteFileAtomic(app.ConfigPath(t.Name), []byte(body), app.TunnelConfigMode)
	}
	return tunnelspec.ApplyBody(t.Name, body, "MTProxy forwarding")
}

func mtProxyForwardBody(raw []byte, t Tunnel, rule string, remove bool) (string, error) {
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return "", err
	}
	var cfg config.Config
	if _, err := toml.Decode(string(raw), &cfg); err != nil {
		return "", err
	}
	table, ports := "server", cfg.Server.Ports
	switch {
	case t.Role == "iran":
		table, ports = "l3", cfg.L3.Ports
	case t.Role == "server" && cfg.Paqet.Present():
		table, ports = "paqet", cfg.Paqet.Ports
	case t.Role == "server" && cfg.CPTunnel.Present() && cfg.CPTunnel.Side == "iran":
		table, ports = "cptunnel", cfg.CPTunnel.Ports
	case t.Role == "server" && cfg.CTunnel.Present() && cfg.CTunnel.Side == "iran":
		table, ports = "ctunnel", cfg.CTunnel.Ports
	case t.Role == "server" && cfg.Pahlavi.Present():
		table, ports = "pahlavi", cfg.Pahlavi.Ports
	case t.Role == "server" && cfg.Backhaul.Present():
		table, ports = "backhaul", cfg.Backhaul.Ports
	case t.Role == "server" && cfg.Pengu.Present() && cfg.Pengu.Side == "iran":
		table, ports = "pengu", cfg.Pengu.Ports
	case t.Role == "server" && cfg.Dagger.Present() && cfg.Dagger.Role == "server" && !cfg.Dagger.LoopbackOnly:
		table = "dagger"
		ports = strings.FieldsFunc(cfg.Dagger.Ports, func(r rune) bool { return r == ',' || r == '\n' })
		for i := range ports {
			ports[i] = strings.TrimSpace(ports[i])
		}
	case cfg.Matrix.Present() && len(cfg.Matrix.Peers) == 1 && (cfg.Matrix.Direction == "direct" && t.Role == "node" || cfg.Matrix.Direction == "reverse" && t.Role == "main"):
		table, ports = "matrix", cfg.Matrix.Ports
	case t.Role != "server":
		return "", fmt.Errorf("MTProxy forwards belong on the Iran endpoint")
	}
	settings, ok := doc[table].(map[string]any)
	if !ok {
		return "", fmt.Errorf("this tunnel has no editable forwarding table")
	}
	at := slices.Index(ports, rule)
	if (at >= 0) == !remove {
		return string(raw), nil
	}
	if table == "pahlavi" && !remove {
		if _, err := pahlavi.ForwardPorts(append(append([]string(nil), ports...), rule)); err != nil {
			return "", err
		}
	}
	if remove {
		ports = slices.Delete(ports, at, at+1)
	} else {
		ports = append(ports, rule)
	}
	if table == "cptunnel" {
		cfg.CPTunnel.Ports = ports
		if err := cptunnelcore.Validate(cfg.CPTunnel); err != nil {
			return "", err
		}
	}
	if table == "ctunnel" {
		cfg.CTunnel.Ports = ports
		if err := ctunnelcore.Validate(cfg.CTunnel); err != nil {
			return "", err
		}
	}
	switch table {
	case "pengu":
		cfg.Pengu.Ports = ports
		if err := pengutunnel.Validate(cfg.Pengu); err != nil {
			return "", err
		}
	case "matrix":
		if err := matrix.ValidatePorts(ports, cfg.Matrix.Local.IP, cfg.Matrix.Peers); err != nil {
			return "", err
		}
	}
	if table == "dagger" {
		settings["ports"] = strings.Join(ports, ",")
	} else {
		settings["ports"] = ports
	}
	var body bytes.Buffer
	if err := toml.NewEncoder(&body).Encode(doc); err != nil {
		return "", err
	}
	if patched, ok := preserveComments(string(raw), body.String()); ok {
		return patched, nil
	}
	return body.String(), nil
}
