package core

import (
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/metrics"
	"github.com/backpack/backpack/internal/pahlavi"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/quota"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/utils/network"
)

// Tunnel is a discovered tunnel derived from a config file on disk.
type Tunnel struct {
	Name               string
	Role               string // "server" or "client"
	Transport          string
	Encryption         string // stream encryption (e.g. sudoku, ledger, tide, chameleon)
	Striped            bool   // reports speed = "stripe" (config.SpeedConfig)
	MatrixDirection    string
	EasyTierReverse    bool
	PenguHealthPort    uint16
	PenguDirection     string
	CTunnelDirection   string
	WatTunnelDirection string
	EZTunnelDirection  string
	Addr               string   // listener or dial target visible to the peer
	PeerAddr           string   // configured remote endpoint, if this side knows it
	Ports              []string // server only
	Service            string

	// Helper is the managed HTTPS carrier ("naive", "xhttp" or "reality")
	// whose helper the tunnel runs over its loopback tcp transport, and
	// Public the address that helper listens on (server) or dials (client):
	// where the far end really is, which Addr, the loopback target, is not.
	Helper string
	Public string

	// Unrunnable says why this tunnel's config can no longer start, in the
	// engine's own words; empty when it can. Set for the two kinds v2.0.0
	// took out — a [direct] stream tunnel, and an [l3] tunnel on the udp or
	// quic carrier (or on none, which meant udp). Such a tunnel is still
	// listed, so it can be seen, fixed or deleted: dropping it from the list
	// would leave an installed service that no screen shows.
	Unrunnable string
}

// IsDagger identifies a tunnel whose peer health is owned by DaggerConnect.
func (t Tunnel) IsDagger() bool { return strings.HasPrefix(t.Transport, "dagger/") }

// UsesExternalHelper is true when the data plane has its own health and counters.
func (t Tunnel) UsesExternalHelper() bool {
	return strings.HasPrefix(t.Transport, "paqet/") || strings.HasPrefix(t.Transport, "pahlavi/") || strings.HasPrefix(t.Transport, "ctunnel/") || strings.HasPrefix(t.Transport, "cptunnel/") || strings.HasPrefix(t.Transport, "wattunnel/") || strings.HasPrefix(t.Transport, "eztunnel/") || strings.HasPrefix(t.Transport, "udp2raw/") || t.IsDagger() || strings.HasPrefix(t.Transport, "backhaul/") || strings.HasPrefix(t.Transport, "pengu/")
}

// List scans the config directory and returns all tunnels, sorted by name.
func List() []Tunnel {
	var tunnels []Tunnel
	matches, _ := filepath.Glob(app.ConfigDir + "/*.toml")
	for _, path := range matches {
		var cfg config.Config
		if _, err := toml.DecodeFile(path, &cfg); err != nil {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(path), ".toml")
		t, ok := tunnelOf(name, cfg)
		if !ok {
			continue
		}
		tunnels = append(tunnels, t)
	}
	sort.Slice(tunnels, func(i, j int) bool { return tunnels[i].Name < tunnels[j].Name })
	return tunnels
}

// tunnelOf is what List makes of one parsed config, with no filesystem in it,
// so a test can hand it a file directly. false means the file describes no
// tunnel this machine lists.
func tunnelOf(name string, cfg config.Config) (Tunnel, bool) {
	t := Tunnel{Name: name, Service: app.ServiceName(name)}
	switch {
	case cfg.CPTunnel.Present():
		c := cfg.CPTunnel
		t.Role, t.Transport = "server", "cptunnel/"+c.Method
		peer := c.KharejHost
		if c.Side == "iran" {
			t.Ports = c.Ports
		} else {
			t.Role, peer = "client", c.IranHost
		}
		t.Addr = net.JoinHostPort(peer, strconv.Itoa(int(c.Port)))
		t.PeerAddr = t.Addr
	case cfg.CTunnel.Present():
		c := cfg.CTunnel
		t.Role, t.Transport, t.CTunnelDirection = "server", "ctunnel/"+c.Method, c.Direction
		peer := c.KharejHost
		if c.Side == "iran" {
			t.Ports = c.Ports
		} else {
			t.Role, peer = "client", c.IranHost
		}
		t.Addr = net.JoinHostPort(peer, strconv.Itoa(int(c.Port)))
		t.PeerAddr = t.Addr
	case cfg.UDP2Raw.Present():
		c := cfg.UDP2Raw
		t.Role, t.Transport = "server", "udp2raw/"+c.Method
		peer := c.KharejHost
		if c.Side == "iran" {
			t.Ports = []string{"udp:" + c.Listen + "=" + c.Target}
		} else {
			t.Role, peer = "client", c.IranHost
		}
		t.Addr = net.JoinHostPort(peer, strconv.Itoa(int(c.TunnelPort)))
		t.PeerAddr = t.Addr
	case cfg.WatTunnel.Present():
		c := cfg.WatTunnel
		t.Role, t.Transport, t.WatTunnelDirection = "server", "wattunnel/"+c.Method, c.Direction
		peer := c.KharejHost
		if c.Side == "iran" {
			t.Ports = c.Ports
		} else {
			t.Role, peer = "client", c.IranHost
		}
		t.Addr = peer
		if c.Port != 0 {
			t.Addr = net.JoinHostPort(peer, strconv.Itoa(int(c.Port)))
		}
		t.PeerAddr = t.Addr
	case cfg.EZTunnel.Present():
		c := cfg.EZTunnel
		t.Role, t.Transport, t.EZTunnelDirection = "server", "eztunnel/"+c.Method, c.Direction
		peer := c.KharejHost
		if c.Side == "iran" {
			t.Ports = c.Ports
		} else {
			t.Role, peer = "client", c.IranHost
		}
		t.Addr = net.JoinHostPort(peer, strconv.Itoa(int(c.Port)))
		t.PeerAddr = t.Addr
	case cfg.Paqet.Present():
		c := cfg.Paqet
		t.Role, t.Transport = "server", "paqet/kcp"
		t.Addr = net.JoinHostPort(c.KharejHost, strconv.Itoa(int(c.Port)))
		if c.Side == "iran" {
			t.Ports = c.Ports
		} else {
			t.Role = "client"
			t.Addr = net.JoinHostPort(c.IranHost, strconv.Itoa(int(c.Port)))
		}
		t.PeerAddr = t.Addr
	case cfg.Pahlavi.Present():
		c := cfg.Pahlavi
		t.Role, t.Transport = c.Role, "pahlavi/tcp"
		t.Addr = net.JoinHostPort(c.IranHost, strconv.Itoa(int(c.Port)))
		if c.Role == "server" {
			t.Ports = c.Ports
		}
		if t.Role == "client" {
			t.PeerAddr = t.Addr
		}
	case cfg.Matrix.Present():
		c := cfg.Matrix
		t.Role, t.Transport, t.Ports = "node", "matrix", c.Ports
		t.MatrixDirection = c.Direction
		if c.Local.Name == "main" {
			t.Role = "main"
		}
		t.Addr = net.JoinHostPort(c.Local.IP, strconv.Itoa(int(c.Local.Port)))
		if len(c.Peers) == 1 {
			t.PeerAddr = c.Peers[0].Address
		}
	case cfg.Pengu.Present():
		c := cfg.Pengu
		t.Role, t.Transport, t.Ports = "server", "pengu/"+c.Mode, c.Ports
		t.PenguDirection, t.Addr = c.Direction, c.KharejHost
		t.PenguHealthPort = c.HealthPort
		if c.Side == "kharej" {
			t.Role, t.Addr = "client", c.IranHost
		}
		if c.Port != 0 {
			port := c.Port
			if mode, ok := pengutunnel.Find(c.Mode); ok && mode.Dualway && c.Side == "kharej" {
				port = c.IranPort
			}
			t.Addr = net.JoinHostPort(t.Addr, strconv.Itoa(int(port)))
		}
		t.PeerAddr = t.Addr
	case cfg.Backhaul.Present():
		c := cfg.Backhaul
		t.Role, t.Transport, t.Ports = c.Role, "backhaul/"+c.Mode, c.Ports
		if c.Native {
			t.Transport = "native/" + c.Mode
			if t.Role == "server" {
				t.Addr = ":" + strconv.Itoa(int(c.Port))
				break
			}
		}
		t.Addr = net.JoinHostPort(c.IranHost, strconv.Itoa(int(c.Port)))
		if c.Mode == "tun-ipx" {
			t.Addr = c.KharejIP
			if t.Role == "client" {
				t.Addr = c.IranHost
			}
		}
		if t.Role == "client" || c.Mode == "tun-ipx" {
			t.PeerAddr = t.Addr
		}
	case cfg.Dagger.Present():
		t.Role = cfg.Dagger.Role
		t.Transport = "dagger/" + cfg.Dagger.Flavor
		host := cfg.Dagger.IranIP
		if cfg.Dagger.Flavor == "dc6" {
			host = cfg.Dagger.IranIPv6
		}
		switch t.Role {
		case "client":
			t.PeerAddr = host
		case "server":
			if cfg.Dagger.Flavor != "dc6" {
				host = "0.0.0.0"
			}
			if cfg.Dagger.Flavor == "tun" {
				t.PeerAddr = cfg.Dagger.KharejIP
			}
		}
		port := cfg.Dagger.Port
		if cfg.Dagger.Flavor == "tun" {
			port = 0
			if cfg.Dagger.TUNProfile == "tcp" || cfg.Dagger.TUNProfile == "udp" {
				port = cfg.Dagger.TUNPort
			}
		}
		t.Addr = host
		if port != 0 {
			t.Addr = net.JoinHostPort(host, strconv.Itoa(int(port)))
		}
		if t.Role == "server" && cfg.Dagger.Ports != "" {
			t.Ports = strings.FieldsFunc(cfg.Dagger.Ports, func(r rune) bool { return r == ',' || r == '\n' })
		}
	case cfg.Server.BindAddr != "":
		t.Role = "server"
		t.Transport = string(cfg.Server.Transport)
		t.Addr = cfg.Server.BindAddr
		t.Ports = cfg.Server.Ports
		t.Encryption = cfg.Server.EncryptionMode()
		t.Striped = cfg.Server.Stripes() > 0
		if cfg.Server.Gost.Enabled() {
			t.Transport, t.Addr, t.Public = "gost", cfg.Server.Gost.Listen, cfg.Server.Gost.Listen
		} else if cfg.Server.Naive.Mode == "anytls" {
			t.Transport, t.Addr, t.Public = "anytls", cfg.Server.Naive.Listen, cfg.Server.Naive.Listen
		} else if cfg.Server.Naive.Enabled() {
			t.Helper, t.Public = "naive", cfg.Server.Naive.Listen
		} else if cfg.Server.Xray.Enabled() {
			t.Helper, t.Public = cfg.Server.Xray.Mode, cfg.Server.Xray.Listen
		}
	case cfg.Client.RemoteAddr != "":
		t.Role = "client"
		t.Transport = string(cfg.Client.Transport)
		t.Addr = cfg.Client.RemoteAddr
		t.Encryption = cfg.Client.EncryptionMode()
		t.Striped = cfg.Client.Stripes() > 0
		if cfg.Client.Gost.Enabled() {
			t.Transport, t.Addr, t.Public = "gost", cfg.Client.Gost.Server, cfg.Client.Gost.Server
		} else if cfg.Client.Naive.Mode == "anytls" {
			t.Transport, t.Addr, t.Public = "anytls", cfg.Client.Naive.Server, cfg.Client.Naive.Server
		} else if cfg.Client.Naive.Enabled() {
			t.Helper, t.Public = "naive", cfg.Client.Naive.Server
		} else if cfg.Client.Xray.Enabled() {
			t.Helper, t.Public = cfg.Client.Xray.Mode, cfg.Client.Xray.Server
		}
		t.PeerAddr = t.Addr
	// A direct tunnel is listed on the same terms as a reverse tunnel, so it
	// can be started, stopped, watched and deleted from the same menu.
	// Without this it would run perfectly well and be invisible to every
	// management screen, which is worse than not working: nothing would say
	// why. The same holds for the two kinds that can no longer run — they
	// are listed with the reason, so they can still be fixed or deleted.
	case cfg.L3.Enabled():
		t.Role = L3Role(cfg.L3.Mode)
		t.Transport = "l3/" + OrDefault(cfg.L3.Carrier, "udp")
		t.EasyTierReverse = cfg.L3.Carrier == l3.CarrierEasyTier && cfg.L3.EasyTierReverse
		if t.EasyTierReverse {
			t.Role = L3Role("dial")
			if cfg.L3.Mode == "dial" {
				t.Role = L3Role("listen")
			}
		}
		t.Addr = cfg.L3.Addr
		carrier := cfg.L3.Carrier
		if cfg.L3.Mode == "dial" || l3.KernelCarrier(carrier) || carrier == l3.CarrierL2TPv3 || carrier == l3.CarrierWaterWall {
			t.PeerAddr = t.Addr
		}
		t.Ports = cfg.L3.Ports
		if l3.RemovedCarrier(cfg.L3.Carrier) {
			t.Unrunnable = strings.TrimPrefix(l3.RemovedCarrierError(cfg.L3.Carrier).Error(), "l3: ")
		}
	// After [l3], in the order the engine picks them.
	case cfg.Direct.Present():
		t.Role = "iran"
		if !cfg.Direct.OnIran() {
			t.Role = "kharej"
		}
		t.Transport = "direct/" + OrDefault(cfg.Direct.Transport, "tcp")
		t.Addr = cfg.Direct.Addr
		if t.Role == "iran" {
			t.PeerAddr = t.Addr
		}
		t.Ports = cfg.Direct.Ports
		t.Unrunnable = config.ErrDirectRemoved.Error()
	default:
		return t, false
	}
	return t, true
}

// LoadTunnelConfig reads a tunnel's full config file. Callers that need more
// than the summary List gives — preset, limits, certificate, fallbacks — read
// it through this rather than parsing the TOML themselves.
func LoadTunnelConfig(name string) (config.Config, error) {
	var cfg config.Config
	// The other half of the guard in LoadSpec: this is the direct tunnel's
	// reader, reached the same way from the same two places.
	if err := CheckName(name); err != nil {
		return cfg, err
	}
	_, err := toml.DecodeFile(app.ConfigPath(name), &cfg)
	return cfg, err
}

// Delete removes a tunnel: stops/disables the service, deletes the unit,
// config, any per-tunnel refresh script, and reloads systemd. Its traffic
// moves to the server's ledger (see metrics.Retire).
func Delete(name string) error {
	if err := CheckName(name); err != nil {
		return err
	}
	cfg, cfgErr := LoadTunnelConfig(name)
	service := app.ServiceName(name)
	if IsActive(service) || IsEnabled(service) {
		if err := DisableService(service); err != nil {
			return err
		}
	}
	if cfgErr == nil {
		if cfg.Dagger.Role == "server" && !cfg.Dagger.Free && cfg.Dagger.Flavor != "tun" && cfg.Dagger.KharejIP != "" {
			if err := daggerconnect.CleanupPeerGuard(name); err != nil {
				return err
			}
		}
		if cfg.Pahlavi.Role == "server" && cfg.Pahlavi.KharejHost != "" {
			if err := pahlavi.CleanupPeerFirewall(name); err != nil {
				return err
			}
		}
		if err := daggerconnect.CleanupTUN(name, cfg.Dagger); err != nil {
			return err
		}
		network.CleanupPckGuards(cfg.Server.Token, cfg.Client.Token, cfg.L3.Token)
		// A GRE engine takes its link down when it stops; one that was killed
		// could not, and the name would then refuse the next tunnel given it.
		if cfg.L3.Enabled() && l3.KernelCarrier(cfg.L3.Carrier) {
			l3.CleanupGRE(cfg.L3.Iface, strings.ToLower(strings.TrimSpace(cfg.L3.Carrier)), cfg.L3.Addr)
		}
		if cfg.L3.Enabled() && strings.EqualFold(strings.TrimSpace(cfg.L3.Carrier), l3.CarrierL2TPv3) {
			l3.CleanupL2TP(l3.Config{RoutedLinkSettings: cfg.L3.RoutedLinkSettings, Iface: cfg.L3.Iface, Addr: cfg.L3.Addr})
		}
		// And the rule that let its interface's traffic in, which a killed
		// engine left in place.
		if cfg.L3.Enabled() {
			l3.CleanupIfaceAccept(cfg.L3.Iface)
		}
	}
	removeUnit(name)
	removeScheduledRestart(name)
	os.Remove(app.ConfigPath(name))
	// What it carried stays in the server's total, and its own counters go
	// with it: the service is stopped by now, so its last write is in.
	_ = metrics.Retire(app.ConfigDir, name)
	// Its traffic limit goes with it: a new tunnel given the same name starts
	// with no limit and a count of zero, not with the old one's.
	_ = quota.Remove(app.ConfigDir, name)
	// And what it remembered about its peer: a new tunnel of the same name may
	// meet an older one. See network.PeerGuard.
	_ = os.Remove(network.PeerPinPath(app.ConfigPath(name)))
	deleteTunnelMeta(name)
	// The other end, if it was on a managed server, is left running there —
	// there is deliberately no operation that removes a tunnel on a node, and a
	// delete on this machine is not consent to one on another. What goes is
	// only the record that the two were a pair.
	//
	// A hook rather than a call: the pairing record belongs to the layer above
	// this one, and reaching up for it is what would make this package depend
	// on the package that depends on it.
	for _, f := range onDelete {
		f(name)
	}
	return DaemonReload()
}

// RestartAll restarts every discovered tunnel service and returns how many
// were restarted and how many failed.
func RestartAll() (ok, failed int) {
	for _, t := range List() {
		if err := RestartService(t.Service); err != nil {
			failed++
		} else {
			ok++
		}
	}
	return ok, failed
}

// Find returns one tunnel by name.
func Find(name string) (Tunnel, bool) {
	for _, t := range List() {
		if t.Name == name {
			return t, true
		}
	}
	return Tunnel{}, false
}

// onDelete are the cleanups the layers above this one register for a tunnel
// that is going away. See Delete.
var onDelete []func(name string)

// OnDelete registers a cleanup. Called at init time by the package that owns
// the state being cleaned up, so ordering never depends on what ran first.
func OnDelete(f func(name string)) { onDelete = append(onDelete, f) }
