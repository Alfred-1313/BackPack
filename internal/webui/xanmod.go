package webui

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// https://dl.xanmod.org/archive.key
// D38D 7D1D A134 9567 ADED 882D 86F7 D09E E734 E623
// Only the temporary XanMod source trusts this key.
//
//go:embed xanmod.asc
var xanArchiveKey []byte

var xanMirrors = []string{"https://deb.xanmod.org", "https://mirrors.tuna.tsinghua.edu.cn/xanmod", "https://mirrors.bfsu.edu.cn/xanmod"}

type xanProgress func(stage, message string)
type kernelPlan struct {
	release string
	files   []string
}

// Keep diagnostics short and never pass APT's raw progress through the API.
type aptTail []byte

func (t *aptTail) Write(p []byte) (int, error) {
	const size = 4096
	n := len(p)
	if n >= size {
		*t = append((*t)[:0], p[n-size:]...)
	} else {
		if extra := len(*t) + n - size; extra > 0 {
			*t = (*t)[extra:]
		}
		*t = append(*t, p...)
	}
	return n, nil
}

func aptCommand(ctx context.Context, dir, bin string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, bin, args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_MODE=l")
	var tail aptTail
	c.Stdout, c.Stderr = &tail, &tail
	err := c.Run()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		for _, line := range strings.Split(string(tail), "\n") {
			if strings.HasPrefix(line, "E: ") || strings.HasPrefix(line, "dpkg: error") {
				return "", fmt.Errorf("%s: %.320s", bin, line)
			}
		}
		return "", fmt.Errorf("%s: %w", bin, err)
	}
	return string(tail), nil
}

var imageDependency = regexp.MustCompile(`(?m)^Depends: [^\n]*\blinux-image-([0-9][a-zA-Z0-9.+-]*-x64v[12]-xanmod[0-9]+)\b`)

func xanRelease(metadata, pkg string) (string, error) {
	match := imageDependency.FindStringSubmatch(metadata)
	if match == nil || !(pkg == xanMain && strings.Contains(match[1], "-x64v2-") || pkg == xanLTS && strings.Contains(match[1], "-x64v1-")) || !strings.Contains(metadata, "linux-headers-"+match[1]) {
		return "", errors.New("no matching XanMod image and headers in the signed index")
	}
	return match[1], nil
}

// Ask APT to validate InRelease, the package index and all three .deb hashes.
// No edits to /etc/apt or global keyrings. Use fresh lists for every mirror.
func downloadXanMod(ctx context.Context, work, suite, mirror, pkg, exact string) (kernelPlan, error) {
	var empty kernelPlan
	dir, err := os.MkdirTemp(work, "repo-")
	if err != nil {
		return empty, err
	}
	if err = os.Chmod(dir, 0755); err != nil {
		return empty, err
	}
	if err = os.Mkdir(filepath.Join(dir, "lists"), 0755); err != nil {
		return empty, err
	}
	key := filepath.Join(dir, "xanmod.asc")
	if err = os.WriteFile(key, xanArchiveKey, 0644); err != nil {
		return empty, err
	}
	source := filepath.Join(dir, "xanmod.list")
	entry := fmt.Sprintf("deb [arch=amd64 signed-by=%s] %s %s main\n", key, mirror, suite)
	if err = os.WriteFile(source, []byte(entry), 0644); err != nil {
		return empty, err
	}
	opts := []string{"-o", "Dir::Etc::sourcelist=" + source, "-o", "Dir::Etc::sourceparts=-", "-o", "Dir::State::lists=" + dir + "/lists",
		"-o", "Dir::Cache::pkgcache=", "-o", "Dir::Cache::srcpkgcache=", "-o", "Acquire::Retries=0", "-o", "Acquire::Languages=none",
		"-o", "Acquire::https::Timeout=20", "-o", "Acquire::AllowInsecureRepositories=false", "-o", "APT::Get::AllowUnauthenticated=false",
		"-o", "Acquire::Check-Date=true", "-o", "Acquire::Check-Valid-Until=true", "-o", "Acquire::Max-ValidTime=7776000"}
	// Do not make a broken, unrelated OS mirror block this signed download.
	if _, err = aptCommand(ctx, dir, "apt-get", append(opts, "-o", "APT::Update::Error-Mode=any", "update")...); err != nil {
		return empty, err
	}
	release := exact
	var packages []string
	if release == "" {
		meta, err := aptCommand(ctx, dir, "apt-cache", append(opts, "--no-all-versions", "show", pkg)...)
		if err != nil {
			return empty, err
		}
		release, err = xanRelease(meta, pkg)
		if err != nil {
			return empty, err
		}
		packages = append(packages, pkg)
	}
	packages = append(packages, "linux-image-"+release, "linux-headers-"+release)
	if _, err = aptCommand(ctx, dir, "apt-get", append(append(opts, "download"), packages...)...); err != nil {
		return empty, err
	}
	plan := kernelPlan{release: release}
	for _, name := range packages {
		files, err := filepath.Glob(filepath.Join(dir, name+"_*_amd64.deb"))
		if err != nil || len(files) != 1 {
			return empty, fmt.Errorf("missing signed %s package", name)
		}
		plan.files = append(plan.files, files[0])
	}
	return plan, nil
}

func runXanMod(ctx context.Context, suite string, mirrors []string, exact string, progress xanProgress, confirm func() bool, verified func(string)) error {
	work, err := os.MkdirTemp("/var/cache", "backpack-kernel-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	if err = os.Chmod(work, 0755); err != nil {
		return err
	}
	if len(mirrors) == 0 {
		return errors.New("no XanMod source configured")
	}
	pkg := xanPackage()
	if exact != "" {
		if !xanKernel.MatchString(exact) {
			return errors.New("invalid XanMod kernel release")
		}
		if strings.Contains(exact, "-x64v1-") {
			pkg = xanLTS
		} else if pkg != xanMain {
			return errors.New("the requested kernel requires an x86-64-v2 CPU")
		}
	}
	var plan kernelPlan
	for i, mirror := range mirrors {
		progress("download", fmt.Sprintf("Checking signed %s packages · source %d of %d", pkg, i+1, len(mirrors)))
		fetch, cancel := context.WithTimeout(ctx, 6*time.Minute)
		plan, err = downloadXanMod(fetch, work, suite, mirror, pkg, exact)
		cancel()
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if err != nil {
		return fmt.Errorf("could not fetch a verified XanMod kernel for %s: %w", suite, err)
	}
	progress("download", "Signed packages verified · Linux "+plan.release)
	args := []string{"--no-remove", "--no-install-recommends", "-o", "APT::Get::AllowUnauthenticated=false", "-o", "Dpkg::Options::=--force-confold", "install"}
	args = append(args, plan.files...)
	if _, err := aptCommand(ctx, work, "apt-get", append([]string{"-s"}, args...)...); err != nil {
		return fmt.Errorf("kernel compatibility check failed: %w", err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !confirm() {
		return ctx.Err()
	}
	// Once dpkg starts, do not kill it when a browser or terminal disconnects.
	progress("run", "Installing Linux "+plan.release+" alongside your current kernel…")
	if _, err := aptCommand(context.WithoutCancel(ctx), work, "apt-get", append([]string{"-y"}, args...)...); err != nil {
		return fmt.Errorf("kernel installation failed: %w", err)
	}
	progress("verify", "Checking kernel, initramfs and GRUB…")
	if err := updateGRUB(); err != nil {
		return fmt.Errorf("refresh boot entries after kernel installation: %w", err)
	}
	if err := verifyBootFiles("/boot", plan.release); err != nil {
		return err
	}
	if err := verifyBootFiles("/boot", netSpeedKernel()); err != nil {
		return fmt.Errorf("Check the previous kernel before rebooting. %w", err)
	}
	if err := stageBootBBR(plan.release); err != nil {
		return err
	}
	if verified != nil {
		verified(plan.release)
	}
	progress("verify", "Kernel ready. Reboot into Linux "+plan.release+" to use BBRv3.")
	return nil
}

func verifyBootFiles(boot, release string) error {
	for _, file := range []string{"vmlinuz-" + release, "initrd.img-" + release} {
		info, err := os.Stat(filepath.Join(boot, file))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("missing %s. Repair the boot files before rebooting", file)
		}
	}
	grub, err := os.ReadFile(filepath.Join(boot, "grub/grub.cfg"))
	if err != nil || !grubHasKernel(string(grub), release) {
		return errors.New("GRUB has no entry for the installed kernel. Check the boot configuration before rebooting")
	}
	return nil
}

// Reject comments, similarly named builds and entries missing the initramfs.
func grubHasKernel(config, release string) bool {
	found := false
	for _, line := range strings.Split(config, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "menuentry":
			found = false
		case "linux", "linuxefi":
			found = filepath.Base(fields[1]) == "vmlinuz-"+release
		case "initrd", "initrdefi":
			if found {
				for _, f := range fields[1:] {
					if filepath.Base(f) == "initrd.img-"+release {
						return true
					}
				}
			}
		}
	}
	return false
}
