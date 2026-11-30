package daggerconnect

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDaggerFirewallKeepsOtherTunnelsICMP(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "real-iptables")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(dir, "iptables")
	if err := os.WriteFile(wrapper, []byte(scopedFirewall), 0700); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"-A", "-I", "-C", "-D"} {
		for _, kind := range []string{"0", "echo-reply"} {
			cmd := exec.Command(wrapper, action, "OUTPUT", "-d", "192.0.2.2", "-p", "icmp", "--icmp-type", kind, "-j", "DROP")
			cmd.Env = append(os.Environ(), "BACKPACK_DAGGER_IPTABLES="+fake)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("firewall wrapper: %v %s", err, out)
			}
			if !strings.Contains(string(out), "owner\n!\n--uid-owner\n0-4294967294") {
				t.Fatalf("unscoped rule: %s", out)
			}
		}
	}
	cmd := exec.Command(wrapper, "-A", "OUTPUT", "-p", "tcp", "--tcp-flags", "RST", "RST", "-j", "DROP")
	cmd.Env = append(os.Environ(), "BACKPACK_DAGGER_IPTABLES="+fake)
	out, err := cmd.CombinedOutput()
	if err != nil || strings.Contains(string(out), "owner") {
		t.Fatalf("modified a different rule: %s %v", out, err)
	}
}
