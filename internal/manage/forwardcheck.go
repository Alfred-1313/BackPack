package manage

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"syscall"

	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/tunnel/portmap"
)

type ForwardPortCheck struct {
	Ports           string            `json:"ports"`
	Proxy           string            `json:"proxy"`
	TCP             bool              `json:"tcp"`
	UDP             bool              `json:"udp"`
	TunnelPort      string            `json:"tunnelPort"`
	TunnelTransport string            `json:"tunnelTransport"`
	TunnelNetwork   string            `json:"tunnelNetwork,omitempty"`
	TunnelRemote    bool              `json:"tunnelRemote,omitempty"`
	Auxiliary       []ListenerCheck   `json:"auxiliary,omitempty"`
	Previous        *ForwardPortCheck `json:"previous,omitempty"`
	Reserved        string            `json:"-"`
}

type ListenerCheck struct {
	Field   string `json:"field"`
	Address string `json:"address"`
	Network string `json:"network"`
}

type ForwardPortConflicts struct {
	Ports      string            `json:"ports"`
	Proxy      string            `json:"proxy"`
	TunnelPort string            `json:"tunnelPort"`
	Auxiliary  map[string]string `json:"auxiliary,omitempty"`
}

type forwardBind struct {
	protocol, host, port string
}

type checkedListener struct {
	field string
	bind  forwardBind
}

// CheckForwardPorts checks local listeners and conflicting bindings in the
// proposed form. Forward destinations and the other server's tunnel port are
// validated on that server during setup.
func CheckForwardPorts(c ForwardPortCheck) ForwardPortConflicts {
	heldByEdit := make(map[forwardBind]bool)
	if c.Previous != nil {
		for _, previous := range checkListeners(*c.Previous) {
			heldByEdit[previous.bind] = true
		}
	}
	var result ForwardPortConflicts
	seen := make(map[[2]string][]checkedListener)
	reserved := make(map[[2]string][]string)
	for _, listener := range checkListeners(ForwardPortCheck{Ports: c.Reserved}) {
		b := listener.bind
		key := [2]string{b.protocol, b.port}
		reserved[key] = append(reserved[key], b.host)
	}
	for _, item := range checkListeners(c) {
		b := item.bind
		key := [2]string{b.protocol, b.port}
		portLabel := fmt.Sprintf("Port %s (%s)", b.port, strings.ToUpper(b.protocol))
		for _, earlier := range seen[key] {
			if !overlappingForwardBind(b.host, earlier.bind.host) {
				continue
			}
			switch {
			case earlier.field == "tunnelPort":
				result.set(item.field, portLabel+" is also used as the tunnel port.")
				result.set(earlier.field, portLabel+" conflicts with another listener in this tunnel.")
			case earlier.field == "ports":
				result.set(item.field, portLabel+" is already listed in Forwarded ports.")
			default:
				result.set(item.field, portLabel+" is already selected in this tunnel.")
				result.set(earlier.field, portLabel+" is already selected in this tunnel.")
			}
		}
		seen[key] = append(seen[key], item)
		for _, host := range reserved[key] {
			if overlappingForwardBind(b.host, host) {
				result.set(item.field, portLabel+" is already forwarded by another tunnel on this server.")
				break
			}
		}
		if !heldByEdit[b] && result.message(item.field) == "" && forwardPortHeld(b.protocol, net.JoinHostPort(b.host, b.port)) {
			result.set(item.field, portLabel+" is already in use on this server.")
		}
	}
	return result
}

func (r *ForwardPortConflicts) message(field string) string {
	switch field {
	case "ports":
		return r.Ports
	case "proxy":
		return r.Proxy
	case "tunnelPort":
		return r.TunnelPort
	default:
		return r.Auxiliary[field]
	}
}

func (r *ForwardPortConflicts) set(field, message string) {
	if r.message(field) != "" {
		return
	}
	switch field {
	case "ports":
		r.Ports = message
	case "proxy":
		r.Proxy = message
	case "tunnelPort":
		r.TunnelPort = message
	default:
		if r.Auxiliary == nil {
			r.Auxiliary = make(map[string]string)
		}
		r.Auxiliary[field] = message
	}
}

func checkListeners(c ForwardPortCheck) []checkedListener {
	var out []checkedListener
	add := func(field, address, network string) {
		host, port, _ := net.SplitHostPort(address)
		if validPort(address) {
			port = address
		}
		if !validPort(port) {
			return
		}
		if host != "" {
			ip, err := netip.ParseAddr(host)
			if err != nil {
				return
			}
			host = ip.Unmap().String()
		}
		n, _ := strconv.Atoi(port)
		port = strconv.Itoa(n)
		for _, protocol := range []string{"tcp", "udp"} {
			if network == protocol || network == "both" {
				out = append(out, checkedListener{field, forwardBind{protocol, host, port}})
			}
		}
	}
	if !c.TunnelRemote {
		network := c.TunnelNetwork
		if network != "tcp" && network != "udp" && network != "both" {
			network = tunnelPortNetwork(c.TunnelTransport)
		}
		add("tunnelPort", c.TunnelPort, network)
	}
	for _, extra := range c.Auxiliary[:min(len(c.Auxiliary), 8)] {
		switch extra.Field {
		case "syncPort", "healthPort", "iranPort":
			add(extra.Field, extra.Address, extra.Network)
		}
	}
	count := 0
	for _, field := range []struct{ name, text string }{{"ports", c.Ports}, {"proxy", c.Proxy}} {
		for _, rule := range parsePorts(strings.ReplaceAll(field.text, "\n", ",")) {
			left, _, _ := strings.Cut(rule, "=")
			left = strings.TrimSpace(left)
			tcp, udp := c.TCP || field.name == "proxy", c.UDP
			switch {
			case strings.HasPrefix(left, "udp:") || strings.HasPrefix(left, "udp/"):
				tcp, udp, left = false, true, left[4:]
			case strings.HasPrefix(left, "tcp:"):
				tcp, udp, left = true, false, left[4:]
			}
			maps, err := portmap.Expand([]string{left}, "127.0.0.1")
			if err != nil {
				continue
			}
			count += len(maps)
			if count > portmap.MaxExpandedPorts {
				return out
			}
			for _, m := range maps {
				if tcp {
					add(field.name, m.Listen, "tcp")
				}
				if udp {
					add(field.name, m.Listen, "udp")
				}
			}
		}
	}
	return out
}

func tunnelPortNetwork(transport string) string {
	switch {
	case transport == "pck", transport == "paqet-kcp", transport == "paqet/kcp":
		return "tcp"
	case isDatagram(transport), transport == "pengu-udp", transport == "pengu-dns", transport == "pengu-udp-dualway",
		transport == "pengu/udp", transport == "pengu/dns", transport == "pengu/udp-dualway",
		transport == "omni-udp", transport == "omni-hysteria2", transport == "omni-fou", transport == "omni-vxlan":
		return "udp"
	case strings.HasPrefix(transport, "cptunnel/"), strings.HasPrefix(transport, cptunnelcore.Prefix):
		return "tcp"
	case strings.HasPrefix(transport, "ctunnel/"), strings.HasPrefix(transport, ctunnelcore.Prefix):
		return strings.ToLower(ctunnelcore.Transport(strings.TrimPrefix(transport, "ctunnel/")).Network)
	default:
		return "tcp"
	}
}

func overlappingForwardBind(a, b string) bool {
	wildcard := func(host string) bool { return host == "" || host == "0.0.0.0" || host == "::" }
	return a == b || wildcard(a) || wildcard(b)
}

func forwardPortHeld(network, addr string) bool {
	if network == "tcp" {
		return portHeld(addr)
	}
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return errors.Is(err, syscall.EADDRINUSE)
	}
	conn.Close()
	return false
}
