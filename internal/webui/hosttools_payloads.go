package webui

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
)

const (
	optimizerURL = "https://raw.githubusercontent.com/samsesh/Ubuntu-Optimizer/aa65754d953007067deb669434a63ab965777d74/ubuntu-optimizer.sh"
	optimizerSHA = "f8469e3b3af3bc1f9c460b4b5f606c63b0cf44c4e1419e2b9f444438f5217db4"
	benchmarkURL = "https://raw.githubusercontent.com/teddysun/across/fdb40962837b2e24bc94b87c2b1786ad2308489a/bench.sh"
	benchmarkSHA = "fbc7d7ec27f59939ba798f456ed3d31931c6d3d4604a63e6d563b19a4974ae04"
)

type speedtestHost struct {
	ID       uint32 "json:\"id\""
	Name     string "json:\"name\""
	Location string "json:\"location\""
	Country  string "json:\"country\""
}

func hostToolIran() bool {
	// The panel is normally installed in Iran. A confirmed foreign location
	// hides and disables network speed tests, including the Bench.sh mode.
	code := identity().countryCode
	return code == "" || strings.EqualFold(code, "IR")
}

func applyUbuntuOptimizer(ctx context.Context, out io.Writer) error {
	if !onUbuntu() || os.Geteuid() != 0 {
		return errors.New("Ubuntu Optimizer requires root on Ubuntu")
	}
	lock, err := lockNetSpeed()
	if err != nil {
		return err
	}
	defer lock.Close()
	fmt.Fprintln(out, "Downloading the verified Ubuntu Optimizer script…")
	data, err := fetchNetSpeed(ctx, optimizerURL, optimizerSHA)
	if err != nil {
		return err
	}
	// The upstream swap step reformats /swapfile on every run. Keep an
	// existing swap file, and only enable optional units included by the script.
	script := strings.Replace(string(data), "\nswap_maker\n", "\nif [[ ! -e /swapfile && ! -L /swapfile ]]; then swap_maker; fi\n", 1)
	script = strings.Replace(script, "systemctl enable preload haveged snapd cron", "systemctl enable preload haveged cron", 1)
	dir, err := os.MkdirTemp("", "backpack-optimizer-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "optimizer.sh")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		return err
	}

	backupRoot := "/var/backups/backpack"
	if err := os.MkdirAll(backupRoot, 0700); err != nil {
		return err
	}
	backup, err := os.MkdirTemp(backupRoot, "ubuntu-optimizer-")
	if err != nil {
		return err
	}
	archive := filepath.Join(backup, "settings.tar.gz")
	args := []string{"-czf", archive, "-C", "/"}
	for _, path := range []string{"etc/ssh/sshd_config", "etc/ssh/sshd_config.d", "etc/resolv.conf", "etc/sysctl.conf",
		"etc/sysctl.d", "etc/security/limits.conf", "etc/profile", "etc/fstab", "etc/default/ufw", "etc/ufw"} {
		if _, err := os.Lstat("/" + path); err == nil {
			args = append(args, path)
		}
	}
	if err := hostToolProcess(ctx, dir, out, "tar", args...); err != nil {
		os.RemoveAll(backup)
		return fmt.Errorf("back up system settings: %w", err)
	}
	fmt.Fprintln(out, "Configuration backup:", archive)
	fmt.Fprintln(out, "Applying Ubuntu Optimizer…")
	return hostToolProcess(ctx, dir, out, "bash", "-e", path)
}

func speedtestPath() string { return filepath.Join(app.ConfigDir, "speedtest", "ookla-1.2.0") }

func speedtestInstalled() bool {
	info, err := os.Stat(speedtestPath())
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0100 != 0
}

func installHostSpeedtest(ctx context.Context, out io.Writer) error {
	arch, sha := "x86_64", "5690596c54ff9bed63fa3732f818a05dbc2db19ad36ed68f21ca5f64d5cfeeb7"
	switch runtime.GOARCH {
	case "arm64":
		arch, sha = "aarch64", "3953d231da3783e2bf8904b6dd72767c5c6e533e163d3742fd0437affa431bd3"
	case "amd64":
	default:
		return errors.New("Ookla Speedtest requires amd64 or arm64")
	}
	fmt.Fprintln(out, "Downloading Ookla Speedtest CLI 1.2.0…")
	url := "https://install.speedtest.net/app/cli/ookla-speedtest-1.2.0-linux-" + arch + ".tgz"
	data, err := fetchVerifiedHostAsset(ctx, url, sha, 8<<20)
	if err != nil {
		return err
	}
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer z.Close()
	t := tar.NewReader(z)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return errors.New("Ookla archive did not contain speedtest")
		}
		if err != nil {
			return err
		}
		if h.Name != "speedtest" || h.Typeflag != tar.TypeReg {
			continue
		}
		bin, err := io.ReadAll(io.LimitReader(t, 16<<20))
		if err != nil {
			return err
		}
		if int64(len(bin)) != h.Size || !bytes.HasPrefix(bin, []byte("\x7fELF")) {
			return errors.New("The verified archive did not contain a usable Linux executable")
		}
		if err := app.WriteFileAtomic(speedtestPath(), bin, 0755); err != nil {
			return err
		}
		fmt.Fprintln(out, "Ookla Speedtest CLI installed.")
		return nil
	}
}

func runHostSpeedtest(ctx context.Context, out io.Writer, req hostToolRequest) ([]speedtestHost, error) {
	switch req.Action {
	case "install":
		return nil, installHostSpeedtest(ctx, out)
	case "remove":
		if err := os.Remove(speedtestPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		fmt.Fprintln(out, "The panel's Ookla Speedtest CLI was removed.")
		return nil, nil
	}
	if !speedtestInstalled() {
		return nil, errors.New("Install the Ookla CLI first")
	}
	args := []string{"--accept-license", "--accept-gdpr"}
	if req.Action == "servers" {
		var raw bytes.Buffer
		err := hostToolProcess(ctx, "", &raw, speedtestPath(), append(args, "--servers", "--format=json")...)
		if err != nil {
			fmt.Fprintln(out, raw.String())
			return nil, err
		}
		var list struct{ Servers []speedtestHost }
		if err := json.Unmarshal(raw.Bytes(), &list); err != nil {
			return nil, fmt.Errorf("read Ookla server list: %w", err)
		}
		if len(list.Servers) == 0 {
			return nil, errors.New("Ookla returned no test servers")
		}
		return list.Servers, nil
	}
	if req.ServerID != 0 {
		args = append(args, "--server-id="+strconv.FormatUint(uint64(req.ServerID), 10))
	}
	args = append(args, "--progress=no")
	fmt.Fprintln(out, "Running Speedtest from this server…")
	test, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	return nil, hostToolProcess(test, "", out, speedtestPath(), args...)
}

func runHostBenchmark(ctx context.Context, out io.Writer, network bool) error {
	fmt.Fprintln(out, "Downloading the verified Bench.sh script…")
	data, err := fetchNetSpeed(ctx, benchmarkURL, benchmarkSHA)
	if err != nil {
		return err
	}
	data = prepareHostBenchmark(data, network)
	dir, err := os.MkdirTemp("", "backpack-bench-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if network {
		if !speedtestInstalled() {
			return errors.New("Install Ookla CLI in Speedtest before running a network benchmark")
		}
		sub := filepath.Join(dir, "speedtest-cli")
		if err := os.Mkdir(sub, 0700); err != nil {
			return err
		}
		if err := os.Symlink(speedtestPath(), filepath.Join(sub, "speedtest")); err != nil {
			return err
		}
	}
	path := filepath.Join(dir, "bench.sh")
	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	return hostToolProcess(ctx, dir, out, "bash", path)
}

func prepareHostBenchmark(data []byte, network bool) []byte {
	script := string(data)
	// Metadata is optional. HTTP errors must not become organization names,
	// and a blocked lookup must not prevent the disk benchmark from running.
	lookup := `backpack_geo() {
    local value
    value="$(curl -fsS --connect-timeout 3 --max-time 5 "https://ipinfo.io/$1" 2>/dev/null)" || return
    [[ -n "$value" && "$value" != *'<'* && ${#value} -lt 256 ]] || return
    printf '%s' "$value"
}
ipv4_info() {`
	script = strings.Replace(script, "ipv4_info() {", lookup, 1)
	for _, field := range []string{"org", "city", "country", "region"} {
		script = strings.ReplaceAll(script, "${ip_check_cmd} http://ipinfo.io/"+field, "backpack_geo "+field)
	}
	script = strings.ReplaceAll(script, "http://icanhazip.com", "https://icanhazip.com")
	script = strings.Replace(script, "No ISP detected", "Location lookup unavailable", 1)
	script = strings.Replace(script, "\nclear\n", "\n", 1)
	if !network {
		script = strings.Replace(script, "install_speedtest && speed && cleanup", "cleanup", 1)
	}
	return []byte(script)
}
