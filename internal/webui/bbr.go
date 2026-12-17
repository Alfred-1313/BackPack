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

// All virtual CPUs must meet x86-64-v2 for the MAIN build.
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

const (
	xanMain = "linux-xanmod-x64v2"
	xanLTS  = "linux-xanmod-lts-x64v1"
)

func xanPackage() string {
	cpu, _ := os.ReadFile("/proc/cpuinfo")
	if supportsBBRKernel(string(cpu)) {
		return xanMain
	}
	return xanLTS
}

const bbr3Action = "bbr3"

func xanSuite(release string) (string, error) {
	id := netSpeedConfigValue(release, "ID")
	suite := netSpeedConfigValue(release, "VERSION_CODENAME")
	if id == "ubuntu" && slices.Contains([]string{"noble", "plucky", "questing", "resolute", "stonking", "tenacious"}, suite) ||
		id == "debian" && slices.Contains([]string{"bookworm", "trixie", "forky", "sid"}, suite) {
		return suite, nil
	}
	return "", errors.New("XanMod needs a supported Debian or Ubuntu release, such as Ubuntu 24.04. You can still use the BBR in your current kernel.")
}

// Keep the same preflight on the panel and in SSH. Recheck at execution time.
func bbr3Preflight() (string, error) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || os.Geteuid() != 0 {
		return "", errors.New("BBRv3 kernel setup requires root on Linux amd64.")
	}
	release, _ := os.ReadFile("/etc/os-release")
	suite, err := xanSuite(string(release))
	if err != nil {
		return "", err
	}
	if err := bootPreflight(); err != nil {
		return "", err
	}
	return suite, nil
}
func hostKernelAccess() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "systemd-detect-virt", "--container", "--quiet").Run(); err == nil {
		return errors.New("Containers use the host kernel. Install BBRv3 on the host.")
	} else if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 1 {
		return errors.New("Could not verify virtualization. Check systemd-detect-virt.")
	}
	return nil
}
func bootPreflight() error {
	if err := hostKernelAccess(); err != nil {
		return err
	}
	for _, bin := range []string{"apt-get", "apt-cache", "dpkg-query", "update-grub", "update-initramfs"} {
		if _, err := exec.LookPath(bin); err != nil {
			return fmt.Errorf("Missing %s. Verify the package manager and boot tools first.", bin)
		}
	}
	if _, err := os.Stat("/boot/grub/grub.cfg"); err != nil {
		return errors.New("This installer needs GRUB. Check the provider's boot settings.")
	}
	if _, err := os.Stat("/sys/firmware/efi"); !os.IsNotExist(err) {
		b, err := os.ReadFile("/sys/firmware/efi/efivars/SecureBoot-8be4df61-93ca-11d2-aa0d-00e098032b8c")
		if err != nil || len(b) != 5 || b[4] != 0 {
			return errors.New("Secure Boot is enabled or unknown. Verify kernel signing before switching.")
		}
	}
	if err := verifyBootFiles("/boot", netSpeedKernel()); err != nil {
		return fmt.Errorf("Check the recovery kernel first. %w", err)
	}
	return nil
}

func installBBR3(ctx context.Context, in io.Reader, out io.Writer) error {
	if runningBBRVersion() == "3" {
		if netSpeedCongestion() == "bbr" {
			fmt.Fprintln(out, "BBRv3 is active.")
			return nil
		}
		return NetSpeedCommand(ctx, []string{"apply", netSpeedTokenPrefix + "AQQ"}, in, out)
	}
	suite, err := bbr3Preflight()
	if err != nil {
		return err
	}
	lock, err := lockNetSpeedCLI()
	if err != nil {
		return err
	}
	defer lock.Close()
	input := bufio.NewScanner(in)
	fmt.Fprintln(out, "XanMod · BBRv3. Keep your current kernel and provider console available for recovery.")
	if !netSpeedTerminalYes(ctx, input, out, "Download and check the signed kernel packages?") {
		return ctx.Err()
	}
	return runXanMod(ctx, suite, xanMirrors, "", func(stage, message string) { fmt.Fprintln(out, message) }, func() bool {
		return netSpeedTerminalYes(ctx, input, out, "Install alongside the current kernel and update GRUB?")
	}, nil)
}

func bbrBootResult(kernel, version, congestion string) (string, string) {
	if version != "3" {
		return "failed", "Linux " + kernel + " did not report BBRv3. Check the selected GRUB entry."
	}
	if congestion != "bbr" {
		return "finished", "Linux " + kernel + " provides BBRv3. Select Enable BBRv3 to activate it."
	}
	return "finished", "BBRv3 is active on Linux " + kernel + "."
}

func (j *netSpeedRunner) installXanMod(ctx context.Context) error {
	suite, err := bbr3Preflight()
	if err != nil {
		return err
	}
	return runXanMod(ctx, suite, xanMirrors, "", func(stage, message string) {
		j.mu.Lock()
		defer j.mu.Unlock()
		j.state.Stage, j.state.Message = stage, message
		j.noteLocked(message)
	}, func() bool {
		j.mu.Lock()
		defer j.mu.Unlock()
		if ctx.Err() != nil || j.state.Phase == "stopping" {
			return false
		}
		j.state.Phase, j.state.Stage = "running", "run"
		j.saveLocked()
		return true
	}, func(release string) {
		j.mu.Lock()
		defer j.mu.Unlock()
		j.state.TargetKernel = release
	})
}
