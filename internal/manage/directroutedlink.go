package manage

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/easytier"
	"github.com/backpack/backpack/internal/gretapcore"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/vortexl2"
)

func (n *NewDirectTunnel) setL2TPIDs(existing string) error {
	if n.L2TPTunnelID == 0 && n.L2TPPeerTunnelID == 0 && n.L2TPSessionID == 0 && n.L2TPPeerSessionID == 0 {
		n.L2TPTunnelID = 1000 + rand.Uint32N(1<<30)
		n.L2TPPeerTunnelID = 1000 + rand.Uint32N(1<<30)
		n.L2TPSessionID = n.L2TPTunnelID
		n.L2TPPeerSessionID = n.L2TPPeerTunnelID
	}
	if n.L2TPTunnelID == 0 || n.L2TPPeerTunnelID == 0 || n.L2TPSessionID == 0 || n.L2TPPeerSessionID == 0 {
		return fmt.Errorf("fill all four L2TPv3 IDs, or leave all four blank to choose them")
	}
	for _, t := range List() {
		if t.Name == existing {
			continue
		}
		cfg, err := LoadTunnelConfig(t.Name)
		if err == nil && cfg.L3.Carrier == l3.CarrierL2TPv3 && cfg.L3.L2TPTunnelID == n.L2TPTunnelID {
			return fmt.Errorf("L2TPv3 tunnel ID %d is already used on this server", n.L2TPTunnelID)
		}
	}
	return nil
}

func (n NewDirectTunnel) easyTierSpec(side directSide, existing string) (l3Spec, error) {
	port := strings.TrimSpace(n.TunnelPort)
	if !validPort(port) {
		return l3Spec{}, fmt.Errorf("choose an EasyTier port between 1 and 65535")
	}
	name := strings.TrimSpace(n.Name)
	if name == "" {
		name = freeName("easytier-" + side.String())
	}
	if !validName(name) {
		return l3Spec{}, fmt.Errorf("invalid tunnel name %q", name)
	}
	if name != existing && fileExists(app.ConfigPath(name)) {
		return l3Spec{}, fmt.Errorf("a tunnel named %q already exists", name)
	}
	protocol, err := easytier.Protocol(n.EasyTierProtocol)
	if err != nil {
		return l3Spec{}, err
	}
	host := "0.0.0.0"
	if n.SetupFamily == "ipv6" {
		host = "::"
	}
	token := strings.TrimSpace(n.Token)
	if (side == sideIran) != n.EasyTierReverse {
		host = strings.Trim(strings.TrimSpace(n.PeerAddr), "[]")
		if host == "" || strings.ContainsAny(host, "/ \t\r\n") || strings.Contains(host, ":") && net.ParseIP(host) == nil {
			return l3Spec{}, fmt.Errorf("enter a peer IP or hostname on the EasyTier dialing side")
		}
		if token == "" {
			return l3Spec{}, fmt.Errorf("enter the shared EasyTier network secret")
		}
	} else if token == "" {
		token = randomToken(64)
	}
	local, peer := strings.TrimSpace(n.LocalIP), strings.TrimSpace(n.PeerIP)
	if (local == "") != (peer == "") {
		return l3Spec{}, fmt.Errorf("enter both EasyTier tunnel addresses, or leave both empty to allocate a private subnet")
	}
	if local == "" {
		local, peer = freeL3Subnet(side)
	} else if owner := l3BlockOwner(local); owner != "" {
		return l3Spec{}, fmt.Errorf("the selected EasyTier subnet is already used by %s", owner)
	}
	spec := l3Spec{
		RoutedLinkSettings: n.RoutedLinkSettings,
		Name:               name, Side: side, Carrier: l3.CarrierEasyTier,
		Addr: net.JoinHostPort(host, port), Token: token, Iface: freeL3Iface(),
		LocalIP: local, PeerIP: peer, MTU: n.MTU, AutoMTU: n.AutoMTU, MSSClamp: n.MSSClamp,
		MaxConnections: n.MaxConnections, BandwidthMbps: n.BandwidthMbps,
	}
	spec.EasyTierNetwork = orDefault(strings.TrimSpace(n.EasyTierNetwork), "backpack")
	if n.EasyTierProtocol != "" {
		spec.EasyTierProtocol = protocol
	}
	findL3Preset(strings.ToLower(strings.TrimSpace(n.Preset))).apply(&spec)
	if side == sideIran {
		spec.Ports, spec.AcceptUDP = parsePorts(n.Ports), n.AcceptUDP
		if err := validatePortSpecs(spec.Ports); err != nil {
			return l3Spec{}, err
		}
	}
	return spec, nil
}

var (
	kernelModulesMu        sync.Mutex
	kernelModuleCheck      = kernelModulePresent
	kernelModulesInstaller = installExtraKernelModules
)

func kernelModulePresent(module string) bool {
	if _, err := os.Stat("/sys/module/" + module); err == nil {
		return true
	}
	return exec.Command("modprobe", "-n", module).Run() == nil
}

func routedKernelModules(carrier string) (string, []string) {
	switch strings.ToLower(strings.TrimSpace(carrier)) {
	case l3.CarrierGRETAP:
		return "GRETAP", []string{"gre", "ip_gre"}
	case l3.CarrierL2TPv3:
		return "L2TPv3", []string{"l2tp_netlink", "l2tp_ip", "l2tp_eth"}
	}
	return "", nil
}

func runningKernelRelease() string {
	out, err := exec.Command("uname", "-r").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func installExtraKernelModules(ctx context.Context) error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return nil
	}
	release := runningKernelRelease()
	if release == "" {
		return fmt.Errorf("could not detect running kernel release")
	}
	if _, err := exec.LookPath("apt-get"); err == nil {
		pkg := "linux-modules-extra-" + release
		if exec.CommandContext(ctx, "apt-cache", "show", pkg).Run() != nil {
			update := exec.CommandContext(ctx, "apt-get", "update", "-qq")
			update.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
			_ = update.Run()
		}
		if exec.CommandContext(ctx, "apt-cache", "show", pkg).Run() != nil {
			return fmt.Errorf("package %s is not available in apt", pkg)
		}
		install := exec.CommandContext(ctx, "apt-get", "install", "-y", "--no-install-recommends", pkg)
		install.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		if out, err := install.CombinedOutput(); err != nil {
			msg := strings.TrimSpace(string(out))
			if msg != "" {
				return fmt.Errorf("install %s: %s", pkg, msg)
			}
			return fmt.Errorf("install %s: %w", pkg, err)
		}
		_ = exec.CommandContext(ctx, "depmod", "-a").Run()
		return nil
	}
	for _, mgr := range []string{"dnf", "yum"} {
		if _, err := exec.LookPath(mgr); err == nil {
			pkg := "kernel-modules-extra-" + release
			install := exec.CommandContext(ctx, mgr, "install", "-y", pkg)
			if out, err := install.CombinedOutput(); err != nil {
				msg := strings.TrimSpace(string(out))
				if msg != "" {
					return fmt.Errorf("install %s: %s", pkg, msg)
				}
				return fmt.Errorf("install %s: %w", pkg, err)
			}
			_ = exec.CommandContext(ctx, "depmod", "-a").Run()
			return nil
		}
	}
	return fmt.Errorf("no supported package manager found to install extra kernel modules for %s", release)
}

func ensureRoutedKernelModules(ctx context.Context, carrier string) error {
	label, modules := routedKernelModules(carrier)
	if len(modules) == 0 {
		return nil
	}
	missing := func() string {
		for _, module := range modules {
			if !kernelModuleCheck(module) {
				return module
			}
		}
		return ""
	}
	if missing() == "" {
		return nil
	}
	kernelModulesMu.Lock()
	defer kernelModulesMu.Unlock()
	if missing() == "" {
		return nil
	}
	installCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	_ = kernelModulesInstaller(installCtx)
	if mod := missing(); mod != "" {
		if rel := runningKernelRelease(); rel != "" {
			return fmt.Errorf("this server's running kernel (%s) is missing %s; install linux-modules-extra-%s (or your distro's %s kernel modules)", rel, mod, rel, label)
		}
		return fmt.Errorf("this server's running kernel is missing %s; install its %s kernel modules", mod, label)
	}
	return nil
}

func routedLinkRunnable(carrier string) error {
	switch strings.ToLower(strings.TrimSpace(carrier)) {
	case l3.CarrierGRETAP:
		if err := gretapcore.Require(); err != nil {
			return err
		}
		return ensureRoutedKernelModules(context.Background(), l3.CarrierGRETAP)
	case l3.CarrierL2TPv3:
		if err := vortexl2.Require(); err != nil {
			return err
		}
		return ensureRoutedKernelModules(context.Background(), l3.CarrierL2TPv3)
	case l3.CarrierEasyTier:
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		return easytier.Ensure(ctx)
	}
	return nil
}
