package manage

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/waterwall"
)

func (n NewDirectTunnel) waterWallSpec(side directSide, existing string) (l3Spec, error) {
	if err := validateSetupFamily(n.SetupFamily, ipv4SetupFamily); err != nil {
		return l3Spec{}, err
	}
	if n.WaterWallProtocol == 0 {
		n.WaterWallProtocol = waterwall.SetupDefaultProtocol
	}
	if err := waterwall.Validate(n.WaterWallProtocol, n.WaterWallWorkers); err != nil {
		return l3Spec{}, err
	}
	if n.WaterWallPeerWorkers != nil {
		if err := waterwall.Validate(n.WaterWallProtocol, *n.WaterWallPeerWorkers); err != nil {
			return l3Spec{}, fmt.Errorf("peer settings: %w", err)
		}
	}
	if n.WaterWallPeerMTU != 0 && !waterWallMTUValid(n.WaterWallPeerMTU) {
		return l3Spec{}, fmt.Errorf("peer WaterWall MTU must be between 576 and 1500 bytes")
	}
	peer := net.ParseIP(strings.TrimSpace(n.PeerAddr)).To4()
	if peer == nil || !peer.IsGlobalUnicast() {
		return l3Spec{}, fmt.Errorf("enter a valid peer IPv4 address for WaterWall")
	}
	n.PeerAddr = peer.String()
	if err := n.normalizeWaterWallAddresses(); err != nil {
		return l3Spec{}, err
	}
	s, err := n.greSpecFor(side, l3.CarrierWaterWall, existing)
	if err != nil {
		return l3Spec{}, err
	}
	if n.AcceptUDP {
		return l3Spec{}, fmt.Errorf("this WaterWall configuration forwards TCP only")
	}
	if n.MTU == 0 {
		tuning := SetupTuning{Preset: orDefault(n.Preset, "turbo")}
		s.MTU, err = setupTuningValue(l3.CarrierWaterWall, tuning)
	} else if !waterWallMTUValid(n.MTU) {
		return l3Spec{}, fmt.Errorf("WaterWall MTU must be between 576 and 1500 bytes")
	}
	return s, err
}

func waterWallMTUValid(mtu int) bool {
	return mtu >= 576 && mtu <= waterwall.DefaultMTU
}

func (n *NewDirectTunnel) normalizeWaterWallAddresses() error {
	local, peer := strings.TrimSpace(n.LocalIP), strings.TrimSpace(n.PeerIP)
	if local == "" && peer == "" {
		return nil
	}
	if local == "" || peer == "" {
		return fmt.Errorf("enter both WaterWall tunnel addresses, or leave both blank for automatic allocation")
	}
	prefix, err := netip.ParsePrefix(local)
	if err != nil || !prefix.Addr().Is4() || !prefix.Addr().IsGlobalUnicast() {
		return fmt.Errorf("enter the local tunnel IPv4 address in CIDR form, such as 10.10.0.1/30")
	}
	peerAddr, err := netip.ParseAddr(peer)
	if strings.Contains(peer, "/") {
		var other netip.Prefix
		other, err = netip.ParsePrefix(peer)
		if err == nil && other.Bits() != prefix.Bits() {
			return fmt.Errorf("the two tunnel IPv4 prefixes must match")
		}
		peerAddr = other.Addr()
	}
	if err != nil || !peerAddr.Is4() || !peerAddr.IsGlobalUnicast() || !prefix.Contains(peerAddr) ||
		peerAddr == prefix.Addr() {
		return fmt.Errorf("enter two different WaterWall tunnel IPv4 addresses in the same subnet")
	}
	if prefix.Bits() < 31 {
		network := prefix.Masked().Addr().As4()
		broadcast := network
		for bit := prefix.Bits(); bit < 32; bit++ {
			broadcast[bit/8] |= 1 << (7 - bit%8)
		}
		base, last := netip.AddrFrom4(network), netip.AddrFrom4(broadcast)
		if prefix.Addr() == base || peerAddr == base || prefix.Addr() == last || peerAddr == last {
			return fmt.Errorf("enter usable WaterWall tunnel host addresses, excluding the network and broadcast addresses")
		}
	}
	n.LocalIP, n.PeerIP = prefix.String(), peerAddr.String()
	return nil
}

// A repeated Setup link describes the listener already occupying the subnet.
// Reuse it only if it represents the same peer, addresses and settings.
func applyWaterWallPeer(n NewDirectTunnel) (LinkApplied, error) {
	var out LinkApplied
	if err := os.MkdirAll(app.ConfigDir, 0755); err != nil {
		return out, err
	}
	lock, err := os.OpenFile(app.ConfigDir+"/.waterwall-peer.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return out, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return out, err
	}
	if existing := l3BlockOwner(n.LocalIP); existing != "" {
		cfg, err := LoadTunnelConfig(existing)
		if err != nil {
			return out, err
		}
		desired := n
		desired.Name = existing
		spec, err := desired.waterWallSpec(sideKharej, existing)
		if err != nil {
			return out, err
		}
		if sameWaterWallPeer(cfg.L3, spec) {
			unit := app.ServiceName(existing)
			if !IsActive(unit) {
				if err := StartService(unit); err != nil {
					return out, err
				}
			}
			return LinkApplied{Name: existing, Service: unit, Kind: "direct", Transport: l3.CarrierWaterWall,
				Active: IsActive(unit), Existing: true}, nil
		}
	}
	n.Name = freeName(n.Name)
	svc, active, err := CreateDirectTunnel(n)
	return LinkApplied{Name: n.Name, Service: svc, Kind: "direct", Transport: l3.CarrierWaterWall, Active: active}, err
}

func sameWaterWallPeer(have config.L3Config, want l3Spec) bool {
	if have.WaterWallProtocol == 0 {
		have.WaterWallProtocol = waterwall.DefaultProtocol
	}
	return have.Carrier == l3.CarrierWaterWall && have.Mode == "listen" &&
		sameGREEndpoint(have.Addr, want.Addr) && have.LocalIP == want.LocalIP &&
		hostOf(have.PeerIP) == hostOf(want.PeerIP) && have.MTU == want.MTU &&
		have.WaterWallProtocol == want.WaterWallProtocol && have.WaterWallWorkers == want.WaterWallWorkers
}

func ensureWaterWallTunnel(protocol int, iran bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
	defer cancel()
	return waterwall.Ensure(ctx, iran, protocol)
}
