package webui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
)

const (
	disableBBR   = "disable-bbr"
	switchKernel = "switch-kernel"
	removeXan    = "remove-xanmod"
	cancelBoot   = "cancel-kernel"
	grubBBRFile  = "/etc/default/grub.d/99-backpack-bbr.cfg"
	grubManaged  = "# Managed by BackPack TCP acceleration\n"
)

func isBBR(name string) bool {
	for _, v := range netSpeedAlgorithms {
		if name == v {
			return true
		}
	}
	return false
}

// A saved default can itself be BBR, especially on XanMod. Restore is
// deliberately separate from Disable, which must leave the BBR family.
func disabledAlgorithm(saved string, works func(string) bool) (string, error) {
	for _, name := range []string{saved, "cubic", "reno"} {
		if netSpeedSettingName.MatchString(name) && !isBBR(name) && works(name) {
			return name, nil
		}
	}
	return "", errors.New("No alternative TCP algorithm passed the socket check. BBR is unchanged.")
}

func stockKernel(k string) bool { return genericKernel.MatchString(k) || debKernel.MatchString(k) }

// Use the version-specific entry under Advanced options. Numeric positions
// and the first, unversioned menu entry change when a kernel is installed.
var grubEntryID = regexp.MustCompile(`(?:\$menuentry_id_option|--id)\s+['"]([a-zA-Z0-9._:+-]+)['"]\s*\{`)

func bootMenuID(grub, kernel string) string {
	var submenu, entry string
	linux := false
	for _, line := range strings.Split(grub, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "submenu", "menuentry":
			entry = ""
			linux = false
			if fields[0] == "submenu" || !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
				submenu = ""
			}
			m := grubEntryID.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			if fields[0] == "submenu" {
				if strings.HasPrefix(m[1], "gnulinux-advanced-") {
					submenu = m[1]
				}
			} else if strings.HasPrefix(m[1], "gnulinux-"+kernel+"-advanced-") && submenu != "" {
				entry = submenu + ">" + m[1]
			}
		case "linux", "linuxefi":
			linux = len(fields) > 1 && filepath.Base(fields[1]) == "vmlinuz-"+kernel && !slices.Contains(fields, "recovery")
		case "initrd", "initrdefi":
			if linux && entry != "" {
				for _, f := range fields[1:] {
					if filepath.Base(f) == "initrd.img-"+kernel {
						return entry
					}
				}
			}
		case "}":
			entry = ""
			linux = false
			if line == "}" {
				submenu = ""
			}
		}
	}
	return ""
}

func kernelChoices(current string) []string {
	grub, err := os.ReadFile("/boot/grub/grub.cfg")
	if err != nil {
		return nil
	}
	files, _ := filepath.Glob("/boot/vmlinuz-*")
	var choices []string
	for _, file := range files {
		k := strings.TrimPrefix(file, "/boot/vmlinuz-")
		if k == current || !(stockKernel(k) || xanKernel.MatchString(k)) {
			continue
		}
		if bootMenuID(string(grub), k) == "" {
			continue
		}
		info, err := os.Stat("/boot/initrd.img-" + k)
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			choices = append(choices, k)
		}
	}
	return choices
}

func updateGRUB() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, err := aptCommand(ctx, "/", "update-grub")
	return err
}

func defaultMatches(config, id string) bool {
	for _, line := range strings.Split(config, "\n") {
		if strings.TrimSpace(line) == "set default=\""+id+"\"" {
			return true
		}
	}
	return false
}

// Keep the operator's GRUB settings intact. If either GRUB or TCP staging
// fails, roll back the dedicated override before offering a reboot.
func withBootDefault(path, id string, generate func() error, stage func() error) error {
	old, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if exists && !strings.HasPrefix(string(old), grubManaged) {
		return errors.New("The BackPack GRUB override has been edited. Check it before switching.")
	}
	if err := app.WriteFileAtomic(path, []byte(grubManaged+"GRUB_DEFAULT='"+id+"'\n"), 0644); err != nil {
		return err
	}
	err = generate()
	if err == nil {
		err = stage()
	}
	if err == nil {
		return nil
	}
	var rollback error
	if exists {
		rollback = app.WriteFileAtomic(path, old, 0644)
	} else {
		rollback = os.Remove(path)
	}
	if rollback == nil {
		rollback = generate()
	}
	if rollback != nil {
		return fmt.Errorf("%w. GRUB rollback failed (%v). Check boot settings before rebooting", err, rollback)
	}
	return err
}

func selectBootKernel(k string, stage func() error) error {
	if err := verifyBootFiles("/boot", k); err != nil {
		return err
	}
	grub, err := os.ReadFile("/boot/grub/grub.cfg")
	if err != nil {
		return err
	}
	id := bootMenuID(string(grub), k)
	if id == "" {
		return fmt.Errorf("No version-specific GRUB entry for Linux %s. Check Advanced options before switching", k)
	}
	return withBootDefault(grubBBRFile, id, updateGRUB, func() error {
		cfg, err := os.ReadFile("/boot/grub/grub.cfg")
		if err != nil {
			return err
		}
		if !defaultMatches(string(cfg), id) || bootMenuID(string(cfg), k) != id {
			return errors.New("GRUB did not select the requested kernel")
		}
		if err := verifyBootFiles("/boot", netSpeedKernel()); err != nil {
			return err
		}
		return stage()
	})
}

func switchBBRKernel(k string) error {
	if err := bootPreflight(); err != nil {
		return err
	}
	if !slices.Contains(kernelChoices(netSpeedKernel()), k) {
		return errors.New("The selected boot entry is no longer available")
	}
	if xanKernel.MatchString(k) && strings.Contains(k, "-x64v2-") && xanPackage() != xanMain {
		return errors.New("This kernel needs an x86-64-v2 CPU")
	}
	return stageBootBBR(k)
}

func cancelKernelSwitch() error {
	if err := bootPreflight(); err != nil {
		return err
	}
	current := netSpeedTCPDefaults{netSpeedCongestion(), netSpeedQdisc()}
	if !netSpeedSettingName.MatchString(current.Algorithm) || !netSpeedSettingName.MatchString(current.Queue) {
		return errors.New("Could not read the running TCP settings")
	}
	data, err := os.ReadFile(netSpeedTCPPath)
	if err != nil {
		return err
	}
	saved := netSpeedRestorePreview(string(data), netSpeedKernel(), current)
	return selectBootKernel(netSpeedKernel(), func() error {
		return app.WriteFileAtomic(netSpeedTCPPath, netSpeedTCPFile(current, &saved.netSpeedTCPDefaults), 0644)
	})
}

// Never ask APT to resolve removals. dpkg refuses unsatisfied dependencies
// and cannot automatically remove extra kernels or unrelated packages.
func xanRemovalPlan(current, target string, packages map[string]string) ([]string, error) {
	if !stockKernel(current) || target == current || !xanKernel.MatchString(target) {
		return nil, errors.New("Boot the distribution kernel before removing XanMod")
	}
	image := "linux-image-" + target
	if _, ok := packages[image]; !ok {
		return nil, errors.New("The selected XanMod image is not installed by dpkg")
	}
	var plan []string
	for _, meta := range []string{xanMain, xanLTS} {
		for _, dep := range strings.Split(packages[meta], ",") {
			if fields := strings.Fields(dep); len(fields) > 0 && fields[0] == image {
				plan = append(plan, meta)
				break
			}
		}
	}
	if _, ok := packages["linux-headers-"+target]; ok {
		plan = append(plan, "linux-headers-"+target)
	}
	return append(plan, image), nil
}

func removeXanMod(ctx context.Context, target string) error {
	current := netSpeedKernel()
	if !stockKernel(current) || !xanKernel.MatchString(target) || !slices.Contains(kernelChoices(current), target) {
		return errors.New("Select an inactive XanMod kernel after booting back into Linux")
	}
	if err := bootPreflight(); err != nil {
		return err
	}
	packages := map[string]string{}
	for _, name := range []string{xanMain, xanLTS, "linux-image-" + target, "linux-headers-" + target} {
		line, err := aptCommand(ctx, "/", "dpkg-query", "-W", "-f=${db:Status-Status}|${Depends}", name)
		if err == nil && strings.HasPrefix(line, "installed|") {
			packages[name] = strings.TrimPrefix(line, "installed|")
		}
	}
	plan, err := xanRemovalPlan(current, target, packages)
	if err != nil {
		return err
	}
	if _, err := aptCommand(ctx, "/", "dpkg", append([]string{"--no-act", "--purge"}, plan...)...); err != nil {
		return fmt.Errorf("XanMod removal check failed: %w", err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := selectBootKernel(current, func() error { return nil }); err != nil {
		return err
	}
	if _, err := aptCommand(context.WithoutCancel(ctx), "/", "dpkg", append([]string{"--purge"}, plan...)...); err != nil {
		return fmt.Errorf("XanMod removal failed: %w", err)
	}
	if err := updateGRUB(); err != nil {
		return err
	}
	if err := verifyBootFiles("/boot", current); err != nil {
		return err
	}
	grub, err := os.ReadFile("/boot/grub/grub.cfg")
	id := bootMenuID(string(grub), current)
	if err != nil || id == "" || !defaultMatches(string(grub), id) {
		return errors.New("Check the distribution kernel in GRUB before rebooting. Could not confirm the boot selection after removal")
	}
	if _, err := os.Stat("/boot/vmlinuz-" + target); !errors.Is(err, os.ErrNotExist) {
		return errors.New("The XanMod image is still present. Check the package status")
	}
	return nil
}
