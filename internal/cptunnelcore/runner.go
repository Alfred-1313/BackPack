package cptunnelcore

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/metrics"
	"github.com/backpack/backpack/internal/tunnel/portmap"
	"github.com/backpack/backpack/internal/utils/subproc"
)

const (
	Prefix     = "cptunnel-"
	DefaultSNI = "www.cloudflare.com"
)

var (
	tokenPattern     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	hostLabelPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
)

type Option struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Network  string   `json:"network"`
	Families []string `json:"families"`
}

func Options() []Option {
	return []Option{
		{ID: Prefix + "xhttp", Label: "Split XHTTP", Network: "tcp", Families: []string{"ipv4", "ipv6"}},
	}
}

func Transport(id string) Option {
	for _, opt := range Options() {
		if id == opt.ID || id == strings.TrimPrefix(opt.ID, Prefix) {
			return opt
		}
	}
	return Option{}
}

func LabelFor(id string) string { return Transport(id).Label }

func Profile(preset string) string {
	switch preset {
	case "balance", "aggressive":
		return preset
	default:
		return "turbo"
	}
}

// EffectiveDownloadPort returns the separate TLS download port on Kharej.
func EffectiveDownloadPort(c config.CPTunnelConfig) uint16 {
	if c.DownloadPort != 0 {
		return c.DownloadPort
	}
	if c.Port == 65535 {
		return 65534
	}
	return c.Port + 1
}

// EffectiveSNI returns the TLS server name / DownloadTLSName for the public path.
func EffectiveSNI(c config.CPTunnelConfig) string {
	sni := strings.ToLower(strings.TrimSpace(c.SNI))
	if sni == "" {
		return DefaultSNI
	}
	return sni
}

// EffectiveBackhaulMaxAge returns upload backhaul connection rotation seconds.
func EffectiveBackhaulMaxAge(c config.CPTunnelConfig) int {
	if c.BackhaulMaxAge > 0 {
		return c.BackhaulMaxAge
	}
	switch c.Profile {
	case "balance":
		return 300
	case "aggressive":
		return 60
	default:
		return 120
	}
}

// ProbeLoopbackPort derives a deterministic loopback-only health-probe port on
// Kharej outside Linux's ephemeral port range (32768-60999) so Iran can verify
// real split-path upload+download connectivity without ephemeral collisions.
func ProbeLoopbackPort(name, token string) uint16 {
	h := sha256.Sum256([]byte("cptunnel-probe-port-v1:" + name + ":" + token))
	return uint16(24000 + (binary.BigEndian.Uint16(h[:2]) % 8000))
}

func Validate(c config.CPTunnelConfig) error {
	if c.Side != "iran" && c.Side != "kharej" {
		return errors.New("CP-Tunnel side must be iran or kharej")
	}
	if LabelFor(c.Method) == "" || strings.HasPrefix(c.Method, Prefix) {
		return errors.New("unsupported CP-Tunnel transport")
	}
	if c.Port == 0 || !tokenPattern.MatchString(c.Token) {
		return errors.New("CP-Tunnel requires a backhaul port and a 64-character hexadecimal token")
	}
	dlPort := EffectiveDownloadPort(c)
	if dlPort == 0 || dlPort == c.Port {
		return errors.New("CP-Tunnel download port must differ from the backhaul port")
	}
	if c.Profile != "balance" && c.Profile != "turbo" && c.Profile != "aggressive" {
		return errors.New("select Balance, Turbo or Aggressive for the CP-Tunnel preset")
	}
	if c.MaxStreams < 0 || c.MaxStreams > 100000 {
		return errors.New("CP-Tunnel max_streams must be 0 (unlimited) or between 1 and 100000")
	}
	if c.BackhaulMaxAge != 0 && (c.BackhaulMaxAge < 30 || c.BackhaulMaxAge > 86400) {
		return errors.New("CP-Tunnel backhaul_max_age must be 0 (preset default) or between 30 and 86400 seconds")
	}
	if sni := strings.TrimSpace(c.SNI); sni != "" {
		if len(sni) > 253 || net.ParseIP(sni) != nil {
			return errors.New("enter a valid CP-Tunnel TLS SNI hostname")
		}
		for _, label := range strings.Split(strings.TrimSuffix(sni, "."), ".") {
			if !hostLabelPattern.MatchString(label) {
				return errors.New("enter a valid CP-Tunnel TLS SNI hostname")
			}
		}
	}
	iranIP, iranErr := netip.ParseAddr(strings.Trim(strings.TrimSpace(c.IranHost), "[]"))
	kharejIP, kharejErr := netip.ParseAddr(strings.Trim(strings.TrimSpace(c.KharejHost), "[]"))
	if iranErr != nil || kharejErr != nil || iranIP.IsUnspecified() || iranIP.IsMulticast() || kharejIP.IsUnspecified() || kharejIP.IsMulticast() {
		return errors.New("CP-Tunnel requires valid Iran and Kharej IP addresses")
	}
	if iranIP.Unmap().Is4() != kharejIP.Unmap().Is4() {
		return errors.New("CP-Tunnel Iran and Kharej endpoints must use the same IP family")
	}
	if len(c.Ports) > 256 || (len(c.Ports) > 0 && c.Side != "iran") || (len(c.Ports) == 0 && c.Side == "iran") {
		return errors.New("CP-Tunnel requires 1 to 256 forwarded ports on Iran only")
	}
	if c.Side == "iran" {
		if _, err := ParseForwards(c.Ports, c.AcceptUDP); err != nil {
			return err
		}
	}
	return nil
}

type ForwardRule struct {
	ListenHost string
	ListenPort uint16
	TargetHost string
	TargetPort uint16
	Network    string
}

func ParseForwards(rules []string, acceptUDP bool) ([]ForwardRule, error) {
	var out []ForwardRule
	seen := make(map[string]bool)
	for _, raw := range rules {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		network := "tcp"
		if acceptUDP {
			network = "tcp,udp"
		}
		if rest, ok := strings.CutPrefix(raw, "tcp:"); ok {
			network, raw = "tcp", rest
		} else if rest, ok := strings.CutPrefix(raw, "udp:"); ok {
			network, raw = "udp", rest
		}
		mappings, err := portmap.Expand([]string{raw}, "127.0.0.1")
		if err != nil {
			return nil, fmt.Errorf("CP-Tunnel port mapping %q: %w", raw, err)
		}
		for _, m := range mappings {
			lHost, lPortStr, err := net.SplitHostPort(m.Listen)
			if err != nil {
				return nil, err
			}
			lPort, err := strconv.ParseUint(lPortStr, 10, 16)
			if err != nil || lPort == 0 {
				return nil, fmt.Errorf("invalid CP-Tunnel listen port %q", lPortStr)
			}
			if lHost == "" {
				lHost = "0.0.0.0"
			}
			if len(m.Targets) != 1 {
				return nil, errors.New("CP-Tunnel uses one target per forwarded port")
			}
			tHost, tPortStr, err := net.SplitHostPort(m.Targets[0])
			if err != nil {
				return nil, err
			}
			tPort, err := strconv.ParseUint(tPortStr, 10, 16)
			if err != nil || tPort == 0 {
				return nil, fmt.Errorf("invalid CP-Tunnel target port %q", tPortStr)
			}
			if tHost == "" {
				tHost = "127.0.0.1"
			}
			key := fmt.Sprintf("%s:%d:%s", lHost, lPort, network)
			if seen[key] {
				return nil, fmt.Errorf("duplicate CP-Tunnel forwarded port %d", lPort)
			}
			seen[key] = true
			out = append(out, ForwardRule{
				ListenHost: lHost,
				ListenPort: uint16(lPort),
				TargetHost: tHost,
				TargetPort: uint16(tPort),
				Network:    network,
			})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("CP-Tunnel requires at least one forwarded port on Iran")
	}
	if len(out) > 256 {
		return nil, errors.New("CP-Tunnel supports at most 256 forwarded ports")
	}
	return out, nil
}

type nodeJSON struct {
	Role                  string   `json:"Role"`
	Upload                string   `json:"Upload"`
	Download              string   `json:"Download"`
	DownloadTLSName       string   `json:"DownloadTLSName"`
	Backhaul              string   `json:"Backhaul"`
	PublicListen          string   `json:"PublicListen"`
	BackListen            string   `json:"BackListen"`
	Core                  string   `json:"Core"`
	Admin                 string   `json:"Admin"`
	Path                  string   `json:"Path"`
	MaxStreams            int      `json:"MaxStreams"`
	BackhaulMaxAgeSeconds int      `json:"BackhaulMaxAgeSeconds,omitempty"`
	FrontNetworks         []string `json:"FrontNetworks"`
}

func BuildNodeJSON(c config.CPTunnelConfig, bundle CertBundle, publicListen, backListen, coreAddr, adminAddr string) ([]byte, error) {
	if err := Validate(c); err != nil {
		return nil, err
	}
	dlPort := EffectiveDownloadPort(c)
	sni := EffectiveSNI(c)
	uploadAddr := publicListen
	if c.Side != "iran" {
		uploadAddr = net.JoinHostPort(c.IranHost, strconv.Itoa(int(c.Port)))
	}
	n := nodeJSON{
		Role:            "exit",
		Upload:          uploadAddr,
		Download:        net.JoinHostPort(c.KharejHost, strconv.Itoa(int(dlPort))),
		DownloadTLSName: sni,
		Backhaul:        net.JoinHostPort(c.KharejHost, strconv.Itoa(int(c.Port))),
		PublicListen:    publicListen,
		BackListen:      backListen,
		Core:            coreAddr,
		Admin:           adminAddr,
		Path:            bundle.Path,
		MaxStreams:      c.MaxStreams,
	}
	if c.Side == "iran" {
		n.Role = "upload"
		n.BackListen = ""
		n.BackhaulMaxAgeSeconds = EffectiveBackhaulMaxAge(c)
	}
	return json.MarshalIndent(n, "", "  ")
}

func BuildIranXrayJSON(c config.CPTunnelConfig, bundle CertBundle, localUploadPort, localProbePort, remoteProbePort uint16) ([]byte, error) {
	rules, err := ParseForwards(c.Ports, c.AcceptUDP)
	if err != nil {
		return nil, err
	}
	inbounds := make([]any, 0, len(rules)+1)
	for i, r := range rules {
		inbounds = append(inbounds, map[string]any{
			"tag":      fmt.Sprintf("fwd-%d", i),
			"listen":   r.ListenHost,
			"port":     int(r.ListenPort),
			"protocol": "dokodemo-door",
			"settings": map[string]any{
				"address": r.TargetHost,
				"port":    int(r.TargetPort),
				"network": r.Network,
			},
		})
	}
	if localProbePort != 0 && remoteProbePort != 0 {
		inbounds = append(inbounds, map[string]any{
			"tag":      "bp-probe",
			"listen":   "127.0.0.1",
			"port":     int(localProbePort),
			"protocol": "dokodemo-door",
			"settings": map[string]any{
				"address": "127.0.0.1",
				"port":    int(remoteProbePort),
				"network": "tcp",
			},
		})
	}
	sni := EffectiveSNI(c)
	tlsVerify := map[string]any{
		"serverName":  sni,
		"fingerprint": "firefox",
		"alpn":        []string{"h2", "http/1.1"},
		"certificates": []any{
			map[string]any{
				"certificate": []string{string(bundle.CAPEM)},
				"usage":       "verify",
			},
		},
	}
	dlXHTTP := map[string]any{
		"path": bundle.Path,
		"mode": "auto",
	}
	var xmux map[string]any
	switch c.Profile {
	case "aggressive":
		xmux = map[string]any{"maxConcurrency": "2"}
	case "turbo":
		xmux = map[string]any{"maxConcurrency": "4"}
	default:
		xmux = map[string]any{"maxConcurrency": "8"}
	}
	extra := map[string]any{
		"scMaxEachPostBytes":   "131072",
		"scMinPostsIntervalMs": "10",
		"xmux":                 xmux,
		"downloadSettings": map[string]any{
			"address":       c.KharejHost,
			"port":          int(EffectiveDownloadPort(c)),
			"network":       "xhttp",
			"security":      "tls",
			"tlsSettings":   tlsVerify,
			"xhttpSettings": dlXHTTP,
		},
	}
	xhttpSettings := map[string]any{
		"path":  bundle.Path,
		"mode":  "packet-up",
		"extra": extra,
	}
	return json.MarshalIndent(map[string]any{
		"log":      map[string]any{"loglevel": "warning", "access": "none"},
		"inbounds": inbounds,
		"outbounds": []any{
			map[string]any{
				"tag":      "carrier",
				"protocol": "vless",
				"settings": map[string]any{
					"vnext": []any{
						map[string]any{
							"address": "127.0.0.1",
							"port":    int(localUploadPort),
							"users":   []any{map[string]any{"id": bundle.UUID, "encryption": "none"}},
						},
					},
				},
				"streamSettings": map[string]any{
					"network":       "xhttp",
					"security":      "tls",
					"tlsSettings":   tlsVerify,
					"xhttpSettings": xhttpSettings,
				},
			},
		},
	}, "", "  ")
}

func BuildExitXrayJSON(bundle CertBundle, corePort uint16) ([]byte, error) {
	return json.MarshalIndent(map[string]any{
		"log": map[string]any{"loglevel": "warning", "access": "none"},
		"inbounds": []any{
			map[string]any{
				"tag":      "carrier",
				"listen":   "127.0.0.1",
				"port":     int(corePort),
				"protocol": "vless",
				"settings": map[string]any{
					"clients":    []any{map[string]any{"id": bundle.UUID}},
					"decryption": "none",
				},
				"streamSettings": map[string]any{
					"network":       "xhttp",
					"xhttpSettings": map[string]any{"mode": "auto", "path": bundle.Path},
				},
			},
		},
		"outbounds": []any{
			map[string]any{"tag": "block", "protocol": "blackhole"},
			map[string]any{
				"tag":      "tunnel",
				"protocol": "freedom",
				"settings": map[string]any{
					"finalRules": []any{
						map[string]any{
							"action":  "allow",
							"network": "tcp,udp",
							"ip":      []string{"127.0.0.1/32", "::1/128"},
							"port":    "1-65535",
						},
					},
				},
			},
		},
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules": []any{
				map[string]any{
					"type":        "field",
					"inboundTag":  []string{"carrier"},
					"ip":          []string{"127.0.0.1/32", "::1/128"},
					"port":        "1-65535",
					"network":     "tcp,udp",
					"outboundTag": "tunnel",
				},
			},
		},
	}, "", "  ")
}

func statePath(name string) string {
	return filepath.Join("/run/backpack", "cptunnel-"+name+".connected")
}

func touchConnected(name string) {
	if name == "" {
		return
	}
	_ = os.MkdirAll("/run/backpack", 0o755)
	_ = os.WriteFile(statePath(name), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o644)
}

func clearConnected(name string) {
	if name != "" {
		_ = os.Remove(statePath(name))
	}
}

// Connected reports whether this CP-Tunnel instance verified live split-path
// connectivity within the last 15 seconds.
func Connected(name string) bool {
	if name == "" {
		return false
	}
	raw, err := readFile(statePath(name), 64)
	if err != nil {
		return false
	}
	ts, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return false
	}
	return time.Since(time.Unix(ts, 0)) <= 15*time.Second
}

func pickFreeLoopbackPort() (uint16, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	_, p, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseUint(p, 10, 16)
	return uint16(v), err
}

func waitTCPListen(ctx context.Context, addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		d := net.Dialer{Timeout: 250 * time.Millisecond}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			conn.Close()
			return nil
		}
		time.Sleep(120 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for %s", addr)
}

func probeResponse(token string, challenge []byte) []byte {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("cptunnel-probe-v1:"))
	mac.Write(challenge)
	return mac.Sum(nil)
}

func serveProbeResponder(ctx context.Context, name, token, peer string, port uint16) (func(), error) {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))))
	if err != nil {
		return nil, err
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(4 * time.Second))
				var challenge [16]byte
				if _, err := io.ReadFull(c, challenge[:]); err != nil {
					return
				}
				if _, err := c.Write(probeResponse(token, challenge[:])); err != nil {
					return
				}
				touchConnected(name)
				metrics.ReportPeer(peer)
			}(conn)
		}
	}()
	return func() { _ = ln.Close() }, nil
}

func probeOnce(ctx context.Context, localProbePort uint16, token string) bool {
	d := net.Dialer{Timeout: 4 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(localProbePort))))
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	var challenge [16]byte
	binary.BigEndian.PutUint64(challenge[:8], uint64(time.Now().UnixNano()))
	copy(challenge[8:], []byte("bp-probe"))
	if _, err := conn.Write(challenge[:]); err != nil {
		return false
	}
	want := probeResponse(token, challenge[:])
	got := make([]byte, len(want))
	if _, err := io.ReadFull(conn, got); err != nil {
		return false
	}
	return hmac.Equal(got, want)
}

type cpStatus struct {
	ActiveStreams     int64  `json:"active_streams"`
	UploadBodyBytes   uint64 `json:"upload_body_bytes"`
	DownloadBodyBytes uint64 `json:"download_body_bytes"`
}

func pollCPStatus(ctx context.Context, cpBin, workDir string) (cpStatus, error) {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, cpBin, "status")
	cmd.Env = append(os.Environ(), "CP_TUNNEL_DIR="+workDir)
	out, err := cmd.Output()
	if err != nil {
		return cpStatus{}, err
	}
	var st cpStatus
	if err := json.Unmarshal(bytes.TrimSpace(out), &st); err != nil {
		return cpStatus{}, err
	}
	return st, nil
}

func Run(ctx context.Context, name string, c config.CPTunnelConfig) error {
	if err := Validate(c); err != nil {
		return err
	}
	cpBin, err := BinaryPath()
	if err != nil {
		return fmt.Errorf("CP-Tunnel binary unavailable: %w", err)
	}
	xrayBin := ResolveXray()
	if xrayBin == "" {
		return errors.New("CP-Tunnel requires Xray core; install Xray via BackPack")
	}
	bundle, err := DeriveCerts(c.Token, EffectiveSNI(c), c.KharejHost)
	if err != nil {
		return err
	}

	work, err := os.MkdirTemp("", "backpack-cptunnel-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	defer clearConnected(name)

	// Write CP-Tunnel mTLS and public TLS material.
	linkCert, linkKey := bundle.ExitCertPEM, bundle.ExitKeyPEM
	if c.Side == "iran" {
		linkCert, linkKey = bundle.UploadCertPEM, bundle.UploadKeyPEM
	}
	for _, f := range []struct {
		name string
		data []byte
	}{
		{"link-ca.pem", bundle.CAPEM},
		{"link-cert.pem", linkCert},
		{"link-key.pem", linkKey},
		{"public.pem", bundle.PublicCertPEM},
		{"public.key", bundle.PublicKeyPEM},
	} {
		if err := os.WriteFile(filepath.Join(work, f.name), f.data, 0o600); err != nil {
			return err
		}
	}

	adminPort, err := pickFreeLoopbackPort()
	if err != nil {
		return err
	}
	adminAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(adminPort)))
	remoteProbePort := ProbeLoopbackPort(name, c.Token)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var xrayCfg []byte
	var nodeCfg []byte
	var localUploadPort, localProbePort, corePort uint16
	var stopProbe func()

	if c.Side == "iran" {
		localUploadPort, err = pickFreeLoopbackPort()
		if err != nil {
			return err
		}
		localProbePort, err = pickFreeLoopbackPort()
		if err != nil {
			return err
		}
		pubListen := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(localUploadPort)))
		nodeCfg, err = BuildNodeJSON(c, bundle, pubListen, "", "127.0.0.1:19081", adminAddr)
		if err != nil {
			return err
		}
		xrayCfg, err = BuildIranXrayJSON(c, bundle, localUploadPort, localProbePort, remoteProbePort)
		if err != nil {
			return err
		}
	} else {
		corePort, err = pickFreeLoopbackPort()
		if err != nil {
			return err
		}
		stopProbe, err = serveProbeResponder(runCtx, name, c.Token, c.IranHost, remoteProbePort)
		if err == nil {
			defer stopProbe()
		}
		dlListen := ":" + strconv.Itoa(int(EffectiveDownloadPort(c)))
		backListen := ":" + strconv.Itoa(int(c.Port))
		coreAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(corePort)))
		nodeCfg, err = BuildNodeJSON(c, bundle, dlListen, backListen, coreAddr, adminAddr)
		if err != nil {
			return err
		}
		xrayCfg, err = BuildExitXrayJSON(bundle, corePort)
		if err != nil {
			return err
		}
	}

	if err := os.WriteFile(filepath.Join(work, "node.json"), nodeCfg, 0o600); err != nil {
		return err
	}
	xrayPath := filepath.Join(work, "xray.json")
	if err := os.WriteFile(xrayPath, xrayCfg, 0o600); err != nil {
		return err
	}

	startChild := func(bin string, args []string, env []string) (*subproc.Process, error) {
		cmd := exec.Command(bin, args...)
		cmd.Env = env
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return subproc.Start(cmd)
	}

	cpEnv := append(os.Environ(), "CP_TUNNEL_DIR="+work)
	var cpProc, xrayProc *subproc.Process

	if c.Side == "kharej" {
		xrayProc, err = startChild(xrayBin, []string{"run", "-c", xrayPath}, os.Environ())
		if err != nil {
			return fmt.Errorf("start CP-Tunnel Xray exit core: %w", err)
		}
		if err := waitTCPListen(runCtx, net.JoinHostPort("127.0.0.1", strconv.Itoa(int(corePort))), 6*time.Second); err != nil {
			cancel()
			_ = xrayProc.Stop(4 * time.Second)
			return fmt.Errorf("CP-Tunnel Xray exit core did not start: %w", err)
		}
		cpProc, err = startChild(cpBin, []string{"serve"}, cpEnv)
		if err != nil {
			cancel()
			_ = xrayProc.Stop(4 * time.Second)
			return fmt.Errorf("start CP-Tunnel exit relay: %w", err)
		}
	} else {
		cpProc, err = startChild(cpBin, []string{"serve"}, cpEnv)
		if err != nil {
			return fmt.Errorf("start CP-Tunnel upload relay: %w", err)
		}
		if err := waitTCPListen(runCtx, net.JoinHostPort("127.0.0.1", strconv.Itoa(int(localUploadPort))), 6*time.Second); err != nil {
			cancel()
			_ = cpProc.Stop(4 * time.Second)
			return fmt.Errorf("CP-Tunnel upload relay did not start: %w", err)
		}
		xrayProc, err = startChild(xrayBin, []string{"run", "-c", xrayPath}, os.Environ())
		if err != nil {
			cancel()
			_ = cpProc.Stop(4 * time.Second)
			return fmt.Errorf("start CP-Tunnel Xray upload client: %w", err)
		}
	}

	// Background metrics + split-path connectivity monitor.
	var bgWG sync.WaitGroup
	bgWG.Add(1)
	go func() {
		defer bgWG.Done()
		var lastUp, lastDown uint64
		tick := time.NewTicker(3 * time.Second)
		defer tick.Stop()
		runCheck := func() {
			if st, err := pollCPStatus(runCtx, cpBin, work); err == nil {
				if st.UploadBodyBytes > lastUp {
					metrics.AddBytes(0, st.UploadBodyBytes-lastUp)
					lastUp = st.UploadBodyBytes
				}
				if st.DownloadBodyBytes > lastDown {
					metrics.AddBytes(st.DownloadBodyBytes-lastDown, 0)
					lastDown = st.DownloadBodyBytes
				}
				if c.Side == "kharej" && st.ActiveStreams > 0 {
					touchConnected(name)
					metrics.ReportPeer(c.IranHost)
				}
			}
			if c.Side == "iran" && localProbePort != 0 {
				if probeOnce(runCtx, localProbePort, c.Token) {
					touchConnected(name)
					metrics.ReportPeer(c.KharejHost)
				}
			}
		}
		time.Sleep(600 * time.Millisecond)
		runCheck()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-tick.C:
				runCheck()
			}
		}
	}()

	errCh := make(chan error, 2)
	go func() {
		err := cpProc.Wait()
		if err != nil {
			errCh <- fmt.Errorf("CP-Tunnel relay stopped: %w", err)
		} else {
			errCh <- errors.New("CP-Tunnel relay exited")
		}
	}()
	go func() {
		err := xrayProc.Wait()
		if err != nil {
			errCh <- fmt.Errorf("CP-Tunnel Xray helper stopped: %w", err)
		} else {
			errCh <- errors.New("CP-Tunnel Xray helper exited")
		}
	}()

	var firstErr error
	select {
	case <-ctx.Done():
		cancel()
	case firstErr = <-errCh:
		cancel()
	}
	var stopWG sync.WaitGroup
	stopWG.Add(2)
	go func() { defer stopWG.Done(); _ = cpProc.Stop(4 * time.Second) }()
	go func() { defer stopWG.Done(); _ = xrayProc.Stop(4 * time.Second) }()
	stopWG.Wait()
	<-errCh
	bgWG.Wait()
	if ctx.Err() != nil {
		return nil
	}
	return firstErr
}
