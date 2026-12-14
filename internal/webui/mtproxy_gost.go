package webui

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage"
)

// GOST 2 whitelists the target on Kharej. GOST 3 fixes it in the relay.
// Reuse only the configured TCP mapping and keep credentials out of responses.
func gostMTProxyMapping(raw []byte) (string, bool) {
	var cfg struct {
		ServeNodes, ChainNodes []string
		Services               []struct {
			Addr      string
			Listener  struct{ Type string }
			Handler   struct{ Type, Chain string }
			Forwarder struct{ Nodes []struct{ Addr string } }
		}
		Chains []struct{ Name string }
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return "", false
	}
	var listen, target string
	switch {
	case len(cfg.ServeNodes) == 1 && len(cfg.ChainNodes) == 1 && len(cfg.Services) == 0:
		u, err := url.Parse(cfg.ServeNodes[0])
		if err != nil || u.Scheme != "tcp" || !strings.HasPrefix(cfg.ChainNodes[0], "relay+tls://") {
			return "", false
		}
		listen, target = u.Host, strings.TrimPrefix(u.Path, "/")
	case len(cfg.Services) == 1 && len(cfg.Chains) == 1 && len(cfg.ServeNodes) == 0:
		s := cfg.Services[0]
		if s.Listener.Type != "tcp" || s.Handler.Type != "tcp" || s.Handler.Chain != "kharej" || cfg.Chains[0].Name != "kharej" || len(s.Forwarder.Nodes) != 1 {
			return "", false
		}
		listen, target = s.Addr, s.Forwarder.Nodes[0].Addr
	default:
		return "", false
	}
	host, local, e1 := net.SplitHostPort(listen)
	exit, remote, e2 := net.SplitHostPort(target)
	if e1 != nil || e2 != nil || (host != "0.0.0.0" && host != "") || exit != "127.0.0.1" || inventoryPort(local) == "" || inventoryPort(remote) == "" {
		return "", false
	}
	return local + "=" + remote, true
}

func loadGOSTMTProxyTarget(id, instance string) (mtProxyTarget, error) {
	unit, ok := routedLogUnit(id)
	if !ok || unit != "bp-gost-direct-"+instance+".service" {
		return mtProxyTarget{}, errors.New("invalid GOST identity")
	}
	raw, err := os.ReadFile(filepath.Join(app.ConfigDir, "gost-direct", instance, "gost.json"))
	rule, valid := gostMTProxyMapping(raw)
	if err != nil || !valid {
		return mtProxyTarget{}, errors.New("select a GOST TCP forward on Iran")
	}
	t := manage.Tunnel{Name: instance, Service: unit, Role: "iran", Transport: "gost-direct", Ports: []string{rule}}
	return mtProxyTarget{tunnel: t, routed: true, gost: true, exit: "127.0.0.1"}, nil
}
