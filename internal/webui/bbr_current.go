package webui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const prepareBBR = "prepare-bbr"

var bbrOrder = []string{"4", "bbr2-native", "bbr3-native", "7", "5", "6"}
var netSpeedAlgorithms = map[string]string{
	"4": "bbr", "bbr2-native": "bbr2", "bbr3-native": "bbr3",
	"5": "tsunami", "6": "nanqinlang", "7": "bbrplus",
}

func registeredTCP() []string {
	data, _ := os.ReadFile("/proc/sys/net/ipv4/tcp_available_congestion_control")
	return strings.Fields(string(data))
}

// Verify the kernel accepts the algorithm without changing the server default
// or opening any connection. A module file on disk alone isn't proof.
func probeTCP(name string) bool {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, unix.IPPROTO_TCP)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	if unix.SetsockoptString(fd, unix.IPPROTO_TCP, unix.TCP_CONGESTION, name) != nil {
		return false
	}
	selected, err := unix.GetsockoptString(fd, unix.IPPROTO_TCP, unix.TCP_CONGESTION)
	return err == nil && selected == name
}

func currentBBRChoices(available []string, probe func(string) bool) []string {
	choices := make([]string, 0, len(bbrOrder))
	for _, id := range bbrOrder {
		name := netSpeedAlgorithms[id]
		if slices.Contains(available, name) && probe(name) {
			choices = append(choices, id)
		}
	}
	return choices
}

func loadTCPModule(ctx context.Context, name string) {
	load, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = exec.CommandContext(load, "modprobe", "tcp_"+name).Run()
}

func prepareCurrentBBR(ctx context.Context) error {
	available := registeredTCP()
	for _, id := range bbrOrder {
		name := netSpeedAlgorithms[id]
		if slices.Contains(available, name) {
			continue
		}
		if id != "4" && !netSpeedModuleAvailable("tcp_"+name) {
			continue
		}
		loadTCPModule(ctx, name)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if len(currentBBRChoices(registeredTCP(), probeTCP)) > 0 {
		return nil
	}
	if !ubuntuGeneric(netSpeedKernel()) {
		return errors.New("No usable BBR module in the running kernel. Check the kernel modules or choose XanMod.")
	}
	if slices.Contains(registeredTCP(), "bbr") {
		return errors.New("The host refused BBR on a TCP socket. Check host permissions.")
	}
	if err := installUbuntuModules(ctx, netSpeedKernel()); err != nil {
		return err
	}
	if err := ensureBBR(ctx); err != nil {
		return err
	}
	if !probeTCP("bbr") {
		return errors.New("The installed BBR module failed its TCP socket check.")
	}
	return nil
}

var genericKernel = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+-[0-9]+-generic$`)

func ubuntuGeneric(kernel string) bool {
	data, _ := os.ReadFile("/etc/os-release")
	return runtime.GOARCH == "amd64" && netSpeedConfigValue(string(data), "ID") == "ubuntu" && genericKernel.MatchString(kernel)
}

func installUbuntuModules(ctx context.Context, kernel string) error {
	if !ubuntuGeneric(kernel) {
		return errors.New("Automatic module installation needs an Ubuntu generic kernel.")
	}
	if err := hostKernelAccess(); err != nil {
		return err
	}
	for _, prefix := range []string{"linux-modules-", "linux-modules-extra-"} {
		name := prefix + kernel
		if _, err := aptCommand(ctx, "/", "apt-cache", "show", name); err != nil {
			continue
		}
		if err := installCheckedPackages(ctx, []string{name}); err != nil {
			return err
		}
		if ensureBBR(ctx) == nil {
			return nil
		}
	}
	return fmt.Errorf("No matching tcp_bbr module for Linux %s. Refresh Ubuntu's package lists or select XanMod.", kernel)
}

func installCheckedPackages(ctx context.Context, packages []string) error {
	args := append([]string{"--no-remove", "--no-install-recommends", "-o", "APT::Get::AllowUnauthenticated=false", "-o", "Dpkg::Options::=--force-confold", "install"}, packages...)
	if _, err := aptCommand(ctx, "/", "apt-get", append([]string{"-s"}, args...)...); err != nil {
		return fmt.Errorf("package check failed: %w", err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	_, err := aptCommand(context.WithoutCancel(ctx), "/", "apt-get", append([]string{"-y"}, args...)...)
	return err
}
