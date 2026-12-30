package webui

import (
	"encoding/json"
	"io/fs"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/gostdirect"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/omni"
)

var routedInstanceName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$")
var routedInterfaceName = regexp.MustCompile(`^bpo[A-Za-z0-9_-]{1,12}$`)
var temporaryOmniInstance = regexp.MustCompile("^bpct[a-f0-9]{12}$")

type routedTunnel struct {
	info       TunnelInfo
	unit       string
	registered bool
}

// Each manager writes its own persistent config and systemd unit. Read both
// directly so tunnels already created from a Setup link or CLI are discovered
// without an import. The connection test's transient instances are excluded.
func routedInventory(config, services fs.FS) []routedTunnel {
	var rows []routedTunnel
	for _, family := range []struct {
		dir, configName string
		unitName        func(string) string
		read            func(TunnelInfo, []byte, fs.FS, fs.FS, string) (TunnelInfo, bool)
	}{
		{"omnitunnel/inst", "instance.conf", omni.ServiceName, omniTunnelInfo},
		{"gost-direct", "gost.json", func(name string) string { return "bp-gost-direct-" + name + ".service" }, gostTunnelInfo},
	} {
		entries, _ := fs.ReadDir(config, family.dir)
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() || !routedInstanceName.MatchString(name) ||
				temporaryOmniInstance.MatchString(name) {
				continue
			}
			unit := family.unitName(name)
			unitFile, unitErr := fs.Stat(services, unit)
			registered := unitErr == nil && unitFile.Mode().IsRegular()
			dir := path.Join(family.dir, name)
			body, err := fs.ReadFile(config, path.Join(dir, family.configName))
			if err != nil {
				continue
			}
			info := TunnelInfo{Name: name, RoutedID: "routed:" + strings.TrimSuffix(unit, ".service"),
				Direction: "direct", Role: "iran", Ping: -1, State: "stopped"}
			parsed, ok := family.read(info, body, config, services, dir)
			if !ok {
				parsed = info
				if family.configName == "instance.conf" {
					parsed.Transport, parsed.Carrier = "omni", "OmniTunnel"
				} else {
					parsed.Transport, parsed.Carrier = gostdirect.ModeV3, "GOST"
				}
				parsed.Unrunnable = "Could not read this tunnel's configuration."
			}
			rows = append(rows, routedTunnel{parsed, unit, registered})
		}
	}
	return rows
}

func omniTunnelInfo(info TunnelInfo, body []byte, config, services fs.FS, dir string) (TunnelInfo, bool) {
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
		if routedInterfaceName.MatchString(fields["DEV"]) && mode != "hysteria" {
			info.Interface = fields["DEV"]
		}
		_, tokenErr := fs.Stat(config, path.Join(dir, "setup-token"))
		info.CanRoutedSetup = info.Role == "iran" && (mode != "hysteria" && mode != "reverse-mux" || tokenErr == nil)
		info.CanRoutedEdit = mode == "gre" && info.Role == "iran"
		privatePeer, _ := netip.ParseAddr(fields["PEER_ADDR"])
		info.MTProxy = info.Role == "iran" && (mode == "hysteria" || mode == "reverse-mux" || privatePeer.Is4() && privatePeer.IsPrivate() && omni.UsesNATForward(mode))
		info.Preset = omniCardPreset(info.Name, mode, fields, config, services, dir)
		return info, true
	}
	return info, false
}

func omniCardPreset(name, mode string, fields map[string]string, config, services fs.FS, dir string) string {
	body, _ := fs.ReadFile(config, path.Join(dir, "panel-settings.json"))
	var saved struct{ Preset string }
	if json.Unmarshal(body, &saved) == nil && saved.Preset != "" {
		return manage.PresetValueLabel(saved.Preset)
	}
	var value int
	switch mode {
	case "mux", "ws", "stripe":
		value, _ = strconv.Atoi(fields["NCONN"])
	case "hysteria":
		value, _ = strconv.Atoi(strings.TrimSuffix(fields["SHAPE"], "mbit"))
		if fields["SHAPE"] == "" || fields["SHAPE"] == "none" || fields["SHAPE"] == "0" {
			value = 200
		}
	default:
		value = omni.SetupOptionsFrom(services, name).Queue
		if value == 0 && mode == "gre" {
			value = 1000
		}
	}
	return cardPresetForTuning("omni-"+mode, value)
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

func gostTunnelInfo(info TunnelInfo, body []byte, config, services fs.FS, dir string) (TunnelInfo, bool) {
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
	unit, _ := fs.ReadFile(services, "bp-gost-direct-"+info.Name+".service")
	for line := range strings.SplitSeq(string(unit), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.TrimSpace(key) == "CPUWeight" {
			weight, _ := strconv.Atoi(strings.TrimSpace(value))
			info.Preset = cardPresetForTuning(info.Transport, weight)
		}
	}
	if peer == "" {
		info.Role, info.TunnelPort = "kharej", localPort
		return info, true
	}
	host, remotePort, err := net.SplitHostPort(peer)
	if err != nil || host == "" || inventoryPort(remotePort) == "" {
		return info, false
	}
	_, info.MTProxy = gostMTProxyMapping(body)
	info.Addr, info.PeerIP, info.TunnelPort, info.Ports = peer, cardPeerIP(host), remotePort, localPort
	_, err = fs.Stat(config, path.Join(dir, "setup-token"))
	info.CanRoutedSetup = err == nil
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
	return collectRoutedTunnels(rows, routed, query, since, true)
}

func collectRoutedTunnels(rows []TunnelInfo, routed []routedTunnel, query func(...string) (string, error), since func([]string) map[string]time.Time, maintain bool) []TunnelInfo {
	if len(routed) == 0 {
		return rows
	}
	units := make([]string, 0, len(routed))
	for _, t := range routed {
		units = append(units, t.unit)
	}
	states := routedUnitStates(units, query)
	started := since(units)
	var gost map[string]gostReading
	if maintain {
		gost = readGostTraffic(routed)
	}
	for _, t := range routed {
		info := t.info
		state := states[t.unit]
		if state == "" && !t.registered {
			info.State = "unregistered"
			rows = append(rows, info)
			continue
		}
		switch state {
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
		if info.Interface != "" {
			body, _ := fs.ReadFile(os.DirFS(app.ConfigDir), "omnitunnel/inst/"+info.Name+"/instance.conf")
			fillRoutedMetrics(&info, routedValues(string(body)), maintain)
		}
		if reading, ok := gost[info.Name]; ok && gostdirect.ModeVersion(info.Transport) != 0 {
			fillGostMetrics(&info, reading)
		} else if !maintain && gostdirect.ModeVersion(info.Transport) != 0 {
			dir := routedMetricsDir(info)
			counter, err := loadRoutedCounters(dir)
			if err == nil {
				applyRoutedCounters(&info, counter)
			}
			if cfg, err := gostdirect.ReadStatus(filepath.Dir(dir), info.Name); err == nil {
				fillGostPeerState(&info, cfg)
			}
		}
		if info.Role == "iran" && (info.State == "running" || info.State == "checking-peer") &&
			core.FileExists(filepath.Join(routedMetricsDir(info), "kharej-setup")) {
			if info.Transport == "omni-hysteria" {
				if hysteriaPeerCached(info.Name, info.PeerIP, started[t.unit]) {
					info.State, info.StateDetail = "online", "The new Kharej answered the authenticated Hysteria handshake."
				} else {
					info.State, info.StateDetail = "offline", "Waiting for the new Kharej"
				}
			} else {
				info.State, info.StateDetail = "offline", "Waiting for the new Kharej"
			}
		}
		if info.PeerIP != "" {
			locate(&info, info.PeerIP)
		}
		rows = append(rows, info)
	}
	addRoutedSamples(rows[len(rows)-len(routed):], routed)
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name == rows[j].Name {
			return rows[i].RoutedID < rows[j].RoutedID
		}
		return rows[i].Name < rows[j].Name
	})
	return rows
}

type cachedSystemctlResult struct {
	out string
	err error
}

var routedUnitQueryCache = core.NewTTLCache[cachedSystemctlResult](3*time.Second, time.Minute)

func cachedRoutedSystemctl(args ...string) (string, error) {
	if len(args) == 0 || args[0] != "show" {
		return manage.Systemctl(args...)
	}
	res := routedUnitQueryCache.Get(strings.Join(args, "\x00"), func() cachedSystemctlResult {
		out, err := manage.Systemctl(args...)
		return cachedSystemctlResult{out: out, err: err}
	})
	return res.out, res.err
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

func routedInterfaceTraffic(interfaces fs.FS, name string) (rx, tx uint64, ok bool) {
	if !routedInterfaceName.MatchString(name) {
		return 0, 0, false
	}
	read := func(counter string) (uint64, error) {
		body, err := fs.ReadFile(interfaces, path.Join(name, "statistics", counter))
		if err != nil {
			return 0, err
		}
		return strconv.ParseUint(strings.TrimSpace(string(body)), 10, 64)
	}
	rx, a := read("rx_bytes")
	tx, b := read("tx_bytes")
	return rx, tx, a == nil && b == nil
}
