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
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/tunnel/portmap"
	"golang.org/x/crypto/blake2s"
)

const Prefix = "eztunnel-parallax-"

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

func Options() []Option {
	return []Option{{Prefix + "stream", "Parallax Stream"}, {Prefix + "packet", "Parallax Packet"}}
}

func LabelFor(id string) string {
	switch strings.TrimPrefix(id, Prefix) {
	case "stream":
		return "Parallax Stream"
	case "packet":
		return "Parallax Packet"
	default:
		return ""
	}
}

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
	case LabelFor(c.Method) == "" || c.Method != "stream" && c.Method != "packet":
		return errors.New("select a Parallax mode")
	case c.Port == 0 || !validIP(c.IranHost) || (c.Direction == "direct" || c.KharejHost != "") && !validIP(c.KharejHost):
		return errors.New("EZTunnel requires a tunnel port and matching IP endpoints")
	case connections(c.Profile) == 0:
		return errors.New("select Balance, Turbo, or Aggressive for EZTunnel")
	case c.Lanes < 0 || c.Lanes > 16 || c.Method == "stream" && c.Lanes != 0:
		return errors.New("Parallax Packet allows 1 to 16 TCP lanes, or 0 for the default")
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
			if m.Kind == "tcp" && bind.Port() == c.Port &&
				(bind.Addr().Is4() == netip.MustParseAddr(c.IranHost).Is4() || bind.Addr().IsUnspecified()) {
				return errors.New("an EZTunnel TCP forward overlaps the tunnel port")
			}
		}
	}
	return nil
}

type parallax struct {
	Mode  string `json:"mode"`
	Lanes int    `json:"lanes,omitempty"`
}

type endpoint struct {
	Address   string    `json:"addr"`
	Transport string    `json:"transport"`
	Parallax  parallax  `json:"parallax"`
	Pool      int       `json:"connection_pool,omitempty"`
	MaxPool   int       `json:"connection_pool_max,omitempty"`
	Maps      []Forward `json:"maps,omitempty"`
}

type nativeConfig struct {
	Mode        string     `json:"mode"`
	ServerDials bool       `json:"server_dials"`
	TunnelKey   string     `json:"tunnel_key"`
	Listeners   []endpoint `json:"listeners,omitempty"`
	Paths       []endpoint `json:"paths,omitempty"`
	Targets     []string   `json:"allowed_targets,omitempty"`
}

// Build keeps the logical server on Iran in both modes. Only the carrier
// listener and dialer switch sides. The client authorizes the exact mappings.
func Build(c config.EZTunnelConfig) ([]byte, error) {
	if err := Validate(c); err != nil {
		return nil, err
	}
	key, _ := NormalizeKey(c.Token)
	bind := "0.0.0.0"
	if !netip.MustParseAddr(c.IranHost).Is4() {
		bind = "::"
	}
	peer := c.KharejHost
	if c.Side == "kharej" {
		peer = c.IranHost
	}
	host := peer
	if c.Listens() {
		host = bind
	}
	e := endpoint{Address: net.JoinHostPort(host, strconv.Itoa(int(c.Port))),
		Transport: "parallax", Parallax: parallax{Mode: c.Method, Lanes: c.Lanes}}
	if !c.Listens() {
		e.Pool = connections(c.Profile)
		e.MaxPool = e.Pool
	}
	native := nativeConfig{TunnelKey: key, ServerDials: c.Direction == "direct"}
	maps, err := Forwardings(c.Ports, c.AcceptUDP)
	if err != nil {
		return nil, err
	}
	if c.Side == "iran" {
		e.Maps = maps
		native.Mode, native.Listeners = "server", []endpoint{e}
	} else {
		native.Mode, native.Paths = "client", []endpoint{e}
		seen := make(map[string]bool)
		for _, m := range maps {
			if !seen[m.Target] {
				native.Targets = append(native.Targets, m.Target)
				seen[m.Target] = true
			}
		}
	}
	return json.MarshalIndent(native, "", "  ")
}

const controlDir = "/run/backpack/eztunnel"

func controlPath(name string) string {
	id := sha256.Sum256([]byte(name))
	return filepath.Join(controlDir, fmt.Sprintf("%x.sock", id[:12]))
}

func Connected(name string) bool {
	conn, err := net.DialTimeout("unix", controlPath(name), 150*time.Millisecond)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(200 * time.Millisecond))
	if _, err := io.WriteString(conn, "{\"cmd\":\"status\"}\n"); err != nil {
		return false
	}
	var status struct {
		OK       bool `json:"ok"`
		Sessions int  `json:"sessions"`
	}
	return json.NewDecoder(io.LimitReader(conn, 64<<10)).Decode(&status) == nil && status.OK && status.Sessions > 0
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
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 4 * time.Second
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("EZTunnel %s stopped: %w", name, err)
	}
	return nil
}
