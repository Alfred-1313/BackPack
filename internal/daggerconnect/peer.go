package daggerconnect

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
)

// IngressPorts follows the original installer's show_firewall_note and
// lane_tcp_port. Raw Quantum/Nova also receive traffic through a TCP lane;
// restricting only the configured base port would leave the old peer alive.
func IngressPorts(flavor string, port uint16) map[string][]uint16 {
	ports := map[string][]uint16{}
	lane := int(port) + 256
	if lane > 65535 {
		lane = int(port) - 257
	}
	switch flavor {
	case "quantum", "quantum-gaming", "nova":
		for i := 0; i < 256; i++ {
			p := uint16(int(port) + i)
			if p != 0 {
				ports["tcp"] = append(ports["tcp"], p)
			}
		}
		ports["tcp"] = append(ports["tcp"], uint16(lane))
	case "quantum+":
		knock := int(port) + 10000
		if knock > 65535 {
			knock = int(port) - 1000
		}
		ports["udp"] = []uint16{port, uint16(knock)}
		ports["tcp"] = []uint16{uint16(lane)}
	default:
		ports["tcp"] = []uint16{port}
	}
	return ports
}

func peerGuardTable(name string) string {
	sum := sha256.Sum256([]byte(name))
	return fmt.Sprintf("bp_dagger_%x", sum[:8])
}

func peerGuardRules(name string, c config.DaggerConfig, replace bool) (string, error) {
	peer, err := netip.ParseAddr(c.KharejIP)
	if err != nil || peer.Zone() != "" || !peer.IsGlobalUnicast() || c.Port == 0 {
		return "", fmt.Errorf("invalid DaggerConnect Kharej address or tunnel port")
	}
	peer = peer.Unmap()
	if (c.Flavor == "dc6") != peer.Is6() {
		return "", fmt.Errorf("DaggerConnect Kharej does not use this transport's IP family")
	}
	table := peerGuardTable(name)
	family := "ip"
	if peer.Is6() {
		family = "ip6"
	}
	var rules strings.Builder
	if replace {
		fmt.Fprintf(&rules, "delete table inet %s\n", table)
	}
	fmt.Fprintf(&rules, "add table inet %s\n", table)
	fmt.Fprintf(&rules, "add chain inet %s input { type filter hook prerouting priority -310; policy accept; }\n", table)
	// Accept only the authenticated Setup source on this tunnel's ingress.
	// An inet rule also rejects the other address family on the same port.
	ports := IngressPorts(c.Flavor, c.Port)
	for _, protocol := range []string{"tcp", "udp"} {
		var values []string
		for _, port := range ports[protocol] {
			values = append(values, strconv.Itoa(int(port)))
		}
		if len(values) == 0 {
			continue
		}
		selector := values[0]
		if len(values) > 1 {
			selector = "{ " + strings.Join(values, ", ") + " }"
		}
		fmt.Fprintf(&rules, "add rule inet %s input %s saddr %s %s dport %s accept\n", table, family, peer, protocol, selector)
		fmt.Fprintf(&rules, "add rule inet %s input %s dport %s drop\n", table, protocol, selector)
	}
	return rules.String(), nil
}

// restrictPeer revokes the old stream peer without changing the issued license.
// The core still authenticates the permitted peer with its original PSK.
func restrictPeer(parent context.Context, name string, c config.DaggerConfig) (func(), error) {
	if c.Role != "server" || c.Free || c.Flavor == "tun" || c.KharejIP == "" {
		return func() {}, nil
	}
	if err := app.EnsureNFT(parent); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	table := peerGuardTable(name)
	exists := exec.CommandContext(ctx, "nft", "list", "table", "inet", table).Run() == nil
	rules, err := peerGuardRules(name, c, exists)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(rules)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("could not restrict DaggerConnect to the new Kharej: %w: %.300s", err, out)
	}
	return func() { _ = CleanupPeerGuard(name) }, nil
}

// CleanupPeerGuard removes only this tunnel's guard after normal or forced stop.
func CleanupPeerGuard(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	table := peerGuardTable(name)
	if err := exec.CommandContext(ctx, "nft", "delete", "table", "inet", table).Run(); err != nil {
		out, listErr := exec.CommandContext(ctx, "nft", "list", "tables", "inet").Output()
		if listErr != nil || strings.Contains(string(out), "table inet "+table+"\n") {
			return fmt.Errorf("could not remove the DaggerConnect peer rule: %w", err)
		}
	}
	return nil
}
