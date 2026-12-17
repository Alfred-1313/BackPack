package webui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/optimize"
)

const (
	netSpeedTCPPath    = optimize.TCPPolicyPath
	netSpeedLegacyPath = "/etc/sysctl.conf"
	netSpeedTCPKey     = "net.ipv4.tcp_congestion_control"
	netSpeedQueueKey   = "net.core.default_qdisc"
	netSpeedPrevious   = "# Previous TCP defaults: "
	netSpeedRestored   = "# Restored TCP defaults: "
)

type netSpeedTCPDefaults struct {
	Algorithm string `json:"algorithm"`
	Queue     string `json:"queue"`
}

type netSpeedRestore struct {
	netSpeedTCPDefaults
	Source string `json:"source"`
}

var netSpeedSettingName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,31}$`)

func netSpeedConfigValue(content, name string) string {
	for _, line := range strings.Split(content, "\n") {
		if value, ok := strings.CutPrefix(line, name+"="); ok {
			return strings.Trim(strings.TrimSpace(value), "\"")
		}
	}
	return ""
}

func netSpeedTCPRestore(content, kernelConfig string, available []string, current netSpeedTCPDefaults) netSpeedRestore {
	for _, line := range strings.Split(content, "\n") {
		value, saved := strings.CutPrefix(line, netSpeedPrevious)
		if !saved {
			value, _ = strings.CutPrefix(line, netSpeedRestored)
			if value == line {
				continue
			}
		}
		fields := strings.Fields(value)
		if len(fields) == 2 && netSpeedSettingName.MatchString(fields[0]) && netSpeedSettingName.MatchString(fields[1]) {
			source := "restored"
			if saved {
				source = "saved"
			}
			return netSpeedRestore{netSpeedTCPDefaults{fields[0], fields[1]}, source}
		}
	}
	tcp := netSpeedConfigValue(kernelConfig, "CONFIG_DEFAULT_TCP_CONG")
	source := "kernel"
	if !netSpeedSettingName.MatchString(tcp) || !slices.Contains(available, tcp) {
		tcp = "reno" // Linux always supplies Reno.
		if slices.Contains(available, "cubic") {
			tcp = "cubic"
		}
		source = "fallback"
	}
	queue := netSpeedConfigValue(kernelConfig, "CONFIG_DEFAULT_NET_SCH")
	if !netSpeedSettingName.MatchString(queue) {
		if strings.Contains(kernelConfig, "# CONFIG_NET_SCH_DEFAULT is not set") {
			queue = "pfifo_fast"
		} else {
			queue = current.Queue
			source = "fallback"
		}
	}
	return netSpeedRestore{netSpeedTCPDefaults{tcp, queue}, source}
}

func netSpeedRestorePreview(content, kernel string, current netSpeedTCPDefaults) netSpeedRestore {
	config, _ := os.ReadFile(filepath.Join("/boot", "config-"+kernel))
	raw, _ := os.ReadFile("/proc/sys/net/ipv4/tcp_available_congestion_control")
	return netSpeedTCPRestore(content, string(config), strings.Fields(string(raw)), current)
}

func netSpeedQdisc() string {
	raw, _ := os.ReadFile("/proc/sys/net/core/default_qdisc")
	return strings.TrimSpace(string(raw))
}

func netSpeedNativeTCP(choice string) bool {
	return netSpeedAlgorithms[choice] != "" || choice == "9" || choice == disableBBR
}

func netSpeedTCPFile(target netSpeedTCPDefaults, previous *netSpeedTCPDefaults) []byte {
	content := "# TCP defaults managed by BackPack.\n"
	if previous != nil {
		content += netSpeedPrevious + previous.Algorithm + " " + previous.Queue + "\n"
	} else {
		content += netSpeedRestored + target.Algorithm + " " + target.Queue + "\n"
	}
	return []byte(content + netSpeedTCPKey + " = " + target.Algorithm + "\n" + netSpeedQueueKey + " = " + target.Queue + "\n")
}

// Remove only competing assignments from the file procps reads after sysctl.d.
func netSpeedWithoutTCPSettings(content string) string {
	lines := strings.SplitAfter(content, "\n")
	kept := lines[:0]
	for _, line := range lines {
		key, _, found := strings.Cut(strings.TrimSpace(line), "=")
		key = strings.ReplaceAll(strings.TrimSpace(strings.TrimPrefix(key, "-")), "/", ".")
		if found && (key == netSpeedTCPKey || key == netSpeedQueueKey) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "")
}

func netSpeedSetTCP(ctx context.Context, key, value string) error {
	out, err := exec.CommandContext(ctx, "sysctl", "-w", key+"="+value).CombinedOutput()
	if err != nil {
		return fmt.Errorf("set %s to %s: %w (%s)", key, value, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func commitNetSpeedTCP(configPath, legacyPath string, current, target netSpeedTCPDefaults, previous *netSpeedTCPDefaults, set func(key, value string) error) error {
	for _, value := range []string{current.Algorithm, current.Queue, target.Algorithm, target.Queue} {
		if !netSpeedSettingName.MatchString(value) {
			return errors.New("could not determine valid TCP and queue defaults")
		}
	}
	var original []byte
	var info os.FileInfo
	resolved, err := filepath.EvalSymlinks(legacyPath)
	if err == nil {
		info, err = os.Stat(resolved)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("expected a regular sysctl.conf file")
		}
		original, err = os.ReadFile(resolved)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return err
	}
	cleaned := netSpeedWithoutTCPSettings(string(original))
	changedLegacy := cleaned != string(original)

	if current.Algorithm != target.Algorithm {
		if err := set(netSpeedTCPKey, target.Algorithm); err != nil {
			return err
		}
	}
	rollbackTCP := func() error {
		if current.Algorithm != target.Algorithm {
			return set(netSpeedTCPKey, current.Algorithm)
		}
		return nil
	}
	if current.Queue != target.Queue {
		if err := set(netSpeedQueueKey, target.Queue); err != nil {
			return errors.Join(err, rollbackTCP())
		}
	}
	rollback := func(err error) error {
		if current.Queue != target.Queue {
			err = errors.Join(err, set(netSpeedQueueKey, current.Queue))
		}
		return errors.Join(err, rollbackTCP())
	}
	if changedLegacy {
		if err := app.WriteFileAtomic(resolved, []byte(cleaned), info.Mode().Perm()); err != nil {
			return rollback(err)
		}
	}
	if err := app.WriteFileAtomic(configPath, netSpeedTCPFile(target, previous), 0644); err != nil {
		if changedLegacy {
			err = errors.Join(err, app.WriteFileAtomic(resolved, original, info.Mode().Perm()))
		}
		return rollback(err)
	}
	return nil
}

func (j *netSpeedRunner) applyTCPDefaults(ctx context.Context) error {
	current := netSpeedTCPDefaults{netSpeedCongestion(), netSpeedQdisc()}
	content, err := os.ReadFile(netSpeedTCPPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	restore := netSpeedRestorePreview(string(content), netSpeedKernel(), current)
	target := restore.netSpeedTCPDefaults
	var previous *netSpeedTCPDefaults
	if j.choice == disableBBR {
		target.Algorithm, err = disabledAlgorithm(restore.Algorithm, probeTCP)
		if err != nil {
			return err
		}
		target.Queue = current.Queue
	} else if j.choice != "9" {
		previous = &current
		if restore.Source == "saved" {
			previous = &restore.netSpeedTCPDefaults
		}
		target.Algorithm, target.Queue = netSpeedAlgorithms[j.choice], "fq"
		if j.choice == "4" {
			if err := ensureBBR(ctx); err != nil {
				return err
			}
		}
		if !probeTCP(target.Algorithm) {
			return fmt.Errorf("Linux rejected %s on a TCP socket", target.Algorithm)
		}
		if current.Queue != "fq" && !netSpeedModuleAvailable("sch_fq") {
			target.Queue = current.Queue
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Complete the short transaction even if the browser closes during a write.
	set := func(key, value string) error {
		write, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return netSpeedSetTCP(write, key, value)
	}
	// An available fq module can still be denied in a VPS. Retry only
	// a rejected queue change and only after a successful TCP rollback.
	queueRejected := false
	apply := func() error {
		return commitNetSpeedTCP(netSpeedTCPPath, netSpeedLegacyPath, current, target, previous, func(key, value string) error {
			err := set(key, value)
			if key == netSpeedQueueKey && value == "fq" && err != nil {
				queueRejected = true
			}
			return err
		})
	}
	err = apply()
	if err != nil && j.choice != "9" && j.choice != disableBBR && queueRejected && netSpeedCongestion() == current.Algorithm && netSpeedQdisc() == current.Queue && ctx.Err() == nil {
		target.Queue = current.Queue
		err = apply()
	}
	if err != nil {
		return fmt.Errorf("apply TCP defaults: %w", err)
	}
	if netSpeedCongestion() != target.Algorithm || netSpeedQdisc() != target.Queue {
		return errors.New("the kernel did not retain the requested TCP defaults")
	}
	return nil
}
