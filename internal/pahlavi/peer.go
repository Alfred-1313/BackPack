package pahlavi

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

// RestrictPeer limits the native bridge and optional sync socket to the
// Kharej authenticated by Setup. Pahlavi has no transport-level credential.
func RestrictPeer(ctx context.Context, name string, c config.PahlaviConfig) (func(), error) {
	if c.Role != "server" || c.KharejHost == "" {
		return func() {}, nil
	}
	if err := app.EnsureNFT(ctx); err != nil {
		return nil, err
	}
	peer, err := netip.ParseAddr(c.KharejHost)
	if err != nil || !peer.Is4() || !peer.IsGlobalUnicast() || c.Port == 0 {
		return nil, fmt.Errorf("invalid Pahlavi Kharej IPv4 address or bridge port")
	}
	// nft commits the old-table removal and the new rule in one transaction.
	table := peerFirewallName(name)
	run, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var rules strings.Builder
	if exec.CommandContext(run, "nft", "list", "table", "ip", table).Run() == nil {
		fmt.Fprintf(&rules, "delete table ip %s\n", table)
	}
	fmt.Fprintf(&rules, "add table ip %s\nadd chain ip %s input { type filter hook input priority -10; policy accept; }\n", table, table)
	ports := strconv.Itoa(int(c.Port))
	if c.AutoSync && c.SyncPort != c.Port {
		ports += ", " + strconv.Itoa(int(c.SyncPort))
	}
	fmt.Fprintf(&rules, "add rule ip %s input tcp dport { %s } ip saddr != %s drop\n", table, ports, peer)
	cmd := exec.CommandContext(run, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(rules.String())
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("could not restrict Pahlavi bridge to the new Kharej: %w", err)
	}
	return func() { _ = CleanupPeerFirewall(name) }, nil
}

func peerFirewallName(name string) string {
	hash := sha256.Sum256([]byte(name))
	return fmt.Sprintf("bp_pahlavi_%x", hash[:8])
}

// CleanupPeerFirewall also runs when deleting a service that was killed.
func CleanupPeerFirewall(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	table := peerFirewallName(name)
	if err := exec.CommandContext(ctx, "nft", "delete", "table", "ip", table).Run(); err != nil {
		// The normal shutdown may have removed the table already. Listing
		// all tables also distinguishes absence from a broken nft command.
		out, listErr := exec.CommandContext(ctx, "nft", "list", "tables", "ip").Output()
		if listErr != nil || strings.Contains(string(out), "table ip "+table+"\n") {
			return fmt.Errorf("could not remove the Pahlavi peer rule: %w", err)
		}
	}
	return nil
}

func PeerConnected(parent context.Context, c config.PahlaviConfig) bool {
	ip, err := netip.ParseAddr(c.KharejHost)
	if err != nil || !ip.Is4() || c.Port == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 450*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ss", "-Htn", "state", "established",
		fmt.Sprintf("( sport = :%d and dst %s )", c.Port, ip)).Output()
	return err == nil && len(out) != 0
}
