package backhaulpremium

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/peerprobe"
)

const Prefix = "backhaul-"

type Option struct {
	Value     string `json:"value"`
	Label     string `json:"label"`
	Direction string `json:"direction"`
}

var options = []Option{
	{"tcp", "TCP", "reverse"},
	{"tcpmux", "TCP Mux", "reverse"},
	{"xtcpmux", "XTcpMux", "reverse"},
	{"ws", "WS", "reverse"},
	{"wss", "WSS", "reverse"},
	{"wsmux", "WS Mux", "reverse"},
	{"wssmux", "WSS Mux", "reverse"},
	{"xwsmux", "XWsMux", "reverse"},
	{"anytls", "AnyTLS", "reverse"},
	{"tun-tcp", "TUN / TCP", "reverse"},
	{"tun-ipx", "TUN / IPX", "direct"},
}

func Options() []Option { return append([]Option(nil), options...) }

func Find(mode string) (Option, bool) {
	for _, option := range options {
		if option.Value == mode {
			return option, true
		}
	}
	return Option{}, false
}

var profiles = []string{"tcp", "udp", "icmp", "gre", "ipip", "bip"}

func Profiles() []string { return append([]string(nil), profiles...) }

func IsTUN(mode string) bool { return mode == "tun-tcp" || mode == "tun-ipx" }

func UsesTLS(mode string) bool { return mode == "wss" || mode == "wssmux" || mode == "anytls" }

// DefaultAnyTLSSNI matches the core publisher's interactive installer. TLS
// clients omit SNI for IP literals, which this core's AnyTLS listener refuses.
const DefaultAnyTLSSNI = "www.digikala.com"

func AnyTLSSNI(c config.BackhaulConfig) string {
	if c.TLSSNI != "" {
		return c.TLSSNI
	}
	if _, err := netip.ParseAddr(c.IranHost); err != nil {
		return c.IranHost
	}
	return DefaultAnyTLSSNI
}

func UsesWebSocket(mode string) bool {
	return mode == "ws" || mode == "wss" || mode == "wsmux" || mode == "wssmux" || mode == "xwsmux"
}

var dnsName = regexp.MustCompile("^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$")
var portRule = regexp.MustCompile("^[A-Za-z0-9.:[\\]-]+([=:][A-Za-z0-9.:[\\]-]+)*$")

func ValidEndpointHost(value string) bool {
	host, err := netip.ParseAddr(value)
	if err != nil {
		return dnsName.MatchString(value)
	}
	return !host.IsUnspecified() && !host.IsMulticast() && host.Zone() == ""
}

func Validate(c config.BackhaulConfig) error {
	if _, ok := Find(c.Mode); !ok {
		return errors.New("unknown Backhaul transport")
	}
	if c.Role != "server" && c.Role != "client" {
		return errors.New("invalid Backhaul endpoint role")
	}
	if c.Token == "" || len(c.Token) > 512 || strings.ContainsAny(c.Token, "\r\n\x00") {
		return errors.New("a Backhaul tunnel token is required")
	}
	if !ValidEndpointHost(c.IranHost) {
		return errors.New("enter the address of the Iran endpoint")
	}
	if c.Mode != "tun-ipx" && c.Port == 0 {
		return errors.New("enter a nonzero Backhaul listener port")
	}
	if c.Edge != "" && (!UsesWebSocket(c.Mode) || !ValidEndpointHost(c.Edge)) {
		return errors.New("enter an IPv4, IPv6 or hostname for the Backhaul WebSocket edge")
	}
	if c.TLSSNI != "" {
		_, ipErr := netip.ParseAddr(c.TLSSNI)
		if c.Mode != "anytls" || !ValidEndpointHost(c.TLSSNI) || ipErr == nil {
			return errors.New("enter a DNS hostname for the AnyTLS server name; IP addresses cannot send TLS SNI")
		}
	}
	if UsesTLS(c.Mode) && c.Role == "server" {
		if !path.IsAbs(c.CertFile) || !path.IsAbs(c.KeyFile) {
			return errors.New("enter absolute paths to the Backhaul TLS certificate and private key")
		}
	} else if c.CertFile != "" || c.KeyFile != "" {
		return errors.New("Backhaul TLS certificate and key paths belong to the TLS listener")
	}
	if c.AcceptUDP && (c.Mode != "tcp" || c.Role != "server") {
		return errors.New("UDP forwarding is available on the Backhaul TCP listener")
	}
	if c.Mode == "tun-ipx" {
		if c.MTU != 0 && (c.MTU < 576 || c.MTU > 1500) {
			return errors.New("Backhaul IPX MTU must be from 576 to 1500")
		}
		host, _ := netip.ParseAddr(c.IranHost)
		far, err := netip.ParseAddr(c.KharejIP)
		if err != nil || !host.Is4() || !far.Is4() || host == far || !host.IsGlobalUnicast() || !far.IsGlobalUnicast() {
			return errors.New("IPX needs two distinct IPv4 endpoints")
		}
		known := false
		for _, profile := range profiles {
			known = known || c.IPXProfile == profile
		}
		key, err := base64.StdEncoding.DecodeString(c.Token)
		if !known || err != nil || len(key) != 32 {
			return errors.New("select an IPX profile and use a 32-byte base64 key")
		}
	}
	if IsTUN(c.Mode) {
		near, err := netip.ParsePrefix(c.IranTunnel)
		far, farErr := netip.ParsePrefix(c.KharejTunnel)
		if err != nil || farErr != nil || !near.Addr().Is4() || !far.Addr().Is4() ||
			!near.Addr().IsGlobalUnicast() || !far.Addr().IsGlobalUnicast() || near.Addr() == far.Addr() ||
			near.Masked() != far.Masked() || c.HealthPort == 0 {
			return errors.New("enter distinct IPv4/CIDR tunnel addresses in the same subnet and a health port")
		}
	}
	if !c.Native && c.Mode == "tun-tcp" && (c.Lanes != 0 || c.HealthPort == c.Port ||
		c.PacketQueue < 0 || c.PacketQueue > 1024 || c.MTU != 0 && (c.MTU < 576 || c.MTU > 1500)) {
		return errors.New("invalid Backhaul TUN/TCP buffer, MTU or health port")
	}
	if !c.Native && !IsTUN(c.Mode) && (c.Lanes < 0 || c.Lanes > 16) {
		return errors.New("Backhaul connection pool must be from 1 to 16")
	}
	if m := c.Mux; !c.Native && m != nil {
		if IsTUN(c.Mode) || len(m.Backups) > 0 || m.MaxConnections != 0 || m.BandwidthMbps != 0 {
			return errors.New("this Backhaul core only accepts heartbeat, IPv6 and PROXY options for its mux transports")
		}
		interval, timeout := 10, 25
		if m.HeartbeatSeconds != 0 {
			interval = m.HeartbeatSeconds
		}
		if m.TimeoutSeconds != 0 {
			timeout = m.TimeoutSeconds
		}
		if interval < 1 || interval > 300 || timeout <= interval || timeout > 900 {
			return errors.New("Backhaul heartbeat timeout must exceed the interval")
		}
	}
	if c.Role == "client" && len(c.Ports) != 0 {
		return errors.New("Backhaul port mappings belong to Iran")
	}
	for _, rule := range c.Ports {
		if len(rule) > 160 || !portRule.MatchString(rule) {
			return fmt.Errorf("invalid Backhaul TCP mapping %q", rule)
		}
	}
	return nil
}

func DeviceName(name string) string {
	return fmt.Sprintf("bph%x", sha256.Sum256([]byte(name)))[:15]
}

// Build renders the native v2.0.3 TOML. iface is resolved on the endpoint
// that will run the core for IPX.
func Build(name string, c config.BackhaulConfig, iface string) ([]byte, error) {
	if err := Validate(c); err != nil {
		return nil, err
	}
	transport := map[string]any{"type": c.Mode, "heartbeat_interval": 10, "heartbeat_timeout": 25}
	tuning := map[string]any{"auto_tuning": false}
	doc := map[string]any{
		"transport": transport, "tuning": tuning,
		"logging":  map[string]any{"log_level": "info"},
		"security": map[string]any{"token": c.Token},
	}
	server := c.Role == "server"
	if c.Mode != "tun-ipx" {
		transport["nodelay"], transport["keepalive_period"] = true, 40
		port := strconv.Itoa(int(c.Port))
		if server {
			bind := ""
			if c.Mux != nil {
				if c.Mux.IPv6 != nil && !*c.Mux.IPv6 {
					bind = "0.0.0.0"
				}
				if c.Mux.ProxyProtocol {
					transport["proxy_protocol"] = true
				}
			}
			doc["listener"] = map[string]any{"bind_addr": net.JoinHostPort(bind, port)}
		} else {
			dialer := map[string]any{"remote_addr": net.JoinHostPort(c.IranHost, port),
				"dial_timeout": 10, "retry_interval": 3}
			if c.Edge != "" {
				dialer["edge_ip"] = c.Edge
			}
			doc["dialer"] = dialer
		}
	}
	if UsesTLS(c.Mode) {
		tlsFields := map[string]any{}
		if c.Mode == "anytls" {
			tlsFields["sni"] = AnyTLSSNI(c)
		}
		if server {
			tlsFields["tls_cert"], tlsFields["tls_key"] = c.CertFile, c.KeyFile
		}
		if len(tlsFields) > 0 {
			doc["tls"] = tlsFields
		}
	}
	if c.AcceptUDP {
		transport["accept_udp"] = true
		doc["accept_udp"] = map[string]any{"ring_size": 64, "frame_size": 2048, "peer_idle_timeout_s": 120, "write_timeout_ms": 3}
	}
	if m := c.Mux; m != nil {
		if m.HeartbeatSeconds > 0 {
			transport["heartbeat_interval"] = m.HeartbeatSeconds
		}
		if m.TimeoutSeconds > 0 {
			transport["heartbeat_timeout"] = m.TimeoutSeconds
		}
	}
	if IsTUN(c.Mode) {
		transport["type"] = "tun"
		queue := c.PacketQueue
		if queue == 0 {
			queue = 128
		}
		tuning["channel_size"] = queue
		local, remote, mtu := c.IranTunnel, c.KharejTunnel, 1500
		encap := "tcp"
		if !server {
			local, remote = remote, local
		}
		if c.Mode == "tun-ipx" {
			encap, mtu = "ipx", 1320
			tuning["workers"], tuning["batch_size"] = 1, 32
			near, peer := c.IranHost, c.KharejIP
			if !server {
				near, peer = peer, near
			}
			ipx := map[string]any{"mode": c.Role, "profile": c.IPXProfile, "listen_ip": near, "dst_ip": peer}
			if iface != "" {
				ipx["interface"] = iface
			}
			if c.IPXProfile == "icmp" {
				ipx["icmp_type"], ipx["icmp_code"] = 0, 0
			}
			doc["ipx"] = ipx
			doc["security"] = map[string]any{"enable_encryption": true, "algorithm": "aes-256-gcm",
				"psk": c.Token, "kdf_iterations": 100000}
		}
		if c.MTU != 0 {
			mtu = c.MTU
		}
		doc["tun"] = map[string]any{"encapsulation": encap, "name": DeviceName(name), "local_addr": local,
			"remote_addr": remote, "health_port": c.HealthPort, "mtu": mtu}
	} else {
		if !server {
			pool := c.Lanes
			if pool == 0 {
				pool = 8
			}
			transport["connection_pool"] = pool
		}
		if strings.HasSuffix(c.Mode, "mux") {
			doc["mux"] = map[string]any{"mux_version": 2, "mux_concurrency": 8, "mux_framesize": 32768,
				"mux_recievebuffer": 4194304, "mux_streambuffer": 2097152}
		}
	}
	if server {
		ports := append([]string{}, c.Ports...)
		if c.SetupProbePort != 0 && !IsTUN(c.Mode) {
			endpoint := peerprobe.Endpoint(c.SetupProbePort)
			ports = append(ports, endpoint+"="+endpoint)
		}
		mappings := map[string]any{"mapping": ports}
		if IsTUN(c.Mode) {
			mappings["forwarder"] = "backhaul"
		}
		doc["ports"] = mappings
	}
	var buf bytes.Buffer
	err := toml.NewEncoder(&buf).Encode(doc)
	return buf.Bytes(), err
}
