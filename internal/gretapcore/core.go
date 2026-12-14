// Package gretapcore installs and runs the verified Gretap core script.
package gretapcore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/assetfetch"
)

const (
	Label          = "Gretap"
	Repository     = "Alfred-1313/Gretap"
	Version        = "v1.0.0"
	commit         = "7fb6c17481dbf6328b938985cf0beaba38a15458"
	scriptDigest   = "86b0548f3cdc489d536282521a21881a07bc29daa382c87ec5b48063d12a6ed4"
	scriptName     = "gretap"
	directory      = "/usr/local/lib/backpack/helpers/gretap/" + Version
	InstallTimeout = 45 * time.Second
	maxSource      = 64 << 10
)

func Supported() bool { return runtime.GOOS == "linux" }

func UpdateCommand(tag string) string {
	if tag != Version {
		return ""
	}
	return "sudo backpack gretap update " + tag
}

func source() ([]byte, error) {
	f, err := os.Open(filepath.Join(directory, scriptName))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return checkedSource(f, scriptDigest)
}

func checkedSource(r io.Reader, want string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxSource+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSource || fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		return nil, fmt.Errorf("Gretap source checksum does not match %s", Version)
	}
	return data, nil
}

func InstalledVersion() (string, error) {
	if _, err := source(); err != nil {
		return "", err
	}
	if _, err := exec.LookPath("ip"); err != nil {
		return "", fmt.Errorf("Gretap needs iproute2 (ip)")
	}
	return Version, nil
}

func Require() error {
	if _, err := InstalledVersion(); err != nil {
		return fmt.Errorf("Gretap is unavailable: install the verified core with sudo backpack gretap install: %w", err)
	}
	return nil
}

var client = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

func InstallUpdate(ctx context.Context, tag string) error {
	if !Supported() || tag != Version {
		return fmt.Errorf("the verified Gretap release is %s for Linux", Version)
	}
	if os.Geteuid() != 0 {
		return fmt.Errorf("installing Gretap requires root")
	}
	if _, err := exec.LookPath("ip"); err != nil {
		return fmt.Errorf("install iproute2 (ip) before installing Gretap")
	}
	if _, err := InstalledVersion(); err == nil {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://raw.githubusercontent.com/"+Repository+"/"+commit+"/"+scriptName, nil)
	if err != nil {
		return err
	}
	res, err := assetfetch.Do(client, req, maxSource)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return fmt.Errorf("Gretap download returned HTTP %d", res.StatusCode)
	}
	data, err := checkedSource(res.Body, scriptDigest)
	res.Body.Close()
	if err != nil {
		return fmt.Errorf("verify Gretap: %w", err)
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		return err
	}
	return app.WriteFileAtomic(filepath.Join(directory, scriptName), data, 0755)
}

type Endpoint struct {
	Local, Remote, Interface string
	Key                      uint32
}

// Create provisions a GRETAP interface using the verified Gretap core script's
// kernel provisioning commands (`modprobe gre`, `modprobe ip_gre`, and
// `ip link add <iface> type gretap local <local> remote <remote> ttl 255`),
// appending the optional GRE key when configured.
func (e Endpoint) Create() (string, error) {
	script, err := source()
	if err != nil {
		return "", fmt.Errorf("load Gretap core: %w", err)
	}
	if !bytes.Contains(script, []byte("ip link add $iface type gretap local $local_ip remote $remote_ip ttl 255")) {
		return "", fmt.Errorf("Gretap core is missing the expected gretap provisioning command")
	}
	for _, module := range []string{"gre", "ip_gre"} {
		_ = exec.Command("modprobe", module).Run()
	}
	args := []string{"link", "add", e.Interface, "type", "gretap",
		"local", e.Local, "remote", e.Remote, "ttl", "255"}
	if e.Key != 0 {
		args = append(args, "key", strconv.FormatUint(uint64(e.Key), 10))
	}
	out, err := exec.Command("ip", args...).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out)), err
	}
	return "", nil
}
