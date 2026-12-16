package webui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Google's v3 still registers as "bbr". Never infer a version from uname,
// a package on disk or the congestion-control algorithm's name.
func runningBBRVersion() string {
	raw, _ := os.ReadFile("/sys/module/tcp_bbr/version")
	return bbrModuleVersion(string(raw))
}

func bbrModuleVersion(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "1" || v == "2" || v == "3" {
		return v
	}
	return ""
}

func ensureBBR(ctx context.Context) error {
	available := func() bool {
		b, _ := os.ReadFile("/proc/sys/net/ipv4/tcp_available_congestion_control")
		return slices.Contains(strings.Fields(string(b)), "bbr")
	}
	if available() {
		return nil
	}
	load, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := exec.CommandContext(load, "modprobe", "tcp_bbr").Run()
	if available() {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot load tcp_bbr on Linux %s: %w", netSpeedKernel(), err)
	}
	return errors.New("this kernel did not register BBR after loading tcp_bbr")
}

// Use the lowest supported MAIN build. All virtual CPUs must meet x86-64-v2.
func supportsBBRKernel(cpu string) bool {
	seen := false
	for _, line := range strings.Split(cpu, "\n") {
		name, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) != "flags" {
			continue
		}
		flags := strings.Fields(value)
		for _, f := range []string{"cx16", "lahf_lm", "popcnt", "pni", "ssse3", "sse4_1", "sse4_2"} {
			if !slices.Contains(flags, f) {
				return false
			}
		}
		seen = true
	}
	return seen
}

const xanPackage = "linux-xanmod-x64v2"

func installBBR3(ctx context.Context, in io.Reader, out io.Writer) error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || os.Geteuid() != 0 {
		return errors.New("BBRv3 kernel setup requires root on Linux amd64")
	}
	if runningBBRVersion() == "3" {
		fmt.Fprintln(out, "BBRv3 is already loaded. Enable BBR under TCP acceleration if needed.")
		return nil
	}
	release, _ := os.ReadFile("/etc/os-release")
	if id := netSpeedConfigValue(string(release), "ID"); id != "debian" && id != "ubuntu" {
		return errors.New("XanMod setup requires Debian or Ubuntu")
	}
	cpu, _ := os.ReadFile("/proc/cpuinfo")
	if !supportsBBRKernel(string(cpu)) {
		return errors.New("XanMod MAIN requires an x86-64-v2 CPU")
	}
	if err := exec.CommandContext(ctx, "systemd-detect-virt", "--container", "--quiet").Run(); err == nil {
		return errors.New("containers use the host kernel")
	} else if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 1 {
		return errors.New("could not verify host virtualization")
	}
	if _, err := os.Stat("/boot/grub/grub.cfg"); err != nil {
		return errors.New("verify the bootloader manually before changing kernels")
	}
	if _, err := os.Stat("/sys/firmware/efi"); err == nil {
		b, err := os.ReadFile("/sys/firmware/efi/efivars/SecureBoot-8be4df61-93ca-11d2-aa0d-00e098032b8c")
		if err != nil || len(b) != 5 || b[4] != 0 {
			return errors.New("Secure Boot is enabled or unknown. Check kernel signing before installation")
		}
	}
	lock, err := lockNetSpeed()
	if err != nil {
		return err
	}
	defer lock.Close()
	run := func(args ...string) error {
		c := exec.CommandContext(ctx, "apt-get", args...)
		c.Stdin, c.Stdout, c.Stderr = in, out, out
		return c.Run()
	}
	return reviewBBRKernel(ctx, in, out, run)
}

func reviewBBRKernel(ctx context.Context, in io.Reader, out io.Writer, run func(...string) error) error {
	fmt.Fprintln(out, "Install the latest XanMod MAIN kernel from your configured APT repositories. This changes boot settings. Confirm console access and keep your previous kernel.")
	input := bufio.NewScanner(in)
	if !netSpeedTerminalYes(ctx, input, out, "Refresh APT and review installation?") {
		return ctx.Err()
	}
	if err := run("-o", "APT::Update::Error-Mode=any", "update"); err != nil {
		return fmt.Errorf("refresh signed repositories: %w", err)
	}
	if err := run("-s", "--no-remove", "install", xanPackage); err != nil {
		return errors.New("cannot install XanMod MAIN. Check the signed repository at https://xanmod.org/ and APT errors above")
	}
	if !netSpeedTerminalYes(ctx, input, out, "Install this kernel alongside the existing kernel?") {
		return ctx.Err()
	}
	if err := run("--no-remove", "-o", "APT::Get::AllowUnauthenticated=false", "install", xanPackage); err != nil {
		return fmt.Errorf("kernel installation did not complete: %w", err)
	}
	fmt.Fprintln(out, "Check the GRUB entry, reboot manually into XanMod and verify BBRv3 under Overview → TCP acceleration.")
	return nil
}
