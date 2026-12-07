package eztunnelcore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/metrics"
	"github.com/backpack/backpack/internal/tunnel/portmap"
	"golang.org/x/crypto/blake2s"
)

const keyAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

func checkSymbol(data string) byte {
	digest := blake2s.Sum256([]byte("eztunnel tunnel key check\x00" + data))
	return keyAlphabet[digest[0]&31]
}

func GenerateKey() (string, error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	for i := range raw {
		raw[i] = keyAlphabet[raw[i]&31]
	}
	return NormalizeKey(string(raw[:]) + string(checkSymbol(string(raw[:]))))
}

func NormalizeKey(s string) (string, error) {
	var key strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case '-', ' ', '\t':
			continue
		case 'i', 'l':
			r = '1'
		case 'o':
			r = '0'
		}
		if !strings.ContainsRune(keyAlphabet, r) || key.Len() == 25 {
			return "", errors.New("invalid EZTunnel key")
		}
		key.WriteRune(r)
	}
	raw := key.String()
	if len(raw) != 25 || checkSymbol(raw[:24]) != raw[24] {
		return "", errors.New("EZTunnel key must have 25 symbols and a valid checksum")
	}
	return fmt.Sprintf("%s-%s-%s-%s-%s", raw[0:5], raw[5:10], raw[10:15], raw[15:20], raw[20:25]), nil
}

func connections(profile string) int {
	switch profile {
	case "balance":
		return 2
	case "turbo":
		return 3
	case "aggressive":
		return 6
	default:
		return 0
	}
}

func validIP(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err == nil && !ip.IsUnspecified() && !ip.IsMulticast() && ip.Zone() == ""
}

type Forward struct {
	Kind   string `json:"type"`
	Bind   string `json:"bind"`
	Target string `json:"target"`
}

func Forwardings(ports []string, acceptUDP bool) ([]Forward, error) {
	var out []Forward
	seen := make(map[string]bool)
	for _, spec := range ports {
		var kinds []string
		switch {
		case strings.HasPrefix(spec, "udp:") || strings.HasPrefix(spec, "udp/"):
			kinds, spec = []string{"udp"}, spec[4:]
		case strings.HasPrefix(spec, "tcp:"):
			kinds, spec = []string{"tcp"}, spec[4:]
		case acceptUDP:
			kinds = []string{"tcp", "udp"}
		default:
			kinds = []string{"tcp"}
		}
		rows, err := portmap.Expand([]string{spec}, "127.0.0.1")
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if len(row.Targets) != 1 || strings.ContainsAny(row.Targets[0], "* \r\n\t") {
				return nil, errors.New("each EZTunnel forward needs one explicit target")
			}
			host, port, err := net.SplitHostPort(row.Listen)
			if err != nil {
				return nil, err
			}
			if host == "" {
				row.Listen = net.JoinHostPort("0.0.0.0", port)
			}
			bind, err := netip.ParseAddrPort(row.Listen)
			if err != nil || bind.Addr().Zone() != "" {
				return nil, errors.New("EZTunnel binds require a literal IP address")
			}
			row.Listen = bind.String()
			for _, kind := range kinds {
				id := kind + "/" + row.Listen
				if seen[id] {
					return nil, fmt.Errorf("duplicate %s forwarding address %s", kind, row.Listen)
				}
				seen[id] = true
				out = append(out, Forward{Kind: kind, Bind: row.Listen, Target: row.Targets[0]})
				if len(out) > 128 {
					return nil, errors.New("EZTunnel supports at most 128 forwarding rules per tunnel")
				}
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("add at least one EZTunnel forward")
	}
	return out, nil
}

func Validate(c config.EZTunnelConfig) error {
	switch {
	case c.Side != "iran" && c.Side != "kharej" || c.Direction != "direct" && c.Direction != "reverse":
		return errors.New("invalid EZTunnel endpoint or direction")
	case LabelFor(c.Method) == "" || Transport(c.Method).Method != c.Method:
		return errors.New("select an EZTunnel carrier")
	case c.Port == 0 || !validIP(c.IranHost) || (c.Direction == "direct" || c.KharejHost != "") && !validIP(c.KharejHost):
		return errors.New("EZTunnel requires a tunnel port and matching IP endpoints")
	case connections(c.Profile) == 0:
		return errors.New("select Balance, Turbo, or Aggressive for EZTunnel")
	case c.Lanes < 0 || c.Lanes > 16 || c.Method != "packet" && c.Lanes != 0:
		return errors.New("Parallax Packet allows 1 to 16 TCP lanes, or 0 for the default")
	}
	if err := validateSettings(c); err != nil {
		return err
	}
	if c.KharejHost != "" && netip.MustParseAddr(c.IranHost).Is4() != netip.MustParseAddr(c.KharejHost).Is4() {
		return errors.New("EZTunnel endpoint address families must match")
	}
	if _, err := NormalizeKey(c.Token); err != nil {
		return err
	}
	maps, err := Forwardings(c.Ports, c.AcceptUDP)
	if err != nil {
		return err
	}
	if c.Direction == "reverse" {
		for _, m := range maps {
			bind := netip.MustParseAddrPort(m.Bind)
			if m.Kind == Transport(c.Method).Network && bind.Port() == c.Port &&
				(bind.Addr().Is4() == netip.MustParseAddr(c.IranHost).Is4() || bind.Addr().IsUnspecified()) {
				return errors.New("an EZTunnel forward overlaps the carrier listener port")
			}
		}
	}
	return nil
}

const controlDir = "/run/backpack/eztunnel"

func controlPath(name string) string {
	id := sha256.Sum256([]byte(name))
	return filepath.Join(controlDir, fmt.Sprintf("%x.sock", id[:12]))
}

type Reading struct {
	OK       bool      `json:"ok"`
	Sessions int       `json:"sessions"`
	BytesIn  uint64    `json:"bytes_from_peer"`
	BytesOut uint64    `json:"bytes_to_peer"`
	RTTs     []float64 `json:"rtt_ms"`
}

func (r Reading) RTT() float64 {
	var total float64
	var count int
	for _, v := range r.RTTs {
		if v > 0 && v < 3600000 {
			total += v
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return total / float64(count)
}
func ReadStatus(name string) (Reading, error) {
	var status Reading
	conn, err := net.DialTimeout("unix", controlPath(name), 150*time.Millisecond)
	if err != nil {
		return status, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := io.WriteString(conn, "{\"cmd\":\"status\"}\n"); err != nil {
		return status, err
	}
	err = json.NewDecoder(io.LimitReader(conn, 64<<10)).Decode(&status)
	if err == nil && !status.OK {
		err = errors.New("EZTunnel control status unavailable")
	}
	return status, err
}
func Connected(name string) bool { r, e := ReadStatus(name); return e == nil && r.Sessions > 0 }
func collectMetrics(ctx context.Context, name string, c config.EZTunnelConfig) {
	var current Reading
	collector := metrics.NewCollector(app.ConfigDir, name, IDFor(c.Method), c.Side, func() uint64 { return current.BytesIn }, func() uint64 { return current.BytesOut })
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	defer collector.Write()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			status, err := ReadStatus(name)
			if err != nil {
				metrics.ClearPeer()
				continue
			}
			current = status
			if status.Sessions > 0 {
				peer := c.KharejHost
				if c.Side == "kharej" {
					peer = c.IranHost
				}
				metrics.ReportPeer(peer)
				if rtt := status.RTT(); rtt > 0 {
					metrics.ReportPeerRTT(time.Duration(rtt * float64(time.Millisecond)))
				}
			} else {
				metrics.ClearPeer()
			}
			_ = collector.Write()
		}
	}
}

func Run(ctx context.Context, name string, c config.EZTunnelConfig) error {
	tag, err := InstalledVersion()
	if err != nil {
		return err
	}
	body, err := Build(c)
	if err != nil {
		return err
	}
	clean, err := rawFirewall(ctx, name, c)
	if err != nil {
		return err
	}
	defer clean()
	work, err := os.MkdirTemp("", "backpack-eztunnel-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	path := filepath.Join(work, "eztunnel.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(versionDir(tag), engine), "--config", path)
	if err := os.MkdirAll(controlDir, 0700); err != nil {
		return err
	}
	socket := controlPath(name)
	defer os.Remove(socket)
	cmd.Env = append(os.Environ(), "EZTUNNEL_CONTROL="+socket)
	if _, err := os.Stat(app.ConfigPath(name)); err == nil {
		monitorCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); collectMetrics(monitorCtx, name, c) }()
		defer func() { stop(); <-done }()
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 4 * time.Second
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("EZTunnel %s stopped: %w", name, err)
	}
	return nil
}
