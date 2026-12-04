package ctunnelcore

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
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
)

const Prefix = "ctunnel-"

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
var hostLabelPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

type Option struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Network string `json:"network"`
}

func Options() []Option {
	return []Option{
		{Prefix + "udpmux", "UDP Mux", "udp"},
		{Prefix + "game-kcp", "Gaming KCP", "udp"},
		{Prefix + "tcp", "TCP", "tcp"},
		{Prefix + "tcpmux", "TCP Mux", "tcp"},
		{Prefix + "pck", "PCK", "tcp"},
		{Prefix + "ws", "WS", "tcp"},
		{Prefix + "wsmux", "WS Mux", "tcp"},
		{Prefix + "wss", "WSS", "tcp"},
		{Prefix + "wssmux", "WSS Mux", "tcp"},
		{Prefix + "udp", "UDP", "udp"},
	}
}

func LabelFor(id string) string { return Transport(id).Label }

func Transport(id string) Option {
	for _, kind := range Options() {
		if id == kind.ID || id == strings.TrimPrefix(kind.ID, Prefix) {
			return kind
		}
	}
	return Option{}
}

func Profile(preset string) string {
	switch preset {
	case "balance":
		return "eco"
	case "aggressive":
		return "hyper"
	default:
		return "turbo"
	}
}

func Validate(c config.CTunnelConfig) error {
	if c.Side != "iran" && c.Side != "kharej" || c.Direction != "direct" && c.Direction != "reverse" {
		return errors.New("invalid C-Tunnel endpoint or direction")
	}
	if LabelFor(c.Method) == "" || strings.HasPrefix(c.Method, Prefix) {
		return errors.New("unsupported C-Tunnel transport")
	}
	if c.Port == 0 || !tokenPattern.MatchString(c.Token) {
		return errors.New("C-Tunnel requires a tunnel port and a 64-character hexadecimal secret")
	}
	if c.SNI != "" {
		if !strings.HasPrefix(c.Method, "ws") || len(c.SNI) > 253 {
			return errors.New("C-Tunnel Host / SNI requires a WebSocket transport and a valid hostname")
		}
		for _, label := range strings.Split(c.SNI, ".") {
			if !hostLabelPattern.MatchString(label) {
				return errors.New("enter a valid C-Tunnel Host / SNI hostname")
			}
		}
	}
	if c.Profile != "eco" && c.Profile != "turbo" && c.Profile != "hyper" {
		return errors.New("select Eco, Turbo or Hyper for the C-Tunnel profile")
	}
	for _, host := range []string{c.IranHost, c.KharejHost} {
		if ip, err := netip.ParseAddr(host); err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsMulticast() {
			continue
		}
		if host != "" || c.Direction == "direct" || c.IranHost == "" {
			return errors.New("C-Tunnel requires IPv4 endpoints")
		}
	}
	if len(c.Ports) > 256 || (len(c.Ports) > 0 && c.Side != "iran") || (len(c.Ports) == 0 && c.Side == "iran") {
		return errors.New("C-Tunnel requires 1 to 256 forwarded ports on Iran only")
	}
	binds := make(map[uint16]bool)
	for _, mapping := range c.Ports {
		listen, target, pair := strings.Cut(mapping, "=")
		if !pair {
			target = listen
		}
		port, err := strconv.ParseUint(listen, 10, 16)
		dest, destErr := strconv.ParseUint(target, 10, 16)
		if err != nil || destErr != nil || port == 0 || dest == 0 {
			return errors.New("C-Tunnel forwards use a port or a port=target-port pair")
		}
		if binds[uint16(port)] || (c.Listens() && uint16(port) == c.Port) {
			return fmt.Errorf("C-Tunnel cannot listen on port %d twice", port)
		}
		binds[uint16(port)] = true
	}
	return nil
}

func device(name string) string {
	hash := sha256.Sum256([]byte(name))
	return fmt.Sprintf("bpc%x", hash[:5])
}

func Connected(name string) bool {
	b, err := readFile(filepath.Join("/run/ctunnel/l4", device(name), "links"), 24)
	if err != nil {
		return false
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return err == nil && n > 0
}

// Build renders the original ctunnel-engine env format. The originating
// tunnel config retains the public addresses and the original port pairs.
func Build(name string, c config.CTunnelConfig) (string, error) {
	if err := Validate(c); err != nil {
		return "", err
	}
	local, remote := c.IranHost, c.KharejHost
	if c.Side == "kharej" {
		local, remote = remote, local
	}
	settings := [][2]string{
		{"DEV", device(name)}, {"ROLE", c.Side}, {"KIND", c.Method},
		{"LOCAL_IP", local}, {"REMOTE_IP", remote}, {"PORT", strconv.Itoa(int(c.Port))},
		{"SECRET", c.Token}, {"DIRECT_L4", strconv.FormatBool(c.Direction == "direct")},
		{"REVERSE", strconv.FormatBool(c.Direction == "reverse")},
		{"PROFILE", c.Profile}, {"SNI", c.SNI}, {"FORWARDS", strings.Join(c.Ports, " ")},
	}
	var out strings.Builder
	for _, setting := range settings {
		fmt.Fprintf(&out, "%s=%q\n", setting[0], setting[1])
	}
	return out.String(), nil
}

func Run(ctx context.Context, name string, c config.CTunnelConfig) error {
	body, err := Build(name, c)
	if err != nil {
		return err
	}
	tag, err := InstalledVersion()
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "backpack-ctunnel-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	path := filepath.Join(work, "tunnel.env")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		return err
	}
	state := filepath.Join("/run/ctunnel/l4", device(name))
	defer os.RemoveAll(state)
	cmd := exec.CommandContext(ctx, filepath.Join(versionDir(tag), engine), "-config", path)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 4 * time.Second
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("C-Tunnel engine stopped: %w", err)
	}
	return nil
}
