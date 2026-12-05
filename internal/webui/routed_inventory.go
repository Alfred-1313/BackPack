package webui

import (
	"encoding/json"
	"io/fs"
	"net"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/gostdirect"
	"github.com/backpack/backpack/internal/omni"
)

var routedInstanceName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$")
var temporaryOmniInstance = regexp.MustCompile("^bpct[a-f0-9]{12}$")

type routedTunnel struct {
	info TunnelInfo
	unit string
}

// Each manager writes its own persistent config and systemd unit. Read both
// directly so tunnels already created from a Setup link or CLI are discovered
// without an import. The connection test's transient instances are excluded.
func routedInventory(config, services fs.FS) []routedTunnel {
	var rows []routedTunnel
	for _, family := range []struct {
		dir, configName string
		unitName        func(string) string
		read            func(TunnelInfo, []byte, fs.FS, string) (TunnelInfo, bool)
	}{
		{"omnitunnel/inst", "instance.conf", omni.ServiceName, omniTunnelInfo},
		{"gost-direct", "gost.json", func(name string) string { return "bp-gost-direct-" + name + ".service" }, gostTunnelInfo},
	} {
		entries, _ := fs.ReadDir(config, family.dir)
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() || !routedInstanceName.MatchString(name) ||
				family.configName == "instance.conf" && temporaryOmniInstance.MatchString(name) {
				continue
			}
			unit := family.unitName(name)
			unitFile, err := fs.Stat(services, unit)
			if err != nil || !unitFile.Mode().IsRegular() {
				continue
			}
			dir := path.Join(family.dir, name)
			body, err := fs.ReadFile(config, path.Join(dir, family.configName))
			if err != nil {
				continue
			}
			info := TunnelInfo{Name: name, RoutedID: "routed:" + strings.TrimSuffix(unit, ".service"),
				Direction: "direct", Role: "iran", Ping: -1, State: "stopped"}
			if info, ok := family.read(info, body, config, dir); ok {
				rows = append(rows, routedTunnel{info, unit})
			}
		}
	}
	return rows
}

func omniTunnelInfo(info TunnelInfo, body []byte, config fs.FS, dir string) (TunnelInfo, bool) {
	fields := make(map[string]string)
	for line := range strings.SplitSeq(string(body), "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			fields[key] = value
		}
	}
	mode := fields["TYPE"]
	peer, err := netip.ParseAddr(fields["PEER_IP"])
	if err != nil || !peer.Is4() || peer.IsUnspecified() {
		return info, false
	}
	switch fields["ROLE"] {
	case "server":
		info.Role = "kharej"
	case "client":
	default:
		return info, false
	}
	for _, option := range omni.Options() {
		if option["value"] != mode {
			continue
		}
		info.Direction, info.Carrier = option["direction"], omni.Label(mode)
		info.Transport = "omni-" + mode
		info.Addr, info.PeerIP = peer.String(), peer.String()
		if port := fields["PORT"]; option["port"] != "" && inventoryPort(port) != "" {
			info.Addr, info.TunnelPort = net.JoinHostPort(info.PeerIP, port), port
		}
		info.Ports = omniForwardPorts(config, dir, mode)
		return info, true
	}
	return info, false
}

func omniForwardPorts(config fs.FS, dir, mode string) string {
	file := "pf.conf"
	if mode == "reverse-mux" {
		file = "mux.conf"
	}
	raw, _ := fs.ReadFile(config, path.Join(dir, file))
	var ports []string
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(string(raw), "\n") {
		parts := strings.Split(strings.TrimSpace(line), ":")
		entry := parts[0]
		if file == "pf.conf" {
			if len(parts) < 2 || (parts[0] != "tcp" && parts[0] != "udp") {
				continue
			}
			entry = parts[1]
		}
		if port := inventoryPort(entry); port != "" && !seen[port] {
			ports, seen[port] = append(ports, port), true
		}
	}
	return strings.Join(ports, ", ")
}

func gostTunnelInfo(info TunnelInfo, body []byte, _ fs.FS, _ string) (TunnelInfo, bool) {
	var cfg struct {
		ServeNodes []string
		ChainNodes []string
		Services   []struct{ Addr string }
		Chains     []struct {
			Hops []struct {
				Nodes []struct{ Addr string }
			}
		}
	}
	if json.Unmarshal(body, &cfg) != nil {
		return info, false
	}
	var listen, peer string
	switch {
	case len(cfg.ServeNodes) > 0:
		serve, err := url.Parse(cfg.ServeNodes[0])
		if err != nil {
			return info, false
		}
		info.Transport, info.Carrier = gostdirect.ModeV2, "GOST 2"
		listen = serve.Host
		if len(cfg.ChainNodes) > 0 {
			chain, err := url.Parse(cfg.ChainNodes[0])
			if err != nil {
				return info, false
			}
			peer = chain.Host
		}
	case len(cfg.Services) > 0:
		info.Transport, info.Carrier = gostdirect.ModeV3, "GOST 3"
		listen = cfg.Services[0].Addr
		if len(cfg.Chains) > 0 && len(cfg.Chains[0].Hops) > 0 && len(cfg.Chains[0].Hops[0].Nodes) > 0 {
			peer = cfg.Chains[0].Hops[0].Nodes[0].Addr
		}
	default:
		return info, false
	}
	_, localPort, err := net.SplitHostPort(listen)
	if err != nil || inventoryPort(localPort) == "" {
		return info, false
	}
	if peer == "" {
		info.Role, info.TunnelPort = "kharej", localPort
		return info, true
	}
	host, remotePort, err := net.SplitHostPort(peer)
	address, addrErr := netip.ParseAddr(host)
	if err != nil || addrErr != nil || !address.Is4() || address.IsUnspecified() || inventoryPort(remotePort) == "" {
		return info, false
	}
	info.Addr, info.PeerIP, info.TunnelPort, info.Ports = peer, host, remotePort, localPort
	return info, true
}

func inventoryPort(raw string) string {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 65535 {
		return ""
	}
	return strconv.Itoa(n)
}

func appendRoutedTunnels(rows []TunnelInfo, routed []routedTunnel, query func(...string) (string, error), since func([]string) map[string]time.Time) []TunnelInfo {
	if len(routed) == 0 {
		return rows
	}
	units := make([]string, 0, len(routed))
	for _, t := range routed {
		units = append(units, t.unit)
	}
	states := routedUnitStates(units, query)
	started := since(units)
	for _, t := range routed {
		info := t.info
		switch states[t.unit] {
		case "active", "reloading":
			info.State = "running"
			if at, ok := started[t.unit]; ok {
				info.Uptime = upFor(time.Since(at))
			}
		case "activating":
			info.State = "starting"
		case "failed":
			info.State = "offline"
		case "inactive", "deactivating":
			info.State = "stopped"
		default:
			info.State = "unknown"
		}
		rows = append(rows, info)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name == rows[j].Name {
			return rows[i].RoutedID < rows[j].RoutedID
		}
		return rows[i].Name < rows[j].Name
	})
	return rows
}

func routedUnitStates(units []string, query func(...string) (string, error)) map[string]string {
	out, _ := query(append([]string{"show", "--property=Id,ActiveState", "--"}, units...)...)
	states := make(map[string]string, len(units))
	for block := range strings.SplitSeq(strings.TrimSpace(out), "\n\n") {
		var unit, state string
		for line := range strings.SplitSeq(block, "\n") {
			if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
				switch key {
				case "Id":
					unit = value
				case "ActiveState":
					state = value
				}
			}
		}
		if unit != "" {
			states[unit] = state
		}
	}
	return states
}

func routedLogUnit(id string) (string, bool) {
	id, routed := strings.CutPrefix(id, "routed:")
	if !routed {
		return "", false
	}
	for _, prefix := range []string{"backpack-omni-", "bp-gost-direct-"} {
		if name, ok := strings.CutPrefix(id, prefix); ok && routedInstanceName.MatchString(name) {
			return id + ".service", true
		}
	}
	return "", false
}
