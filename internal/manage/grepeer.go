package manage

import (
	"context"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/enginectl"
	"github.com/backpack/backpack/internal/manage/tunnelspec"
	"github.com/backpack/backpack/internal/tunnel/l3"
)

func (n NewDirectTunnel) isGREPeer() bool {
	return strings.EqualFold(strings.TrimSpace(n.Side), "kharej") && l3.KernelCarrier(n.Carrier)
}

func sameGREEndpoint(a, b string) bool {
	a, b = strings.Trim(strings.TrimSpace(a), "[]"), strings.Trim(strings.TrimSpace(b), "[]")
	if ip := net.ParseIP(a); ip != nil {
		return ip.Equal(net.ParseIP(b))
	}
	return a != "" && strings.EqualFold(a, b)
}

// A named listener can follow a restored Iran server when the link still
// describes the same keyed tunnel and both private addresses match.
func matchesGREMove(old config.L3Config, n NewDirectTunnel) bool {
	if old.Mode != "listen" || old.Carrier != n.Carrier {
		return false
	}
	local, peer := net.ParseIP(hostOnly(n.LocalIP)), net.ParseIP(hostOnly(n.PeerIP))
	if local == nil || peer == nil || !local.Equal(net.ParseIP(hostOnly(old.LocalIP))) ||
		!peer.Equal(net.ParseIP(hostOnly(old.PeerIP))) {
		return false
	}
	if n.Carrier == l3.CarrierL2TPv3 {
		return n.L2TPTunnelID != 0 && old.L2TPTunnelID == n.L2TPTunnelID &&
			n.L2TPPeerTunnelID != 0 && old.L2TPPeerTunnelID == n.L2TPPeerTunnelID &&
			n.L2TPSessionID != 0 && old.L2TPSessionID == n.L2TPSessionID &&
			n.L2TPPeerSessionID != 0 && old.L2TPPeerSessionID == n.L2TPPeerSessionID
	}
	return n.GREKey != 0 && old.GREKey == n.GREKey
}

// applyGREPeer reuses a listener for its current endpoint or migrates the named
// listener identified by the link. A key and endpoint can also match an alias.
func applyGREPeer(n NewDirectTunnel, allowFreeName, movePeer, prepareKharejMove bool) (LinkApplied, error) {
	var out LinkApplied
	n.Name = strings.TrimSpace(n.Name)
	if n.Name != "" && !validName(n.Name) {
		return out, fmt.Errorf("invalid GRE tunnel name %q", n.Name)
	}
	if err := os.MkdirAll(app.ConfigDir, 0755); err != nil {
		return out, err
	}
	lock, err := os.OpenFile(app.ConfigDir+"/.gre-peer.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return out, err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return out, err
	}

	carrier, err := greFormCarrier(n.PeerAddr, strings.ToLower(strings.TrimSpace(n.Carrier)))
	if err != nil {
		return out, err
	}
	n.Carrier = carrier
	if carrier == l3.CarrierL2TPv3 {
		if err := routedLinkRunnable(carrier); err != nil {
			return out, err
		}
	}
	var existing string
	if l3.KernelCarrier(carrier) {
		existing = greTunnelJoining(carrier, n.PeerAddr, n.GREKey)
	}
	if movePeer && (n.Name == "" || !fileExists(app.ConfigPath(n.Name))) {
		return out, fmt.Errorf("no existing routed tunnel named %q to move; use --name to select the Kharej tunnel", n.Name)
	}
	if n.Name != "" && fileExists(app.ConfigPath(n.Name)) {
		cfg, err := LoadTunnelConfig(n.Name)
		if err != nil {
			return out, err
		}
		sameEndpoint := cfg.L3.Mode == "listen" && cfg.L3.Carrier == carrier && sameGREEndpoint(cfg.L3.Addr, n.PeerAddr)
		if carrier == l3.CarrierL2TPv3 {
			sameEndpoint = sameEndpoint && matchesGREMove(cfg.L3, n)
		}
		if prepareKharejMove && (!sameEndpoint || !matchesGREMove(cfg.L3, n)) {
			return out, fmt.Errorf("cannot prepare %q: it belongs to a different tunnel", n.Name)
		}
		if movePeer && !matchesGREMove(cfg.L3, n) {
			return out, fmt.Errorf("cannot move %q: the carrier, paired key or session IDs, and private tunnel addresses must match", n.Name)
		}
		if movePeer || sameEndpoint {
			if existing != "" && existing != n.Name {
				return out, fmt.Errorf("GRE key already belongs to %q", existing)
			}
			existing = n.Name
		} else if allowFreeName && matchesGREMove(cfg.L3, n) {
			return out, fmt.Errorf("tunnel %q is configured for another Iran address; rerun link apply with --move-peer to transfer it", n.Name)
		} else if allowFreeName {
			n.Name = freeName(n.Name)
		} else {
			return out, fmt.Errorf("name %q belongs to a different tunnel", n.Name)
		}
	}
	if existing == "" {
		if n.Name == "" {
			prefix := "gre"
			if carrier == l3.CarrierGRETAP {
				prefix = carrier
			}
			n.Name = freeName(prefix + "-kharej")
		}
		svc, active, err := createDirectTunnel(n)
		return LinkApplied{Name: n.Name, Service: svc, Kind: "direct", Transport: n.Carrier, Active: active}, err
	}
	path := app.ConfigPath(existing)
	raw, err := os.ReadFile(path)
	if err != nil {
		return out, err
	}
	var cfg config.Config
	md, err := toml.Decode(string(raw), &cfg)
	if err != nil {
		return out, err
	}
	old := cfg.L3
	moving := !sameGREEndpoint(old.Addr, n.PeerAddr)
	if old.Mode != "listen" || old.Carrier != carrier ||
		(movePeer || prepareKharejMove) && !matchesGREMove(old, n) || moving && !movePeer {
		return out, fmt.Errorf("existing tunnel %q is not the matching routed listener", existing)
	}
	if n.Name != "" && n.Name != existing && (n.LocalIP != "" && hostOf(n.LocalIP) != hostOf(old.LocalIP) || n.PeerIP != "" && hostOf(n.PeerIP) != hostOf(old.PeerIP)) {
		return out, fmt.Errorf("GRE key belongs to %q with different tunnel addresses", existing)
	}
	n.Name = existing
	if n.LocalIP == "" {
		n.LocalIP = old.LocalIP
	}
	if n.PeerIP == "" {
		n.PeerIP = old.PeerIP
	}
	// Keep local interface selection, binding, and administrative settings.
	local := directSpecFrom(existing, old)
	before := local.Render()
	if carrier == l3.CarrierL2TPv3 {
		local.L2TPVortex = true
	}
	if carrier == l3.CarrierGRETAP {
		local.GRETAPCore = true
	}
	if movePeer {
		local.Addr = n.PeerAddr
	} else {
		desired, err := n.greSpecFor(sideKharej, carrier, existing)
		if err != nil {
			return out, err
		}
		local.LocalIP, local.PeerIP = desired.LocalIP, desired.PeerIP
		local.Carrier, local.GREKey = desired.Carrier, desired.GREKey
		local.MTU, local.MSSClamp = desired.MTU, desired.MSSClamp
		if n.AutoMTU != nil {
			local.AutoMTU = n.AutoMTU
		}
		if n.Preset != "" {
			findL3Preset(desired.Preset).apply(&local)
		}
	}
	body := local.Render()
	service := app.ServiceName(existing)
	if body != before {
		body, err = carryOver(body, string(raw), md)
		if err != nil {
			return out, err
		}
		if err = validateRendered(body); err != nil {
			return out, err
		}
		var check func() error
		if moving {
			check = func() error { return verifyMovedGREPeer(existing, carrier, local.Addr) }
		}
		if err = tunnelspec.ApplyBodyChecked(existing, body, "GRE peer setup", check); err != nil {
			return out, err
		}
	} else if !IsActive(service) {
		if err = StartService(service); err != nil {
			return out, err
		}
	}
	return LinkApplied{Name: existing, Service: service, Kind: "direct", Transport: local.Carrier, Active: IsActive(service), Updated: true, Moved: moving}, nil
}

// Use a live status from the new engine. Metrics on disk can still show the
// old Iran peer as connected just after the listener is restarted.
func verifyMovedGREPeer(name, carrier, endpoint string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, endpoint)
	if err != nil {
		return fmt.Errorf("resolve the new peer %s: %w", endpoint, err)
	}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for ctx.Err() == nil {
		var status enginectl.Status
		probe, stop := context.WithTimeout(ctx, 500*time.Millisecond)
		err := enginectl.AskContext(probe, name, enginectl.OpStatus, &status)
		stop()
		if err == nil && status.Name == name && status.Transport == "l3-"+carrier && status.Connected && slices.ContainsFunc(addresses, func(a net.IPAddr) bool {
			return sameGREEndpoint(a.IP.String(), status.Peer)
		}) {
			return nil
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
	return fmt.Errorf("new peer %s did not answer across the routed tunnel", endpoint)
}
