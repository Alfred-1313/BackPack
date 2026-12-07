package eztunnelcore

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/backpack/backpack/config"
)

func validateSettings(c config.EZTunnelConfig) error {
	o, s := Transport(c.Method), c.Settings
	for _, value := range []string{s.HTTPPath, s.HTTPHost, s.XHTTPMode, s.RawProfile, s.TunIran, s.TunKharej, s.MirageIran, s.MirageKharej} {
		if strings.IndexFunc(value, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
			return errors.New("EZTunnel settings cannot contain control characters")
		}
	}
	if c.Direction == "reverse" && !o.Reverse {
		return errors.New("this EZTunnel raw carrier uses a direct peer pair")
	}
	ip := netip.MustParseAddr(c.IranHost)
	if o.Raw && !ip.Is4() || c.Method == "tcp6" && !ip.Is6() {
		return errors.New("the selected EZTunnel carrier does not support this address family")
	}
	if s.MTU != 0 && (s.MTU < 512 || s.MTU > 9000) || s.Window != 0 && (s.Window < 16 || s.Window > 8192) {
		return errors.New("EZTunnel MTU must be 512–9000 and window 16–8192 (0 uses the core default)")
	}
	packet := slices.Contains([]string{"kcp", "fec-udp", "game", "packet", "fec-raw", "fec-raw-gaming"}, c.Method)
	if !packet && (s.MTU != 0 || s.Window != 0) {
		return errors.New("MTU and packet windows apply only to KCP/FEC carriers")
	}
	http := slices.Contains([]string{"http", "https", "ws", "wss", "xhttp", "xhttps"}, c.Method)
	if s.HTTPPath != "" && (!http || !strings.HasPrefix(s.HTTPPath, "/") || len(s.HTTPPath) > 256 || strings.ContainsAny(s.HTTPPath, "\r\n?# \t")) {
		return errors.New("HTTP path must start with / and contain no spaces, query or fragment")
	}
	if s.HTTPHost != "" && (c.Method != "xhttp" && c.Method != "xhttps" || len(s.HTTPHost) > 253 || strings.ContainsAny(s.HTTPHost, "/\\ \r\n\t")) {
		return errors.New("enter a valid XHTTP Host header")
	}
	if s.XHTTPMode != "" && (c.Method != "xhttp" && c.Method != "xhttps" || !slices.Contains([]string{"auto", "stream-up", "packet-up"}, s.XHTTPMode)) {
		return errors.New("select Auto, Stream Up, or Packet Up for XHTTP")
	}
	if s.RawProfile != "" && (!o.Raw || !slices.Contains([]string{"tcp", "udp", "icmp", "icmpv6", "bip", "gre", "ipip", "raw", "dns"}, s.RawProfile)) {
		return errors.New("select a supported raw packet profile")
	}
	if c.Method == "tun" {
		a, b := TunAddresses(c)
		ai, ae := netip.ParseAddr(a)
		bi, be := netip.ParseAddr(b)
		if ae != nil || be != nil || !ai.Is4() || !bi.Is4() || !ai.IsPrivate() || !bi.IsPrivate() || ai == bi {
			return errors.New("Raw TUN requires two different private IPv4 addresses")
		}
		if s.TunMTU != 0 && (s.TunMTU < 576 || s.TunMTU > 1400) {
			return errors.New("Raw TUN MTU must be 576–1400")
		}
	} else if s.TunIran != "" || s.TunKharej != "" || s.TunMTU != 0 {
		return errors.New("private tunnel addresses apply only to Raw TUN")
	}
	if c.Method == "game" {
		if GamePort(c) == 0 || GamePort(c) == c.Port || s.GameCopies < 0 || s.GameCopies > 4 {
			return errors.New("GAME needs a separate control/UDP port and 1–4 copies (0 uses 3)")
		}
	} else if s.GamePort != 0 || s.GameCopies != 0 {
		return errors.New("GAME options apply only to GAME")
	}
	if c.Method == "mirage" {
		if !s.MirageAcknowledged || !validIP(s.MirageIran) || !validIP(s.MirageKharej) || !netip.MustParseAddr(s.MirageIran).Is4() || !netip.MustParseAddr(s.MirageKharej).Is4() || s.MirageIran == c.IranHost || s.MirageKharej == c.KharejHost || s.RawProfile != "" && s.RawProfile != "tcp" {
			return errors.New("Mirage requires acknowledgement and authorized alternative IPv4 source addresses on both ends")
		}
	} else if s.MirageIran != "" || s.MirageKharej != "" || s.MirageAcknowledged {
		return errors.New("Mirage settings apply only to Mirage")
	}
	if c.Method == "game" {
		maps, err := Forwardings(c.Ports, c.AcceptUDP)
		if err != nil {
			return err
		}
		for _, m := range maps {
			a, _ := netip.ParseAddrPort(m.Bind)
			if a.Port() == GamePort(c) {
				return errors.New("a forward overlaps the GAME control/UDP port")
			}
		}
	}
	return nil
}
func GamePort(c config.EZTunnelConfig) uint16 {
	if c.Settings.GamePort != 0 {
		return c.Settings.GamePort
	}
	if c.Port == 65535 {
		return 0
	}
	return c.Port + 1
}
func TunAddresses(c config.EZTunnelConfig) (string, string) {
	key, _ := NormalizeKey(c.Token)
	h := sha256.Sum256([]byte(key))
	base := fmt.Sprintf("10.%d.%d.", 128+int(h[0])%64, h[1])
	a, b := base+strconv.Itoa(int(h[2]&252)+1), base+strconv.Itoa(int(h[2]&252)+2)
	if c.Settings.TunIran != "" {
		a = c.Settings.TunIran
	}
	if c.Settings.TunKharej != "" {
		b = c.Settings.TunKharej
	}
	return a, b
}
func TunName(c config.EZTunnelConfig) string {
	h := sha256.Sum256([]byte(c.Token))
	return fmt.Sprintf("bpez%x", h[:5])
}
func Build(c config.EZTunnelConfig) ([]byte, error) {
	if err := Validate(c); err != nil {
		return nil, err
	}
	key, _ := NormalizeKey(c.Token)
	o, s := Transport(c.Method), c.Settings
	bind := "0.0.0.0"
	if netip.MustParseAddr(c.IranHost).Is6() {
		bind = "::"
	}
	peer, local := c.KharejHost, c.IranHost
	if c.Side == "kharej" {
		peer, local = c.IranHost, c.KharejHost
	}
	host := peer
	if c.Listens() {
		host = bind
	}
	method := c.Method
	if method == "stream" || method == "packet" {
		method = "parallax"
	}
	if method == "game" {
		method = "fec-udp"
	}
	e := map[string]any{"addr": net.JoinHostPort(host, strconv.Itoa(int(c.Port))), "transport": method}
	n := map[string]any{"mode": "server", "tunnel_key": key, "server_dials": c.Direction == "direct" && !o.Raw}
	if c.Method == "stream" || c.Method == "packet" {
		parallax := map[string]any{"mode": c.Method}
		if c.Lanes != 0 {
			parallax["lanes"] = c.Lanes
		}
		e["parallax"] = parallax
	}
	if !c.Listens() && !o.Raw {
		e["connection_pool"] = connections(c.Profile)
		e["connection_pool_max"] = connections(c.Profile)
	}
	if slices.Contains([]string{"https", "wss", "xhttps"}, c.Method) {
		e["tls_auto"] = true
	}
	if s.HTTPPath != "" {
		e["http_path"] = s.HTTPPath
	}
	if c.Method == "xhttp" || c.Method == "xhttps" {
		x := map[string]any{}
		if s.HTTPHost != "" {
			x["host"] = s.HTTPHost
		}
		if s.XHTTPMode != "" {
			x["mode"] = s.XHTTPMode
		}
		e["xhttp"] = x
	}
	if c.Method == "kcp" {
		k := map[string]any{}
		if s.MTU != 0 {
			k["mtu"] = s.MTU
		}
		if s.Window != 0 {
			k["send_window"] = s.Window
			k["recv_window"] = s.Window
		}
		e["kcp"] = k
	} else if slices.Contains([]string{"fec-udp", "game", "packet", "fec-raw", "fec-raw-gaming"}, c.Method) {
		f := map[string]any{}
		if s.MTU != 0 {
			f["mtu"] = s.MTU
		}
		if s.Window != 0 {
			f["sndwnd"] = s.Window
			f["rcvwnd"] = s.Window
		}
		if c.Method == "fec-raw-gaming" {
			f["profile"] = "gaming"
		}
		e["fec"] = f
	}
	if o.Raw {
		profile := s.RawProfile
		if profile == "" {
			profile = "tcp"
		}
		r := map[string]any{"profile": profile, "local_ip": local, "peer_ip": peer, "l4_port": c.Port, "sock_buf": connections(c.Profile) * (1 << 20)}
		if c.Method == "mirage" {
			src := s.MirageIran
			if c.Side == "kharej" {
				src = s.MirageKharej
			}
			r["spoof_src_ip"] = src
			r["mirage_acknowledgement"] = "experimental-v1"
		}
		e["raw"] = r
	}
	if c.Method == "tun" {
		a, b := TunAddresses(c)
		if c.Side == "kharej" {
			a, b = b, a
		}
		mtu := s.TunMTU
		if mtu == 0 {
			mtu = 1280
		}
		n["tun"] = map[string]any{"name": TunName(c), "address": a, "peer_address": b, "mtu": mtu, "forwarding_port": 47475}
	}
	if c.Method == "game" {
		addr := bind
		if c.Side == "kharej" {
			addr = c.IranHost
		}
		copies := s.GameCopies
		if copies == 0 {
			copies = 3
		}
		n["gaming"] = map[string]any{"control_address": net.JoinHostPort(addr, strconv.Itoa(int(GamePort(c)))), "udp_bind": net.JoinHostPort(bind, strconv.Itoa(int(GamePort(c)))), "copies": copies}
	}
	maps, err := Forwardings(c.Ports, c.AcceptUDP)
	if err != nil {
		return nil, err
	}
	if c.Side == "iran" {
		e["maps"] = maps
		n["listeners"] = []any{e}
	} else {
		n["mode"] = "client"
		n["paths"] = []any{e}
		targets := []string{}
		for _, m := range maps {
			if !slices.Contains(targets, m.Target) {
				targets = append(targets, m.Target)
			}
		}
		n["allowed_targets"] = targets
	}
	return json.MarshalIndent(n, "", "  ")
}
