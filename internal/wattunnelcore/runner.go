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
)

const Prefix = "wattunnel-"

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

func Options() []Option {
	return []Option{{Prefix + "grpc", "gRPC / TLS"}, {Prefix + "h2c", "HTTP/2 (h2c)"}}
}

func LabelFor(id string) string {
	switch strings.TrimPrefix(id, Prefix) {
	case "grpc":
		return "gRPC / TLS"
	case "h2c":
		return "HTTP/2 (h2c)"
	default:
		return ""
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
	if c.Method != "grpc" && c.Method != "h2c" {
		return errors.New("unsupported WatTunnel transport")
	}
	if c.Port == 0 || !tokenPattern.MatchString(c.Token) {
		return errors.New("WatTunnel requires a tunnel port and a 64-character hexadecimal secret")
	}
	if connections(c.Profile) == 0 {
		return errors.New("select Balance, Turbo or Aggressive for WatTunnel")
	}
	for _, host := range []string{c.IranHost, c.KharejHost} {
		if ip, err := netip.ParseAddr(host); err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsMulticast() {
			continue
		}
		if host != "" || c.Direction == "direct" || c.IranHost == "" {
			return errors.New("WatTunnel in BackPack requires IPv4 endpoints")
		}
	}
	if len(c.Ports) == 0 || len(c.Ports) > 128 {
		return errors.New("WatTunnel requires 1 to 128 forwarded TCP ports")
	}
	binds := map[uint16]bool{}
	for _, mapping := range c.Ports {
		listen, target, pair := strings.Cut(mapping, "=")
		if !pair {
			target = listen
		}
		p, err := strconv.ParseUint(listen, 10, 16)
		d, destErr := strconv.ParseUint(target, 10, 16)
		if err != nil || destErr != nil || p == 0 || d == 0 {
			return errors.New("WatTunnel forwards use a port or a port=target-port pair")
		}
		if binds[uint16(p)] || c.Direction == "reverse" && uint16(p) == c.Port {
			return fmt.Errorf("WatTunnel cannot listen on TCP port %d twice", p)
		}
		binds[uint16(p)] = true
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
	port := strconv.Itoa(int(c.Port))
	if c.Listens() {
		fmt.Fprintf(&out, "listen: %s\n", net.JoinHostPort("0.0.0.0", port))
	} else {
		fmt.Fprintf(&out, "peer: %s\n", net.JoinHostPort(peer, port))
	}
	if c.Method == "grpc" {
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
	out.WriteString("ports:\n")
	seen := map[string]bool{}
	for _, mapping := range c.Ports {
		listen, target, pair := strings.Cut(mapping, "=")
		if !pair {
			target = listen
		}
		if c.Side == "iran" {
			fmt.Fprintf(&out, "  - %s:%s\n", listen, target)
		} else if !seen[target] {
			fmt.Fprintf(&out, "  - %s\n", target)
			seen[target] = true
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

func Connected(name string) bool {
	b, err := readFile(statePath(name), 64)
	if err != nil {
		return false
	}
	peer, err := netip.ParseAddrPort(strings.TrimSpace(string(b)))
	if err != nil || peer.Addr() != netip.MustParseAddr("127.0.0.1") {
		return false
	}
	res, err := statsClient.Get("http://" + peer.String() + "/stats")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var stats struct {
		Alive bool `json:"alive"`
	}
	body, err := readLimited(res.Body, 64<<10)
	return err == nil && res.StatusCode == http.StatusOK && json.Unmarshal(body, &stats) == nil && stats.Alive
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
	cmd := exec.CommandContext(ctx, filepath.Join(versionDir(tag), engine), "-config", path)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 4 * time.Second
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("WatTunnel engine stopped: %w", err)
	}
	return nil
}
