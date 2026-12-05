package omni

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/backpack/backpack/internal/app"
)

const GREMaxMTU = 9000

type SetupOptions struct {
	Connections    int `json:"connections,omitempty"`
	BandwidthMbps  int `json:"bandwidthMbps,omitempty"`
	Queue          int `json:"queue,omitempty"`
	MTU            int `json:"mtu,omitempty"`
	RestartSeconds int `json:"restartSeconds,omitempty"`
}

func ServiceName(name string) string { return "backpack-omni-" + name + ".service" }

func tuningPath(name string) string {
	return filepath.Join(app.ServiceDir, ServiceName(name)+".d", "backpack-tuning.conf")
}

func ReadSetupOptions(name string) SetupOptions {
	var options SetupOptions
	if !namePattern.MatchString(name) {
		return options
	}
	body, _ := os.ReadFile(tuningPath(name))
	for line := range strings.SplitSeq(string(body), "\n") {
		if value, ok := strings.CutPrefix(line, "RestartSec="); ok {
			options.RestartSeconds, _ = strconv.Atoi(value)
		}
		if strings.HasPrefix(line, "ExecStartPost=") {
			args := strings.Fields(line)
			for i, arg := range args[:max(0, len(args)-1)] {
				switch arg {
				case "txqueuelen":
					options.Queue, _ = strconv.Atoi(args[i+1])
				case "mtu":
					options.MTU, _ = strconv.Atoi(args[i+1])
				}
			}
		}
	}
	return options
}

var interfaceName = regexp.MustCompile(`^bpo[A-Za-z0-9_-]{1,12}$`)

// ConfigureService preserves settings when the pinned manager rewrites its
// unit. Interface settings take effect on the live link and are reapplied
// by systemd when the manager brings the link up again.
func ConfigureService(ctx context.Context, name string, options SetupOptions) error {
	return SaveServiceOptions(ctx, name, options, true)
}

// SaveServiceOptions also saves settings for a deliberately stopped tunnel.
func SaveServiceOptions(ctx context.Context, name string, options SetupOptions, apply bool) error {
	if options.Queue == 0 && options.MTU == 0 && options.RestartSeconds == 0 {
		return nil
	}
	if !namePattern.MatchString(name) || options.Queue < 0 || options.Queue > 16384 ||
		options.RestartSeconds < 0 || options.RestartSeconds > 60 ||
		options.MTU != 0 && (options.MTU < 576 || options.MTU > GREMaxMTU) {
		return errors.New("invalid OmniTunnel service tuning")
	}
	var body strings.Builder
	body.WriteString("[Service]\n")
	if options.RestartSeconds > 0 {
		fmt.Fprintf(&body, "RestartSec=%d\n", options.RestartSeconds)
	}
	var ip string
	var linkArgs []string
	if options.Queue > 0 || options.MTU > 0 {
		conf, err := os.ReadFile(filepath.Join(app.ConfigDir, "omnitunnel", "inst", name, "instance.conf"))
		if err != nil {
			return err
		}
		var dev, mode string
		for _, line := range strings.Split(string(conf), "\n") {
			key, value, _ := strings.Cut(line, "=")
			switch key {
			case "DEV":
				dev = value
			case "TYPE":
				mode = value
			}
		}
		if options.MTU > 0 && mode != "gre" {
			return errors.New("the OmniTunnel MTU override is only supported on GRE")
		}
		if !interfaceName.MatchString(dev) {
			return errors.New("OmniTunnel did not report its managed interface")
		}
		ip, err = exec.LookPath("ip")
		if err != nil {
			return err
		}
		linkArgs = []string{"link", "set", "dev", dev}
		if options.Queue > 0 {
			linkArgs = append(linkArgs, "txqueuelen", strconv.Itoa(options.Queue))
		}
		if options.MTU > 0 {
			linkArgs = append(linkArgs, "mtu", strconv.Itoa(options.MTU))
		}
		fmt.Fprintf(&body, "ExecStartPost=-%s %s\n", ip, strings.Join(linkArgs, " "))
	}
	path := tuningPath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if err := app.WriteFileAtomic(path, []byte(body.String()), 0644); err != nil {
		return err
	}
	if err := exec.CommandContext(ctx, "systemctl", "daemon-reload").Run(); err != nil {
		return err
	}
	if ip != "" && apply {
		out, err := exec.CommandContext(ctx, ip, linkArgs...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("apply OmniTunnel interface settings: %s: %w", strings.TrimSpace(string(out)), err)
		}
	}
	return nil
}

func removeServiceTuning(ctx context.Context, name string) error {
	path := tuningPath(name)
	if err := os.Remove(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	_ = os.Remove(filepath.Dir(path))
	return exec.CommandContext(ctx, "systemctl", "daemon-reload").Run()
}
