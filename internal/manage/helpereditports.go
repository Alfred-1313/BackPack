package manage

import (
	"fmt"
	"net"
	"strings"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/tunnel/portmap"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

type helperBind struct{ network, addr string }

func checkHelperEditPorts(before, after config.Config) error {
	old, err := helperBinds(before)
	if err != nil {
		return err
	}
	next, err := helperBinds(after)
	if err != nil {
		return err
	}
	for bind := range next {
		if !old[bind] && forwardPortHeld(bind.network, bind.addr) {
			return fmt.Errorf("%s (%s) is already in use on this server", bind.addr, strings.ToUpper(bind.network))
		}
	}
	return nil
}

func helperBinds(cfg config.Config) (map[helperBind]bool, error) {
	var control string
	var rules []string
	acceptUDP := false
	binds := make(map[helperBind]bool)
	switch {
	case cfg.CPTunnel.Present():
		c := cfg.CPTunnel
		if c.Side == "iran" {
			rules, acceptUDP = c.Ports, c.AcceptUDP
		} else {
			binds[helperBind{"tcp", ":" + linkPort(c.Port)}] = true
			binds[helperBind{"tcp", ":" + linkPort(cptunnelcore.EffectiveDownloadPort(c))}] = true
		}
	case cfg.CTunnel.Present():
		c := cfg.CTunnel
		rules, acceptUDP = c.Ports, true
		if c.Listens() {
			binds[helperBind{ctunnelcore.Transport(c.Method).Network, ":" + linkPort(c.Port)}] = true
		}
	case cfg.UDP2Raw.Present():
		c := cfg.UDP2Raw
		if c.Side == "iran" {
			binds[helperBind{"udp", c.Listen}] = true
		} else if c.Method != "icmp" {
			network := "tcp"
			if c.Method == "udp" {
				network = "udp"
			}
			binds[helperBind{network, ":" + linkPort(c.TunnelPort)}] = true
		}
	case cfg.WatTunnel.Present():
		c := cfg.WatTunnel
		if c.Side == "iran" {
			rules, acceptUDP = c.Ports, c.AcceptUDP
		}
		option := wattunnelcore.Transport(c.Method)
		if c.Listens() && option.Port {
			for port := int(c.Port); port <= int(wattunnelcore.PortEnd(c)); port++ {
				binds[helperBind{option.Network, ":" + fmt.Sprint(port)}] = true
			}
		}
	case cfg.EZTunnel.Present():
		c := cfg.EZTunnel
		if c.Side == "iran" {
			rules, acceptUDP = c.Ports, c.AcceptUDP
		}
		option := eztunnelcore.Transport(c.Method)
		if c.Listens() && !option.Raw {
			binds[helperBind{option.Network, ezTunnelListen(c.IranHost, c.Port)}] = true
		}
		if c.Method == "game" {
			addr := ezTunnelListen(c.IranHost, eztunnelcore.GamePort(c))
			binds[helperBind{"udp", addr}] = true
			if c.Side == "iran" {
				binds[helperBind{"tcp", addr}] = true
			}
		}
	case cfg.Paqet.Present():
		c := cfg.Paqet
		if c.Side == "iran" {
			rules, acceptUDP = c.Ports, c.AcceptUDP
		} else {
			control = ":" + linkPort(c.Port)
		}
	case cfg.Pahlavi.Present():
		c := cfg.Pahlavi
		if c.Role == "server" {
			control = ":" + linkPort(c.Port)
			rules = c.Ports
			if c.AutoSync {
				binds[helperBind{"tcp", ":" + linkPort(c.SyncPort)}] = true
			}
		}
	case cfg.Matrix.Present():
		c := cfg.Matrix
		rules, acceptUDP = c.Ports, c.AcceptUDP
		if c.Local.Port != 0 {
			control = ":" + linkPort(c.Local.Port)
			binds[helperBind{"udp", control}] = true
		}
	case cfg.Pengu.Present():
		c := cfg.Pengu
		rules = c.Ports
		if c.HealthPort != 0 {
			binds[helperBind{"tcp", net.JoinHostPort("127.0.0.1", linkPort(c.HealthPort))}] = true
		}
		if c.Port != 0 && pengutunnel.Listens(c) {
			mode, _ := pengutunnel.Find(c.Mode)
			binds[helperBind{mode.Network(), ":" + linkPort(pengutunnel.ListenPort(c))}] = true
		}
	case cfg.Backhaul.Present():
		c := cfg.Backhaul
		rules = c.Ports
		if c.Role == "server" && c.Port != 0 {
			control = ":" + linkPort(c.Port)
		}
	case cfg.Dagger.Present():
		c := cfg.Dagger
		rules = parsePorts(strings.ReplaceAll(c.Ports, "\n", ","))
		if c.Role == "server" && c.Port != 0 {
			if c.Flavor != "tun" {
				for network, ports := range daggerconnect.IngressPorts(c.Flavor, c.Port) {
					for _, port := range ports {
						binds[helperBind{network, ":" + linkPort(port)}] = true
					}
				}
			}
		}
	}
	if control != "" {
		binds[helperBind{"tcp", control}] = true
	}
	type key struct{ network, port string }
	hosts := make(map[key][]string)
	for b := range binds {
		host, port, _ := net.SplitHostPort(b.addr)
		hosts[key{b.network, port}] = []string{host}
	}
	count := 0
	for _, rule := range rules {
		left, _, _ := strings.Cut(rule, "=")
		left = strings.TrimSpace(left)
		tcp, udp := true, acceptUDP
		if strings.HasPrefix(left, "udp:") || strings.HasPrefix(left, "udp/") {
			tcp, udp, left = false, true, left[4:]
		} else if port, ok := strings.CutPrefix(left, "tcp:"); ok {
			left = port
		}
		mappings, err := portmap.Expand([]string{left}, "127.0.0.1")
		if err != nil {
			return nil, err
		}
		count += len(mappings)
		if count > portmap.MaxExpandedPorts {
			return nil, fmt.Errorf("too many forwarded ports")
		}
		for _, m := range mappings {
			host, port, _ := net.SplitHostPort(m.Listen)
			for _, network := range []struct {
				name    string
				enabled bool
			}{{"tcp", tcp}, {"udp", udp}} {
				if !network.enabled {
					continue
				}
				k := key{network.name, port}
				for _, h := range hosts[k] {
					if overlappingForwardBind(host, h) {
						return nil, fmt.Errorf("%s conflicts with another listener in this tunnel", m.Listen)
					}
				}
				hosts[k] = append(hosts[k], host)
				binds[helperBind{network.name, m.Listen}] = true
			}
		}
	}
	return binds, nil
}
