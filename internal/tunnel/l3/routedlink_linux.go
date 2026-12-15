//go:build linux

package l3

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/easytier"
	"github.com/backpack/backpack/internal/tunnel/mssclamp"
	"github.com/backpack/backpack/internal/vortexl2"
)

func (t *Tunnel) runRoutedLink(ctx context.Context) error {
	switch t.cfg.Carrier {
	case CarrierL2TPv3:
		return t.runL2TPv3(ctx)
	case CarrierWaterWall:
		return t.runWaterWall(ctx)
	case CarrierEasyTier:
		return t.runEasyTier(ctx)
	default:
		return t.runKernelGRE(ctx)
	}
}

func l2tpID(id uint32) string { return strconv.FormatUint(uint64(id), 10) }

func l2tpRule(iface string, remote net.IP) []string {
	return []string{"INPUT", "-p", "115", "-s", remote.String(),
		"-m", "comment", "--comment", "backpack-l2tpv3 " + iface, "-j", "ACCEPT"}
}

// removeOwnedL2TP cleans a session left after a forced exit. Matching the
// interface as well as the IDs prevents taking over another L2TP service.
// Temporary Connection Test interfaces (bpt*) are also reclaimed even when a
// crashed earlier run used different random L2TP tunnel/session IDs.
func removeOwnedL2TP(c Config) {
	tunnelID, sessionID := l2tpID(c.L2TPTunnelID), l2tpID(c.L2TPSessionID)
	out, err := exec.Command("ip", "l2tp", "show", "session", "tunnel_id", tunnelID, "session_id", sessionID).Output()
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			key, value, hasValue := strings.Cut(strings.TrimSpace(line), ":")
			if hasValue && strings.EqualFold(key, "interface name") && strings.TrimSpace(value) == c.Iface {
				_ = exec.Command("ip", "l2tp", "del", "session", "tunnel_id", tunnelID, "session_id", sessionID).Run()
				deleteEmptyL2TPTunnel(tunnelID)
				return
			}
		}
	}
	if strings.HasPrefix(c.Iface, "bpt") && linkExists(c.Iface) {
		removeStaleL2TPByIface(c.Iface)
	}
}

func removeStaleL2TPByIface(iface string) {
	out, err := exec.Command("ip", "l2tp", "show", "session").Output()
	if err != nil {
		return
	}
	curTunnel, curSession := "", ""
	for _, line := range strings.Split(string(out), "\n") {
		trimmed := strings.TrimSpace(line)
		fields := strings.Fields(trimmed)
		if len(fields) >= 5 && fields[0] == "Session" && fields[2] == "in" && fields[3] == "tunnel" {
			curSession, curTunnel = fields[1], fields[4]
			continue
		}
		key, value, hasValue := strings.Cut(trimmed, ":")
		if hasValue && strings.EqualFold(key, "interface name") && strings.TrimSpace(value) == iface && curTunnel != "" && curSession != "" {
			_ = exec.Command("ip", "l2tp", "del", "session", "tunnel_id", curTunnel, "session_id", curSession).Run()
			deleteEmptyL2TPTunnel(curTunnel)
			return
		}
	}
}

func deleteEmptyL2TPTunnel(id string) {
	out, err := exec.Command("ip", "l2tp", "show", "session").Output()
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 5 && fields[0] == "Session" && fields[2] == "in" && fields[3] == "tunnel" && fields[4] == id {
			return
		}
	}
	_ = exec.Command("ip", "l2tp", "del", "tunnel", "tunnel_id", id).Run()
}

func CleanupL2TP(c Config) {
	if c.Iface == "" {
		c.Iface = defaultIfaceName
	}
	removeOwnedL2TP(c)
	if ip := net.ParseIP(c.Addr); ip != nil {
		rule := l2tpRule(c.Iface, ip)
		for exec.Command("iptables", append([]string{"-D"}, rule...)...).Run() == nil {
		}
	}
}

func (t *Tunnel) runL2TPv3(ctx context.Context) error {
	c := t.cfg
	remote, err := resolveGREEndpoint(ctx, c.Addr, c.Carrier)
	if err != nil {
		return err
	}
	local := net.ParseIP(c.GRELocal)
	if local == nil {
		local, err = GRELocalToward(remote)
		if err != nil {
			return err
		}
	}
	for _, module := range []string{"l2tp_netlink", "l2tp_ip", "l2tp_eth"} {
		_ = exec.Command("modprobe", module).Run()
	}
	removeOwnedL2TP(c)
	if linkExists(c.Iface) {
		return fmt.Errorf("l3: interface %s is already in use", c.Iface)
	}
	tunnelID, sessionID := l2tpID(c.L2TPTunnelID), l2tpID(c.L2TPSessionID)
	endpoint := vortexl2.Endpoint{Local: local.String(), Remote: remote.String(), Interface: c.Iface,
		TunnelID: c.L2TPTunnelID, PeerTunnelID: c.L2TPPeerTunnelID, SessionID: c.L2TPSessionID, PeerSessionID: c.L2TPPeerSessionID}
	if c.L2TPVortex {
		err = endpoint.Create("tunnel")
	} else {
		err = run("ip", "l2tp", "add", "tunnel", "tunnel_id", tunnelID,
			"peer_tunnel_id", l2tpID(c.L2TPPeerTunnelID), "encap", "ip", "local", local.String(), "remote", remote.String())
	}
	if err != nil {
		return fmt.Errorf("l3: L2TPv3 tunnel creation failed: %w (requires the running kernel's l2tp_netlink and l2tp_ip modules)", err)
	}
	defer deleteEmptyL2TPTunnel(tunnelID)
	if c.L2TPVortex {
		err = endpoint.Create("session")
	} else {
		err = run("ip", "l2tp", "add", "session", "tunnel_id", tunnelID, "session_id", sessionID,
			"peer_session_id", l2tpID(c.L2TPPeerSessionID), "name", c.Iface)
	}
	if err != nil {
		return fmt.Errorf("l3: L2TPv3 Ethernet session creation failed: %w", err)
	}
	defer exec.Command("ip", "l2tp", "del", "session", "tunnel_id", tunnelID, "session_id", sessionID).Run()
	mtu := c.MTU
	if mtu == 0 {
		mtu = egressMTU(local)
		if mtu == 0 {
			mtu = 1500
		}
		// IPv4, the L2TPv3 session ID, the default L2-specific
		// sublayer, and the inner Ethernet header.
		mtu = max(minMTU, min(maxMTU, mtu-42))
	}
	steps, err := interfaceSteps(c.Iface, c.LocalIP, c.PeerIP, mtu, c.TxQueueLen)
	if err != nil {
		return err
	}
	if err := runIPSteps(steps); err != nil {
		return err
	}
	accept := installOuterAccept("iptables", l2tpRule(c.Iface, remote), t.log)
	defer accept.remove()
	mssclamp.Apply("l3", c.Iface, mtu, c.MSSClamp, t.log)
	link := &greLink{name: c.Iface, mssClamp: c.MSSClamp, mtu: mtu, log: t.log,
		cleanup: func() {}} // the kernel removes the interface with its session
	engine := "L2TPv3"
	if c.L2TPVortex {
		engine = "VortexL2 L2TPv3"
	}
	t.log.Infof("l3: %s up on %s, mtu %d (IP protocol 115)", engine, c.Iface, mtu)
	return t.watchRoutedLink(ctx, link, remote.String(), "IP protocol 115", nil)
}

func (t *Tunnel) runEasyTier(ctx context.Context) error {
	path, err := easytier.Binary()
	if err != nil {
		return err
	}
	c := t.cfg
	if linkExists(c.Iface) {
		return fmt.Errorf("l3: interface %s is already in use", c.Iface)
	}
	args := []string{"--instance-name", c.Iface, "--dev-name", c.Iface, "--ipv4", c.LocalIP,
		"--network-name", c.EasyTierNetwork, "--private-mode", "true",
		"--default-protocol", c.EasyTierProtocol,
		"--rpc-portal", "127.0.0.1:0", "--disable-ipv6",
		"--mtu", strconv.Itoa(c.MTU), "--manual-routes", c.PeerIP + "/32"}
	peer := c.PeerIP
	endpoint := c.EasyTierProtocol + "://" + c.Addr
	if c.Mode == ModeDial {
		args = append(args, "--no-listener", "--peers", endpoint)
		if host, _, err := net.SplitHostPort(c.Addr); err == nil {
			peer = host
		}
	} else {
		args = append(args, "--listeners", endpoint)
	}
	child, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(child, path, args...)
	cmd.Env = append(os.Environ(), "ET_NETWORK_SECRET="+c.Token)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		return fmt.Errorf("l3: start EasyTier: %w", err)
	}
	ended := make(chan struct{})
	var exitErr error
	go func() {
		exitErr = cmd.Wait()
		close(ended)
	}()
	defer func() { cancel(); <-ended }()
	startupTimeout := 12 * time.Second
	if os.Getenv(app.ConnTestParentPipe) == "1" {
		startupTimeout = easytier.TestInterfaceStartupTimeout
	}
	timeout := time.NewTimer(startupTimeout)
	defer timeout.Stop()
	for !linkExists(c.Iface) {
		select {
		case <-ctx.Done():
			return nil
		case <-ended:
			return fmt.Errorf("l3: EasyTier exited before creating %s: %v", c.Iface, exitErr)
		case <-timeout.C:
			return fmt.Errorf("l3: EasyTier did not create %s within %s", c.Iface, startupTimeout)
		case <-time.After(100 * time.Millisecond):
		}
	}
	if c.TxQueueLen > 0 {
		if err := run("ip", "link", "set", "dev", c.Iface, "txqueuelen", strconv.Itoa(c.TxQueueLen)); err != nil {
			return fmt.Errorf("l3: set EasyTier transmit queue: %w", err)
		}
	}
	mtu := c.MTU - easytier.EncryptedMTUOverhead
	mssclamp.Apply("l3", c.Iface, mtu, c.MSSClamp, t.log)
	link := &greLink{name: c.Iface, mssClamp: c.MSSClamp, mtu: mtu, log: t.log,
		cleanup: func() {}} // EasyTier owns the TUN device
	t.log.Infof("l3: EasyTier up on %s, mtu %d", c.Iface, mtu)
	return t.watchRoutedLink(ctx, link, peer, "EasyTier "+strings.ToUpper(c.EasyTierProtocol), ended)
}
