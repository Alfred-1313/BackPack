package udppadder

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// The supplied executables dynamically link NFQUEUE. Installing the binaries
// alone can succeed while their first start exits with status 127.
func runtimeReady(ctx context.Context) bool {
	for _, tool := range []string{"nft", "ip", "timeout"} {
		if _, err := exec.LookPath(tool); err != nil {
			return false
		}
	}
	out, err := exec.CommandContext(ctx, "ldconfig", "-p").Output()
	return err == nil && strings.Contains(string(out), "libnetfilter_queue.so.1") && strings.Contains(string(out), "libnfnetlink.so.0")
}

func runtimePackages(manager string) []string {
	switch manager {
	case "apt-get":
		return []string{"install", "-y", "--no-install-recommends", "nftables", "iproute2", "coreutils", "libnetfilter-queue1", "libnfnetlink0"}
	case "dnf", "yum":
		return []string{"install", "-y", "nftables", "iproute", "coreutils", "libnetfilter_queue", "libnfnetlink"}
	}
	return nil
}

// EnsureRuntime matches install.sh's dependency setup for installs initiated
// through the core CLI or Connection Test instead of the shell installer.
func EnsureRuntime(ctx context.Context) error {
	if runtimeReady(ctx) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return errors.New("UDP Padder needs nftables, iproute2, coreutils, libnetfilter_queue and libnfnetlink; install them as root")
	}
	for _, manager := range []string{"apt-get", "dnf", "yum"} {
		if _, err := exec.LookPath(manager); err != nil {
			continue
		}
		cmd := exec.CommandContext(ctx, manager, runtimePackages(manager)...)
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_MODE=l")
		if out, err := cmd.CombinedOutput(); err != nil {
			if len(out) > 2000 {
				out = out[len(out)-2000:]
			}
			return fmt.Errorf("UDP Padder runtime dependencies: %w: %s", err, strings.TrimSpace(string(out)))
		}
		if runtimeReady(ctx) {
			return nil
		}
		return errors.New("UDP Padder runtime dependencies are still unavailable after installation")
	}
	return errors.New("UDP Padder needs nftables, iproute2, coreutils, libnetfilter_queue and libnfnetlink; no supported package manager found")
}
