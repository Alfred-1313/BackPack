package omni

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVXLANPeerGuardSurvivesServiceRestartAndCleansUp(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires disposable root filesystem")
	}
	const name = "qa-vx-service"
	dir := "/etc/backpack/omnitunnel/inst/" + name
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.WriteFile(filepath.Join(dir, "instance.conf"), []byte("TYPE=vxlan\nROLE=client\nLOCAL_IP=192.0.2.1\nPEER_IP=192.0.2.3\nPORT=4789\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kharej-setup"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\n[ \"$1\" = daemon-reload ]\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	if err := prepareVXLANPeer(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	dropin := "/etc/systemd/system/" + ServiceName(name) + ".d/backpack-peer.conf"
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(dropin)) })
	body, err := os.ReadFile(dropin)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		for line := range strings.SplitSeq(string(body), "\n") {
			if value, ok := strings.CutPrefix(line, "ExecStartPre=/bin/sh -c '"); ok {
				cmd := exec.Command("/bin/sh", "-c", strings.TrimSuffix(value, "'"))
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("service start/restart guard: %s: %v", out, err)
				}
			}
		}
	}
	if err := removePeerGuard(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dropin); !os.IsNotExist(err) {
		t.Fatal("service peer drop-in remains", err)
	}
	if exec.Command("nft", "list", "table", "inet", vxlanPeerTable(name)).Run() == nil {
		t.Fatal("peer filter remains after removal")
	}
}

func TestVXLANPeerRulesAreScoped(t *testing.T) {
	rules, err := vxlanPeerRules("sample", "192.0.2.1", "192.0.2.3", 4789)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rules, "ip daddr 192.0.2.1 udp dport 4789 ip saddr != 192.0.2.3 drop") || strings.Contains(rules, "flush") {
		t.Fatal("the filter must revoke only this VXLAN endpoint")
	}
	for _, fields := range [][3]string{{"../other", "192.0.2.1", "192.0.2.3"}, {"sample", "0.0.0.0", "192.0.2.3"}, {"sample", "192.0.2.1", "192.0.2.1"}, {"sample", "192.0.2.1", "2001:db8::1"}} {
		if _, err := vxlanPeerRules(fields[0], fields[1], fields[2], 4789); err == nil {
			t.Fatal("invalid filter accepted", fields)
		}
	}
}

// Reproduce native VXLAN MAC learning: the former peer can send an ARP and
// regain a return path even after the default remote changes. The per-instance
// ingress guard must prevent that, while leaving the new peer usable.
func TestVXLANPeerRevocationWithRealPackets(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires disposable root network VM")
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s: %v", args, out, err)
		}
		return string(out)
	}
	run("modprobe", "vxlan")
	bridge := "qa-vx-br"
	run("ip", "link", "add", bridge, "type", "bridge")
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", bridge).Run() })
	run("ip", "link", "set", bridge, "up")
	for i := 1; i <= 3; i++ {
		ns := fmt.Sprintf("qavx%d", i)
		run("ip", "netns", "add", ns)
		t.Cleanup(func() { _ = exec.Command("ip", "netns", "del", ns).Run() })
		run("ip", "link", "add", ns, "type", "veth", "peer", "name", "inside")
		run("ip", "link", "set", "inside", "netns", ns)
		run("ip", "link", "set", ns, "master", bridge)
		run("ip", "link", "set", ns, "up")
		run("ip", "netns", "exec", ns, "ip", "link", "set", "lo", "up")
		run("ip", "netns", "exec", ns, "ip", "addr", "add", fmt.Sprintf("198.18.41.%d/24", i), "dev", "inside")
		run("ip", "netns", "exec", ns, "ip", "link", "set", "inside", "up")
	}
	addVX := func(i, remote int) {
		ns := fmt.Sprintf("qavx%d", i)
		run("ip", "netns", "exec", ns, "ip", "link", "add", "vx", "type", "vxlan", "id", "4789", "local", fmt.Sprintf("198.18.41.%d", i), "remote", fmt.Sprintf("198.18.41.%d", remote), "dstport", "4789", "ttl", "255")
		inner := "10.231.41.2/30"
		if i == 1 {
			inner = "10.231.41.1/30"
		}
		run("ip", "netns", "exec", ns, "ip", "addr", "add", inner, "dev", "vx")
		run("ip", "netns", "exec", ns, "ip", "link", "set", "vx", "up")
	}
	ping := func(i int) error {
		ns := fmt.Sprintf("qavx%d", i)
		run("ip", "netns", "exec", ns, "ip", "neigh", "flush", "dev", "vx")
		return exec.Command("ip", "netns", "exec", ns, "ping", "-c", "1", "-W", "2", "10.231.41.1").Run()
	}
	addVX(1, 2)
	addVX(2, 1)
	addVX(3, 1)
	if err := ping(2); err != nil {
		t.Fatal("original VXLAN did not connect", err)
	}
	run("ip", "netns", "exec", "qavx1", "ip", "link", "del", "vx")
	addVX(1, 3)
	if err := ping(3); err != nil {
		t.Fatal("new VXLAN did not connect", err)
	}
	if err := ping(2); err != nil {
		t.Fatal("fixture did not reproduce MAC-learning takeover", err)
	}
	rules, err := vxlanPeerRules("sample", "198.18.41.1", "198.18.41.3", 4789)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("ip", "netns", "exec", "qavx1", "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(rules)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("install peer guard: %s: %v", out, err)
	}
	if err := ping(2); err == nil {
		t.Fatal("old peer regained the VXLAN path")
	}
	if err := ping(3); err != nil {
		t.Fatal("new peer was blocked", err)
	}
}
