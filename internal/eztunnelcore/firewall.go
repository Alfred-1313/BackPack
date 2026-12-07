package eztunnelcore

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/config"
)

// Native raw sockets bypass the kernel's TCP listener. Suppress only resets
// for this peer/flow; never flush a host chain or affect another tunnel.
func rawFirewallRules(name string, c config.EZTunnelConfig) [][]string {
	if !Transport(c.Method).Raw || c.Settings.RawProfile != "" && c.Settings.RawProfile != "tcp" {
		return nil
	}
	peer, localPort := c.KharejHost, int(c.Port)
	if c.Side == "kharej" {
		peer, localPort = c.IranHost, localPort+1
		if c.Port == 65535 {
			localPort = 65534
		}
	}
	comment := "backpack-eztunnel-" + strings.TrimSuffix(filepath.Base(controlPath(name)), ".sock")
	port := strconv.Itoa(localPort)
	return [][]string{
		{"raw", "PREROUTING", "-s", peer, "--dport", port, "-j", "NOTRACK"},
		{"raw", "OUTPUT", "-d", peer, "--sport", port, "-j", "NOTRACK"},
		{"mangle", "OUTPUT", "-d", peer, "--sport", port, "--tcp-flags", "RST", "RST", "-j", "DROP", "-m", "comment", "--comment", comment},
	}
}

func rawFirewall(ctx context.Context, name string, c config.EZTunnelConfig) (func(), error) {
	var applied [][]string
	run := func(ctx context.Context, op string, rule []string) error {
		args := []string{"-w", "3", "-t", rule[0], op, rule[1], "-p", "tcp"}
		args = append(args, rule[2:]...)
		out, err := exec.CommandContext(ctx, "iptables", args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("EZTunnel raw firewall: %w (%.300s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	clean := func() {
		for i := len(applied) - 1; i >= 0; i-- {
			cleanup, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			for attempt := 0; attempt < 16 && run(cleanup, "-C", applied[i]) == nil; attempt++ {
				_ = run(cleanup, "-D", applied[i])
			}
			cancel()
		}
	}
	for _, rule := range rawFirewallRules(name, c) {
		// Add a tunnel-specific owner to every rule, including no-track rules.
		if rule[0] == "raw" {
			rule = append(rule, "-m", "comment", "--comment", "backpack-eztunnel-"+strings.TrimSuffix(filepath.Base(controlPath(name)), ".sock"))
		}
		if run(ctx, "-C", rule) != nil {
			if err := run(ctx, "-A", rule); err != nil {
				clean()
				return nil, err
			}
		}
		applied = append(applied, rule)
	}
	return clean, nil
}
