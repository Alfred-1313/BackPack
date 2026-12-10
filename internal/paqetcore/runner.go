// Package paqetcore runs the publisher's executable without replacing its wire
// protocol. JSON is accepted by its YAML loader and avoids string interpolation.
package paqetcore

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/peerprobe"
	"github.com/backpack/backpack/internal/tunnel/portmap"
	"github.com/backpack/backpack/internal/utils/network"
)

const Label = "Paqet"
const Transport = "paqet-kcp"
const Dir = "/usr/local/lib/backpack/helpers/paqet"

var helpers = []struct{ name, hash string }{{"paqet-linux-amd64", "53c0512daada1c6b2b5ed4493a7f52fb7a6d258413550a6a6daf11156b7c62e2"}}

func EnsureRuntime(ctx context.Context) error {
	// The publisher binary dynamically links libpcap. Do not install build tools.
	if out, err := exec.CommandContext(ctx, "ldconfig", "-p").Output(); err == nil && strings.Contains(string(out), "libpcap.so.0.8") {
		return nil
	}
	cmd := exec.CommandContext(ctx, "apt-get", "install", "-y", "--no-install-recommends", "libpcap0.8")
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Paqet requires libpcap.so.0.8: %w: %.500s", err, out)
	}
	return nil
}
func Ensure(ctx context.Context) error {
	if err := BinaryStatus(); err == nil {
		return EnsureRuntime(ctx)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return InstallUpdate(ctx, Version)
}
func BinaryStatus() error { _, _, _, err := installedPair(); return err }
func verifyBytes(_ string, b []byte, expected string) error {
	if len(b) < 64 || string(b[:4]) != "\x7fELF" || b[4] != 2 || b[5] != 1 || b[18] != 62 || b[19] != 0 || fmt.Sprintf("%x", sha256.Sum256(b)) != expected {
		return errors.New("Paqet Linux amd64 executable checksum mismatch")
	}
	return nil
}
func verifyPair(dir string, digests map[string]string) error {
	p := filepath.Join(dir, helpers[0].name)
	i, err := os.Lstat(p)
	if err != nil {
		return err
	}
	owner, ok := i.Sys().(*syscall.Stat_t)
	if !i.Mode().IsRegular() || i.Mode().Perm()&0022 != 0 || i.Mode().Perm()&0111 == 0 || !ok || owner.Uid != 0 {
		return errors.New("Paqet core must be a root-owned executable")
	}
	b, err := readFile(p, maxBinarySize)
	if err != nil {
		return err
	}
	return verifyBytes(helpers[0].name, b, digests[helpers[0].name])
}

type Forward struct {
	Listen   string `json:"listen"`
	Target   string `json:"target"`
	Protocol string `json:"protocol"`
}

func Forwards(c config.PaqetConfig) ([]Forward, error) {
	var result []Forward
	for _, rule := range c.Ports {
		protocols := []string{"tcp"}
		if c.AcceptUDP {
			protocols = append(protocols, "udp")
		}
		if s, ok := strings.CutPrefix(rule, "udp:"); ok {
			rule = s
			protocols = []string{"udp"}
		} else {
			rule = strings.TrimPrefix(rule, "tcp:")
		}
		mappings, err := portmap.Expand([]string{rule}, "127.0.0.1")
		if err != nil {
			return nil, err
		}
		for _, m := range mappings {
			if len(m.Targets) != 1 {
				return nil, errors.New("Paqet requires one destination per forwarded port")
			}
			host, _, _ := net.SplitHostPort(m.Listen)
			if host == "" {
				m.Listen = "0.0.0.0" + m.Listen
			}
			for _, p := range protocols {
				result = append(result, Forward{m.Listen, m.Targets[0], p})
			}
		}
	}
	if len(result) > 2048 {
		return nil, errors.New("too many Paqet forwards")
	}
	return result, nil
}
func Validate(c config.PaqetConfig) error {
	if c.Side != "iran" && c.Side != "kharej" {
		return errors.New("Paqet side must be iran or kharej")
	}
	for _, host := range []string{c.IranHost, c.KharejHost} {
		if ip := net.ParseIP(host); ip == nil || ip.To4() == nil {
			return errors.New("Paqet v2.5.0 requires IPv4 endpoints")
		}
	}
	if c.Port == 0 || len(c.Key) < 16 || len(c.Key) > 256 {
		return errors.New("Paqet needs a tunnel port and a shared key of 16 to 256 characters")
	}
	if c.Connections < 1 || c.Connections > 64 || c.MTU < 576 || c.MTU > 1500 {
		return errors.New("Paqet connections must be 1 to 64 and MTU 576 to 1500")
	}
	if !slices.Contains([]string{"normal", "fast", "fast2", "fast3", "manual"}, c.Mode) {
		return errors.New("unsupported Paqet KCP mode")
	}
	if !slices.Contains([]string{"aes-128-gcm", "aes", "aes-128", "aes-192", "salsa20", "sm4", "blowfish", "twofish", "xor", "none", "null"}, c.Cipher) {
		return errors.New("unsupported Paqet KCP cipher")
	}
	o := c.Options
	for _, v := range []int{o.PcapSockbuf, o.TCPBuf, o.UDPBuf, o.SMuxBuf, o.StreamBuf} {
		if v < 0 || v > 256<<20 {
			return errors.New("Paqet buffers must be 0 to 256 MiB")
		}
	}
	if o.Interval < 0 || o.Interval > 5000 || o.RcvWnd < 0 || o.RcvWnd > 65536 || o.SndWnd < 0 || o.SndWnd > 65536 || o.DataShards < 0 || o.DataShards > 128 || o.ParityShards < 0 || o.ParityShards > 128 {
		return errors.New("invalid Paqet manual KCP options")
	}
	for _, v := range []*int{o.Nodelay, o.NoCongestion} {
		if v != nil && (*v < 0 || *v > 1) {
			return errors.New("Paqet nodelay and nocongestion must be 0 or 1")
		}
	}
	if o.Resend != nil && (*o.Resend < 0 || *o.Resend > 10) {
		return errors.New("Paqet resend must be 0 to 10")
	}
	if c.Mode != "manual" && (o.Nodelay != nil || o.Interval != 0 || o.Resend != nil || o.NoCongestion != nil || o.RcvWnd != 0 || o.SndWnd != 0 || o.WDelay != nil || o.AckNoDelay != nil || o.SMuxBuf != 0 || o.StreamBuf != 0 || o.DataShards != 0 || o.ParityShards != 0) {
		return errors.New("select manual KCP mode to override its parameters")
	}
	if c.GatewayMAC != "" {
		if _, err := net.ParseMAC(c.GatewayMAC); err != nil {
			return err
		}
	}
	f, err := Forwards(c)
	if err != nil {
		return err
	}
	if c.Side == "iran" && len(f) == 0 {
		return errors.New("enter at least one Paqet forwarded port")
	}
	return validatePeerProbe(c, f)
}

// Build follows the publisher's server/client YAML, including PA flags,
// direct client forwards and the original KCP settings.
func Build(c config.PaqetConfig, path *network.PckPath) ([]byte, error) {
	if err := Validate(c); err != nil {
		return nil, err
	}
	if path == nil || path.LocalIP.To4() == nil || path.Iface == "" || len(path.NextHop) != 6 {
		return nil, errors.New("Paqet requires an Ethernet interface and gateway MAC")
	}
	server := c.Side == "kharej"
	port := 0
	if server {
		port = int(c.Port)
	}
	tcp := map[string]any{"local_flag": []string{"PA"}}
	if !server {
		tcp["remote_flag"] = []string{"PA"}
	}
	body := map[string]any{"role": map[bool]string{true: "server", false: "client"}[server], "log": map[string]any{"level": "info"},
		"network":   map[string]any{"interface": path.Iface, "ipv4": map[string]any{"addr": net.JoinHostPort(path.LocalIP.String(), strconv.Itoa(port)), "router_mac": path.NextHop.String()}, "tcp": tcp},
		"transport": map[string]any{"protocol": "kcp", "conn": c.Connections, "kcp": map[string]any{"key": c.Key, "mode": c.Mode, "block": c.Cipher, "mtu": c.MTU}}}
	o := c.Options
	transport := body["transport"].(map[string]any)
	netCfg := body["network"].(map[string]any)
	if o.PcapSockbuf != 0 {
		netCfg["pcap"] = map[string]any{"sockbuf": o.PcapSockbuf}
	}
	if o.TCPBuf != 0 {
		transport["tcpbuf"] = o.TCPBuf
	}
	if o.UDPBuf != 0 {
		transport["udpbuf"] = o.UDPBuf
	}
	if c.Mode == "manual" {
		k := transport["kcp"].(map[string]any)
		for name, v := range map[string]int{"interval": o.Interval, "rcvwnd": o.RcvWnd, "sndwnd": o.SndWnd, "smuxbuf": o.SMuxBuf, "streambuf": o.StreamBuf, "dshard": o.DataShards, "pshard": o.ParityShards} {
			if v != 0 {
				k[name] = v
			}
		}
		for name, v := range map[string]*int{"nodelay": o.Nodelay, "resend": o.Resend, "nocongestion": o.NoCongestion} {
			if v != nil {
				k[name] = *v
			}
		}
		for name, v := range map[string]*bool{"wdelay": o.WDelay, "acknodelay": o.AckNoDelay} {
			if v != nil {
				k[name] = *v
			}
		}
	}
	if server {
		body["listen"] = map[string]any{"addr": ":" + strconv.Itoa(int(c.Port))}
	} else {
		body["server"] = map[string]any{"addr": net.JoinHostPort(c.KharejHost, strconv.Itoa(int(c.Port)))}
		forwards, _ := Forwards(c)
		if c.Options.ProbePort != 0 {
			endpoint := peerprobe.Endpoint(c.Options.ProbePort)
			forwards = append(forwards, Forward{Listen: endpoint, Target: endpoint, Protocol: "tcp"})
		}
		body["forward"] = forwards
	}
	return json.MarshalIndent(body, "", "  ")
}

// Rules are scoped to the actual peer and raw tunnel port. Stop removes only
// this process's rules, leaving the host firewall and other tunnels intact.
func firewall(ctx context.Context, c config.PaqetConfig) (func(), error) {
	server := c.Side == "kharej"
	peer := c.KharejHost
	incoming, outgoing := "--sport", "--dport"
	if server {
		peer = c.IranHost
		incoming, outgoing = "--dport", "--sport"
	}
	comment := fmt.Sprintf("backpack-paqet-%d", os.Getpid())
	port := strconv.Itoa(int(c.Port))
	var applied [][]string
	cleanup := func() {
		for i := len(applied) - 1; i >= 0; i-- {
			a := append([]string(nil), applied[i]...)
			a[4] = "-D"
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			_ = exec.CommandContext(cleanupCtx, "iptables", a...).Run()
			cancel()
		}
	}
	for _, r := range [][]string{{"raw", "PREROUTING", "-s", peer, incoming, port, "-j", "NOTRACK"}, {"raw", "OUTPUT", "-d", peer, outgoing, port, "-j", "NOTRACK"}, {"mangle", "OUTPUT", "-d", peer, outgoing, port, "--tcp-flags", "RST", "RST", "-j", "DROP"}} {
		a := []string{"-w", "3", "-t", r[0], "-A", r[1], "-p", "tcp", "-m", "comment", "--comment", comment}
		a = append(a, r[2:]...)
		if out, err := exec.CommandContext(ctx, "iptables", a...).CombinedOutput(); err != nil {
			cleanup()
			return nil, fmt.Errorf("Paqet firewall: %w: %.400s", err, out)
		}
		applied = append(applied, a)
	}
	return cleanup, nil
}
func Run(ctx context.Context, name string, c config.PaqetConfig) error {
	if err := Validate(c); err != nil {
		return err
	}
	dir, _, _, err := installedPair()
	if err != nil {
		return err
	}
	if err := EnsureRuntime(ctx); err != nil {
		return err
	}
	peer := c.KharejHost
	if c.Side == "kharej" {
		peer = c.IranHost
	}
	path, err := network.DiscoverPckPath(net.ParseIP(peer), c.Interface, c.GatewayMAC)
	if err != nil {
		return err
	}
	b, err := Build(c, path)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "backpack-paqet-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	cfg := filepath.Join(work, "config.json")
	if err := os.WriteFile(cfg, b, 0600); err != nil {
		return err
	}
	clean, err := firewall(ctx, c)
	if err != nil {
		return err
	}
	defer clean()
	if c.Side == "kharej" {
		stopProbe, err := peerprobe.Serve(c.Options.ProbePort, c.Key)
		if err != nil {
			return err
		}
		defer stopProbe()
	}
	fmt.Printf("Paqet %s: %s on %s; KCP %s, MTU %d, %d connections\n", name, c.Side, path.Iface, c.Mode, c.MTU, c.Connections)
	cmd := exec.CommandContext(ctx, filepath.Join(dir, helpers[0].name), "run", "-c", cfg)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 4 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil
	}
	return err
}
