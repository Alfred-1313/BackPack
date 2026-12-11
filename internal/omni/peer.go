package omni

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/backpack/backpack/internal/app"
)

func vxlanPeerTable(name string) string {
	sum := sha256.Sum256([]byte(name))
	return fmt.Sprintf("bp_omni_peer_%x", sum[:8])
}

func vxlanPeerRules(name, local, peer string, port uint16) (string, error) {
	l, le := netip.ParseAddr(local)
	p, pe := netip.ParseAddr(peer)
	if !namePattern.MatchString(name) || le != nil || pe != nil || !l.Is4() || !p.Is4() ||
		!l.IsGlobalUnicast() || !p.IsGlobalUnicast() || l == p || port == 0 {
		return "", errors.New("invalid OmniTunnel VXLAN peer or tunnel port")
	}
	table := vxlanPeerTable(name)
	return fmt.Sprintf("add table inet %s\nadd chain inet %s input { type filter hook prerouting priority -310; policy accept; }\nadd rule inet %s input ip daddr %s udp dport %d ip saddr != %s drop\n", table, table, table, l, port, p), nil
}

// VXLAN learns remote MAC addresses from incoming traffic. Changing only its
// default remote does not revoke the previous peer. The native service applies
// this per-instance filter before bringing up the link, including after boot.
func prepareVXLANPeer(ctx context.Context, name string) error {
	dir := filepath.Join(app.ConfigDir, "omnitunnel", "inst", name)
	if _, err := os.Stat(filepath.Join(dir, "kharej-setup")); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	body, err := os.ReadFile(filepath.Join(dir, "instance.conf"))
	if err != nil {
		return err
	}
	fields := map[string]string{}
	for line := range strings.SplitSeq(string(body), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			fields[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), "\"'")
		}
	}
	if fields["TYPE"] != "vxlan" || fields["ROLE"] != "client" {
		return nil
	}
	port, err := strconv.ParseUint(fields["PORT"], 10, 16)
	if err != nil {
		return errors.New("invalid VXLAN tunnel port")
	}
	rules, err := vxlanPeerRules(name, fields["LOCAL_IP"], fields["PEER_IP"], uint16(port))
	if err != nil {
		return err
	}
	if err := app.EnsureNFT(ctx); err != nil {
		return err
	}
	nft, err := exec.LookPath("nft")
	if err != nil {
		return err
	}
	script := filepath.Join(dir, "peer-guard.nft")
	if err := app.WriteFileAtomic(script, []byte(rules), 0600); err != nil {
		return err
	}
	dropin := filepath.Join(app.ServiceDir, ServiceName(name)+".d", "backpack-peer.conf")
	if err := os.MkdirAll(filepath.Dir(dropin), 0755); err != nil {
		return err
	}
	pre := fmt.Sprintf("%s delete table inet %s >/dev/null 2>&1 || true; exec %s -f %s", nft, vxlanPeerTable(name), nft, script)
	unit := fmt.Sprintf("[Service]\nExecStartPre=/bin/sh -c '%s'\nExecStopPost=-%s delete table inet %s\n", pre, nft, vxlanPeerTable(name))
	if err := app.WriteFileAtomic(dropin, []byte(unit), 0644); err != nil {
		return err
	}
	return exec.CommandContext(ctx, "systemctl", "daemon-reload").Run()
}

func removePeerGuard(ctx context.Context, name string) error {
	path := filepath.Join(app.ServiceDir, ServiceName(name)+".d", "backpack-peer.conf")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "nft", "delete", "table", "inet", vxlanPeerTable(name))
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if out, err := cmd.CombinedOutput(); err != nil && !strings.Contains(string(out), "No such file or directory") {
		return fmt.Errorf("remove OmniTunnel peer filter: %w: %.300s", err, out)
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	_ = os.Remove(filepath.Dir(path))
	return exec.CommandContext(ctx, "systemctl", "daemon-reload").Run()
}
