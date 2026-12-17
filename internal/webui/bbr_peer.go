package webui

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

const bbrPeerPrefix = "bp-netspeed://3."

var xanKernel = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+-x64v[12]-xanmod[0-9]+$`)
var releaseName = regexp.MustCompile(`^[0-9][a-zA-Z0-9._+-]{1,93}$`)
var debKernel = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9]+|\+deb[0-9]+)-amd64$`)

// A setup token is a portable selection, not an authorization credential.
// Only whitelisted algorithms and exact package names can reach the installer.
type bbrSelection struct{ arch, kernel, choice, version string }

func (p bbrSelection) valid() bool {
	return releaseName.MatchString(p.kernel) && netSpeedAlgorithms[p.choice] != "" &&
		(p.arch == "amd64" || p.arch == "arm64") &&
		(p.version == "" || p.choice == "4" && bbrModuleVersion(p.version) == p.version)
}

func (p bbrSelection) token() string {
	if !p.valid() {
		return ""
	}
	return bbrPeerPrefix + base64.RawURLEncoding.EncodeToString([]byte(strings.Join([]string{p.arch, p.kernel, p.choice, p.version}, ":")))
}

func parseBBRSelection(token string) (bbrSelection, error) {
	if body, ok := strings.CutPrefix(token, bbrPeerPrefix); ok && len(body) <= 160 {
		if raw, err := base64.RawURLEncoding.Strict().DecodeString(body); err == nil {
			if parts := strings.Split(string(raw), ":"); len(parts) == 4 {
				p := bbrSelection{parts[0], parts[1], parts[2], parts[3]}
				if p.token() == token {
					return p, nil
				}
			}
		}
	}
	return bbrSelection{}, errors.New("invalid BBR selection. Copy Install on Kharej again")
}

func verifiedPeerCommands(s netSpeedState) map[string]string {
	commands := map[string]string{}
	add := func(id string, p bbrSelection) {
		if token := p.token(); token != "" {
			commands[id] = "sudo backpack network netspeed apply '" + token + "'"
		}
	}
	if s.Phase == "reboot-required" {
		if (s.Choice == bbr3Action || s.Choice == switchKernel) && s.RebootRequired && (xanKernel.MatchString(s.TargetKernel) || (s.Choice == switchKernel && stockKernel(s.TargetKernel))) {
			p := bbrSelection{runtime.GOARCH, s.TargetKernel, "4", ""}
			if xanKernel.MatchString(s.TargetKernel) {
				p.version = "3"
			}
			add(s.Choice, p)
		}
		return commands
	}
	if s.Phase != "" && s.Phase != "finished" {
		return commands
	}
	for _, id := range s.BBRChoices {
		if s.Congestion != netSpeedAlgorithms[id] {
			continue
		}
		p := bbrSelection{arch: runtime.GOARCH, kernel: s.Kernel, choice: id}
		if id == "4" {
			p.version = s.BBRVersion
		}
		add(id, p)
		if p.version == "3" {
			add(bbr3Action, p)
		}
	}
	if s.Phase == "finished" && s.Choice == disableBBR && !isBBR(s.Congestion) && s.Congestion != "" {
		commands[disableBBR] = "sudo backpack network netspeed disable"
	}
	if s.Phase == "finished" && (s.Choice == "9" || s.Choice == "10") {
		commands[s.Choice] = netSpeedMaintenanceCommand(s.Choice)
	}
	return commands
}

// Persist the requested defaults only after validating both boot entries.
// The current kernel keeps its live settings until the operator reboots.
func stageBootBBR(kernel string) error {
	config, err := os.ReadFile("/boot/config-" + kernel)
	if err != nil {
		return fmt.Errorf("check BBR in the installed kernel: %w", err)
	}
	if v := netSpeedConfigValue(string(config), "CONFIG_TCP_CONG_BBR"); v != "y" && v != "m" {
		return errors.New("installed kernel does not advertise BBR")
	}
	current := netSpeedTCPDefaults{netSpeedCongestion(), netSpeedQdisc()}
	data, err := os.ReadFile(netSpeedTCPPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	previous := current
	if saved := netSpeedRestorePreview(string(data), netSpeedKernel(), current); saved.Source == "saved" {
		previous = saved.netSpeedTCPDefaults
	}
	target := netSpeedTCPDefaults{"bbr", "fq"}
	if v := netSpeedConfigValue(string(config), "CONFIG_NET_SCH_FQ"); v != "y" && v != "m" {
		target.Queue = current.Queue
	}
	return selectBootKernel(kernel, func() error {
		return commitNetSpeedTCP(netSpeedTCPPath, netSpeedLegacyPath, current, target, &previous, func(string, string) error { return nil })
	})
}

func applyBBRPeer(ctx context.Context, p bbrSelection, in io.Reader, out io.Writer) error {
	if !p.valid() || runtime.GOOS != "linux" || p.arch != runtime.GOARCH || os.Geteuid() != 0 {
		return errors.New("use root on a compatible Linux host with the same CPU architecture")
	}
	lock, err := lockNetSpeedCLI()
	if err != nil {
		return err
	}
	defer lock.Close()
	name := netSpeedAlgorithms[p.choice]
	fmt.Fprintf(out, "TCP acceleration · Linux %s · %s\n", p.kernel, name)
	if p.kernel != netSpeedKernel() {
		return installPeerKernel(ctx, p, bufio.NewScanner(in), out)
	}
	if p.choice == "4" {
		if err := ensureBBR(ctx); err != nil {
			if !ubuntuGeneric(p.kernel) {
				return err
			}
			if !netSpeedTerminalYes(ctx, bufio.NewScanner(in), out, "Install matching Ubuntu kernel modules?") {
				return ctx.Err()
			}
			if err := installUbuntuModules(ctx, p.kernel); err != nil {
				return err
			}
		}
		if p.version != "" && p.version != runningBBRVersion() {
			return fmt.Errorf("the running kernel did not report BBRv%s. Settings unchanged", p.version)
		}
	} else if !slices.Contains(registeredTCP(), name) {
		loadTCPModule(ctx, name)
	}
	if !slices.Contains(currentBBRChoices(registeredTCP(), probeTCP), p.choice) {
		return fmt.Errorf("Linux %s cannot use %s. Settings unchanged", p.kernel, name)
	}
	if netSpeedCongestion() != name {
		j := netSpeedRunner{choice: p.choice, transient: true}
		if err := j.applyTCPDefaults(ctx); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "Verified · %s is active on Linux %s.\n", name, p.kernel)
	return nil
}

func installPeerKernel(ctx context.Context, p bbrSelection, input *bufio.Scanner, out io.Writer) error {
	if p.choice != "4" || p.arch != "amd64" {
		return fmt.Errorf("boot Linux %s with %s and repeat this command", p.kernel, netSpeedAlgorithms[p.choice])
	}
	ask := func() bool {
		return netSpeedTerminalYes(ctx, input, out, "Install Linux "+p.kernel+" alongside your kernel and save BBR for the next boot? Keep console access ready.")
	}
	if slices.Contains(kernelChoices(netSpeedKernel()), p.kernel) && (stockKernel(p.kernel) || p.version == "3") {
		if !netSpeedTerminalYes(ctx, input, out, "Select this installed kernel for the next boot and enable BBR? Keep console access ready.") {
			return ctx.Err()
		}
		if err := switchBBRKernel(p.kernel); err != nil {
			return err
		}
		fmt.Fprintf(out, "Restart into Linux %s and repeat this command to verify.\n", p.kernel)
		return nil
	}
	if xanKernel.MatchString(p.kernel) && p.version == "3" {
		suite, err := bbr3Preflight()
		if err != nil {
			return err
		}
		if !ask() {
			return ctx.Err()
		}
		return runXanMod(ctx, suite, xanMirrors, p.kernel, func(_, m string) { fmt.Fprintln(out, m) }, func() bool { return true }, nil)
	}
	osInfo, _ := os.ReadFile("/etc/os-release")
	ubuntu := ubuntuGeneric(p.kernel)
	if !ubuntu && !(netSpeedConfigValue(string(osInfo), "ID") == "debian" && debKernel.MatchString(p.kernel)) {
		return fmt.Errorf("the peer needs Linux %s. No compatible automatic installation is available on this host", p.kernel)
	}
	if err := bootPreflight(); err != nil {
		return err
	}
	packages := []string{"linux-image-" + p.kernel}
	if ubuntu {
		packages = append(packages, "linux-modules-"+p.kernel)
		extra := "linux-modules-extra-" + p.kernel
		if _, err := aptCommand(ctx, "/", "apt-cache", "show", extra); err == nil {
			packages = append(packages, extra)
		}
	}
	if !ask() {
		return ctx.Err()
	}
	if err := installCheckedPackages(ctx, packages); err != nil {
		return err
	}
	if err := updateGRUB(); err != nil {
		return fmt.Errorf("refresh boot entries after kernel installation: %w", err)
	}
	for _, k := range []string{p.kernel, netSpeedKernel()} {
		if err := verifyBootFiles("/boot", k); err != nil {
			return err
		}
	}
	if err := stageBootBBR(p.kernel); err != nil {
		return err
	}
	fmt.Fprintf(out, "BBR saved. Reboot into Linux %s and repeat this command to verify.\n", p.kernel)
	return nil
}
