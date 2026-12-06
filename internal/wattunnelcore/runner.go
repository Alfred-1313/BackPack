package wattunnelcore

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/metrics"
)

const Prefix = "wattunnel-"

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Option struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Network   string `json:"network"`
	Port      bool   `json:"port"`
	Reverse   bool   `json:"reverse"`
	NeedsRoot bool   `json:"needsRoot"`
}

var modes = []Option{
	{Prefix + "grpc", "gRPC / TLS", "tcp", true, true, false},
	{Prefix + "h2c", "HTTP/2 (h2c)", "tcp", true, true, false},
	{Prefix + "icmp", "ICMP", "ip", false, true, true},
	{Prefix + "udp", "UDP", "udp", true, true, false},
	{Prefix + "tcp", "TCP", "tcp", true, true, false},
	{Prefix + "tls", "TLS", "tcp", true, true, false},
	{Prefix + "ws", "WebSocket", "tcp", true, true, false},
	{Prefix + "wss", "WebSocket / TLS", "tcp", true, true, false},
	{Prefix + "h2", "HTTP/2 / TLS", "tcp", true, true, false},
	{Prefix + "gre", "GRE", "ip", false, false, true},
	{Prefix + "ipip", "IP-in-IP", "ip", false, false, true},
	{Prefix + "ptcp", "Phantom TCP", "tcp", true, false, true},
	{Prefix + "spray", "Spray UDP", "udp", true, false, true},
	{Prefix + "sit", "SIT shape", "ip", false, false, true},
	{Prefix + "6to4", "6to4 shape", "ip", false, false, true},
	{Prefix + "xfrm-ipsec", "ESP shape", "ip", false, false, true},
	{Prefix + "etherip", "EtherIP shape", "ip", false, false, true},
	{Prefix + "l2tpv3", "L2TPv3 shape", "ip", false, false, true},
	{Prefix + "fou-gre", "FOU / GRE shape", "udp", true, false, false},
	{Prefix + "gue-ipip", "GUE / IPIP shape", "udp", true, false, false},
	{Prefix + "vxlan", "VXLAN shape", "udp", true, false, false},
	{Prefix + "geneve", "Geneve shape", "udp", true, false, false},
	{Prefix + "dnscrypt-udp", "DNSCrypt / UDP shape", "udp", true, false, false},
	{Prefix + "ntp-direct", "NTP shape", "udp", true, false, false},
	{Prefix + "openvpn-dco", "OpenVPN DCO shape", "udp", true, false, false},
	{Prefix + "srtp-direct", "SRTP shape", "udp", true, false, false},
}

func Options() []Option { return append([]Option(nil), modes...) }

func Transport(id string) Option {
	for _, option := range modes {
		if option.ID == Prefix+strings.TrimPrefix(id, Prefix) {
			return option
		}
	}
	return Option{}
}

func LabelFor(id string) string { return Transport(id).Label }

func PortEnd(c config.WatTunnelConfig) uint16 {
	if c.Method == "spray" && c.PortEnd != 0 {
		return c.PortEnd
	}
	return c.Port
}

func MTUMax(method string) int {
	switch method {
	case "tcp", "tls", "ws", "wss", "h2", "h2c", "grpc":
		return 16384
	case "sit", "6to4":
		return 1360
	case "etherip":
		return 1384
	case "xfrm-ipsec", "fou-gre", "gue-ipip", "vxlan", "geneve":
		return 1392
	case "l2tpv3", "openvpn-dco":
		return 1396
	case "dnscrypt-udp":
		return 1326
	case "ntp-direct":
		return 1336
	case "srtp-direct":
		return 1388
	case "gre":
		return 1364
	case "ipip", "spray":
		return 1372
	case "ptcp":
		return 1340
	default:
		return 1400
	}
}

func connections(preset string) int {
	switch preset {
	case "balance":
		return 4
	case "turbo":
		return 8
	case "aggressive":
		return 16
	}
	return 0
}

func Validate(c config.WatTunnelConfig) error {
	if c.Side != "iran" && c.Side != "kharej" || c.Direction != "direct" && c.Direction != "reverse" {
		return errors.New("invalid WatTunnel endpoint or direction")
	}
	option := Transport(c.Method)
	if option.ID == "" || option.ID != Prefix+c.Method || c.Direction == "reverse" && !option.Reverse {
		return errors.New("unsupported WatTunnel transport or direction")
	}
	if option.Port && c.Port == 0 || !tokenPattern.MatchString(c.Token) {
		return errors.New("WatTunnel requires a tunnel port and a 64-character hexadecimal secret")
	}
	if !option.Port && c.Port != 0 {
		return errors.New("this WatTunnel carrier uses a bare IP without a tunnel port")
	}
	if c.Method != "spray" && c.PortEnd != 0 || PortEnd(c) < c.Port || int(PortEnd(c))-int(c.Port) > 127 {
		return errors.New("Spray UDP requires a port range of 1 to 128 ports")
	}
	if c.MTU != 0 && (c.MTU < 256 || c.MTU > MTUMax(c.Method)) {
		return fmt.Errorf("WatTunnel MTU must be 256 to %d bytes, or blank for the core default", MTUMax(c.Method))
	}
	if connections(c.Profile) == 0 {
		return errors.New("select Balance, Turbo or Aggressive for WatTunnel")
	}
	for _, host := range []string{c.IranHost, c.KharejHost} {
		if ip, err := netip.ParseAddr(host); err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsMulticast() {
			continue
		}
		if host != "" || c.Direction == "direct" || !option.Port || c.IranHost == "" {
			return errors.New("WatTunnel in BackPack requires IPv4 endpoints")
		}
	}
	if len(c.Ports) == 0 || len(c.Ports) > 128 {
		return errors.New("WatTunnel requires 1 to 128 forwarded ports")
	}
	binds := map[string]bool{}
	for _, mapping := range c.Ports {
		network := "tcp"
		explicit := strings.HasPrefix(mapping, "tcp:") || strings.HasPrefix(mapping, "udp:")
		if strings.HasPrefix(mapping, "udp:") {
			network = "udp"
		}
		mapping = strings.TrimPrefix(strings.TrimPrefix(mapping, "tcp:"), "udp:")
		listen, target, pair := strings.Cut(mapping, "=")
		if !pair {
			target = listen
		}
		p, err := strconv.ParseUint(listen, 10, 16)
		d, destErr := strconv.ParseUint(target, 10, 16)
		if err != nil || destErr != nil || p == 0 || d == 0 {
			return errors.New("WatTunnel forwards use a port or a port=target-port pair")
		}
		networks := []string{network}
		if c.AcceptUDP && !explicit {
			networks = append(networks, "udp")
		}
		for _, protocol := range networks {
			bind := protocol + strconv.FormatUint(p, 10)
			if binds[bind] || c.Direction == "reverse" && protocol == option.Network && uint16(p) == c.Port {
				return fmt.Errorf("WatTunnel cannot listen on %s port %d twice", strings.ToUpper(protocol), p)
			}
			binds[bind] = true
		}
	}
	return nil
}

// tlsIdentity lets the Setup link authenticate the gRPC listener on either host.
// This key is distinct from the WatTunnel session key and scoped to this tunnel.
func tlsIdentity(token string) ([]byte, []byte, error) {
	seed := sha256.Sum256([]byte("BackPack WatTunnel TLS identity\x00" + token))
	key := ed25519.NewKeyFromSeed(seed[:])
	cert := x509.Certificate{
		SerialNumber: new(big.Int).SetBytes(seed[:16]),
		Subject:      pkix.Name{CommonName: "wattunnel.backpack.local"},
		DNSNames:     []string{"wattunnel.backpack.local"},
		NotBefore:    time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2075, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, &cert, &cert, key.Public(), key)
	if err != nil {
		return nil, nil, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	return der, private, err
}

// Build writes WatTunnel's YAML and its private files in a per-process directory.
func Build(work string, c config.WatTunnelConfig, metrics string) (string, error) {
	if err := Validate(c); err != nil {
		return "", err
	}
	role, peer := "client", c.KharejHost
	if c.Side == "kharej" {
		role, peer = "server", c.IranHost
	}
	keyFile := filepath.Join(work, "secret")
	if err := os.WriteFile(keyFile, []byte(c.Token+"\n"), 0600); err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "mode: %s\ncarrier: %s\nkey-file: %s\nconns: %d\nsessions: 1\nreverse: %t\n",
		role, c.Method, keyFile, connections(c.Profile), c.Direction == "reverse")
	option := Transport(c.Method)
	if option.Port {
		port := strconv.Itoa(int(c.Port))
		if c.Method == "spray" {
			port += "-" + strconv.Itoa(int(PortEnd(c)))
		}
		if c.Listens() {
			fmt.Fprintf(&out, "listen: %s\n", net.JoinHostPort("0.0.0.0", port))
		} else {
			fmt.Fprintf(&out, "peer: %s\n", net.JoinHostPort(peer, port))
		}
		if c.Method == "udp" && c.Direction == "reverse" && c.Side == "kharej" {
			fmt.Fprintf(&out, "listen: 0.0.0.0:0\n")
		}
	} else {
		fmt.Fprintf(&out, "peer: %s\n", peer)
	}
	out.WriteString("pairing: false\n")
	if c.MTU != 0 {
		fmt.Fprintf(&out, "mtu: %d\n", c.MTU)
	}
	if c.Method == "grpc" || c.Method == "tls" || c.Method == "wss" || c.Method == "h2" {
		cert, key, err := tlsIdentity(c.Token)
		if err != nil {
			return "", err
		}
		if c.Listens() {
			certPath, privPath := filepath.Join(work, "cert.pem"), filepath.Join(work, "key.pem")
			if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}), 0600); err != nil {
				return "", err
			}
			if err := os.WriteFile(privPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
				return "", err
			}
			fmt.Fprintf(&out, "tls-cert: %s\ntls-key: %s\n", certPath, privPath)
		} else {
			fmt.Fprintf(&out, "tls-pin: %x\nsni: wattunnel.backpack.local\n", sha256.Sum256(cert))
		}
	}
	if metrics != "" {
		fmt.Fprintf(&out, "metrics: %s\n", metrics)
	}
	if option.Network != "tcp" || c.Method == "ptcp" {
		fmt.Fprintf(&out, "win-max: %d\n", connections(c.Profile))
	}
	out.WriteString("ports:\n")
	seen := map[string]bool{}
	for _, mapping := range c.Ports {
		udp := strings.HasPrefix(mapping, "udp:")
		tcp := strings.HasPrefix(mapping, "tcp:")
		mapping = strings.TrimPrefix(strings.TrimPrefix(mapping, "udp:"), "tcp:")
		listen, target, pair := strings.Cut(mapping, "=")
		if !pair {
			target = listen
		}
		networks := []string{"/tcp"}
		if udp {
			networks = []string{"/udp"}
		} else if c.AcceptUDP && !tcp {
			networks = append(networks, "/udp")
		}
		for _, network := range networks {
			if c.Side == "iran" {
				fmt.Fprintf(&out, "  - %s:%s%s\n", listen, target, network)
			} else if !seen[target+network] {
				fmt.Fprintf(&out, "  - %s%s\n", target, network)
				seen[target+network] = true
			}
		}
	}
	return out.String(), nil
}

func statePath(name string) string {
	hash := sha256.Sum256([]byte(name))
	return filepath.Join("/run/backpack/wattunnel", hex.EncodeToString(hash[:12]))
}

var statsClient = &http.Client{Timeout: 400 * time.Millisecond,
	Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type Reading struct {
	Alive    bool    `json:"alive"`
	BytesIn  uint64  `json:"bytes_in_total"`
	BytesOut uint64  `json:"bytes_out_total"`
	RTT      float64 `json:"rtt_ms"`
}

func ReadStatus(name string) (Reading, error) {
	var stats Reading
	b, err := readFile(statePath(name), 64)
	if err != nil {
		return stats, err
	}
	peer, err := netip.ParseAddrPort(strings.TrimSpace(string(b)))
	if err != nil || peer.Addr() != netip.MustParseAddr("127.0.0.1") {
		return stats, errors.New("invalid WatTunnel metrics address")
	}
	res, err := statsClient.Get("http://" + peer.String() + "/stats")
	if err != nil {
		return stats, err
	}
	defer res.Body.Close()
	body, err := readLimited(res.Body, 64<<10)
	if err != nil {
		return stats, err
	}
	if res.StatusCode != http.StatusOK {
		return stats, errors.New("WatTunnel metrics unavailable")
	}
	err = json.Unmarshal(body, &stats)
	return stats, err
}

func Connected(name string) bool { status, err := ReadStatus(name); return err == nil && status.Alive }

func collectMetrics(ctx context.Context, name string, c config.WatTunnelConfig) {
	var current Reading
	collector := metrics.NewCollector(app.ConfigDir, name, Prefix+c.Method, c.Side,
		func() uint64 { return current.BytesIn }, func() uint64 { return current.BytesOut })
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	defer collector.Write()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			status, err := ReadStatus(name)
			if err != nil {
				continue
			}
			current = status
			if status.Alive {
				peer := c.KharejHost
				if c.Side == "kharej" {
					peer = c.IranHost
				}
				metrics.ReportPeer(peer)
				if status.RTT > 0 {
					metrics.ReportPeerRTT(time.Duration(status.RTT * float64(time.Millisecond)))
				}
			} else {
				metrics.ClearPeer()
			}
			_ = collector.Write()
		}
	}
}

func Run(ctx context.Context, name string, c config.WatTunnelConfig) error {
	tag, err := InstalledVersion()
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "backpack-wattunnel-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := listener.Addr().String()
	body, err := Build(work, c, addr)
	if err != nil {
		listener.Close()
		return err
	}
	path := filepath.Join(work, "tunnel.yml")
	listener.Close()
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		return err
	}
	state := statePath(name)
	if err := app.WriteFileAtomic(state, []byte(addr), 0600); err != nil {
		return err
	}
	defer os.Remove(state)
	// Temporary Connection Test configs live outside ConfigDir. Their private
	// metrics endpoint supplies readiness without leaving durable panel history.
	if _, err := os.Stat(app.ConfigPath(name)); err == nil {
		monitorCtx, stopMonitor := context.WithCancel(ctx)
		monitorDone := make(chan struct{})
		go func() { defer close(monitorDone); collectMetrics(monitorCtx, name, c) }()
		defer func() { stopMonitor(); <-monitorDone }()
	}
	cmd := exec.CommandContext(ctx, filepath.Join(versionDir(tag), engine), "-config", path)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 4 * time.Second
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("WatTunnel engine stopped: %w", err)
	}
	return nil
}
