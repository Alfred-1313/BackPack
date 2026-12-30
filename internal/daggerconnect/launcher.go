package daggerconnect

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/assetfetch"
	"github.com/backpack/backpack/internal/peerprobe"
	"github.com/backpack/backpack/internal/utils/subproc"
)

const maxLicenseLogPending = 16 * 1024

type licenseRedactor struct {
	out     io.Writer
	secret  []byte
	pending []byte
}

func (r *licenseRedactor) Write(p []byte) (int, error) {
	r.pending = append(r.pending, p...)
	if i := bytes.LastIndexByte(r.pending, '\n'); i >= 0 {
		if _, err := r.out.Write(r.redact(r.pending[:i+1])); err != nil {
			return 0, err
		}
		r.pending = append(r.pending[:0], r.pending[i+1:]...)
		if len(r.pending) == 0 && cap(r.pending) > maxLicenseLogPending {
			r.pending = nil
		}
		return len(p), nil
	}
	if len(r.pending) > maxLicenseLogPending {
		keep := min(len(r.secret), len(r.pending))
		flush := len(r.pending) - keep
		if flush > 0 {
			if _, err := r.out.Write(r.redact(r.pending[:flush])); err != nil {
				return 0, err
			}
			r.pending = append(r.pending[:0], r.pending[flush:]...)
		}
	}
	return len(p), nil
}

func (r *licenseRedactor) Flush() {
	if len(r.pending) == 0 {
		return
	}
	_, _ = r.out.Write(r.redact(r.pending))
	r.pending = nil
}

func (r *licenseRedactor) redact(b []byte) []byte {
	if len(r.secret) == 0 {
		return b
	}
	return bytes.ReplaceAll(b, r.secret, []byte("[redacted]"))
}

const (
	FreeVersion        = "v4.3.1-free"
	FreeSHA256         = "63100d0c2e168f447c1478b08544dfb145c0c2a6bc84318ed2862c7e4131b25e"
	FreeCorePath       = freeRoot + "/" + FreeVersion + "-linux-amd64/DaggerConnect"
	LauncherVersion    = "v1.4.1"
	LauncherReleaseTag = "launcher-" + LauncherVersion
	launcher           = "/usr/local/lib/backpack/helpers/daggerconnect/" + LauncherVersion + "/DaggerLauncher"
)

func FreeStatus() error {
	_, err := freeBinary()
	return err
}

func freeBinary() (string, error) {
	if !ForkUpdatesSupported() {
		return "", fmt.Errorf("DaggerConnect Free requires Linux amd64")
	}
	if path, _ := activeFreeCore(); path != "" {
		return path, nil
	}
	return FreeCorePath, checkLauncher(FreeCorePath, launcherRelease{"DaggerConnect", FreeSHA256, 20915126})
}

func NewFreeKey() (string, error) {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(key[:]), nil
}

func EnsureCore(ctx context.Context, free bool) error {
	if !free {
		return Ensure(ctx)
	}
	if err := FreeStatus(); err != nil {
		return fmt.Errorf("DaggerConnect Free core unavailable: %w", err)
	}
	return nil
}

type launcherRelease struct {
	asset, digest string
	size          int64
}

var launcherReleases = map[string]launcherRelease{
	"amd64": {"DaggerLauncher", "0de6ce630b92f06cdb7046561bf328b99d621a4e25cccc014e0552a3139ae929", 7245948},
	"arm64": {"DaggerLauncher-arm64", "e02c7b7422d46ec66423c1f75b5be64c890aac417682a03be256d97782edbeaa", 6684796},
}

func launcherDownloadURL(asset string) string {
	return releaseURL + "/download/" + LauncherReleaseTag + "/" + asset
}

// LauncherStatus verifies the pinned executable without running or downloading it.
func LauncherStatus() error {
	release, ok := launcherReleases[runtime.GOARCH]
	if runtime.GOOS != "linux" || !ok {
		return fmt.Errorf("DaggerLauncher requires Linux amd64 or arm64")
	}
	return checkLauncher(launcher, release)
}

func checkLauncher(path string, release launcherRelease) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 || st.Size() != release.size {
		return fmt.Errorf("unexpected %s file", release.asset)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, f); err != nil {
		return err
	}
	if fmt.Sprintf("%x", digest.Sum(nil)) != release.digest {
		return fmt.Errorf("%s checksum mismatch", release.asset)
	}
	return nil
}

func Ensure(ctx context.Context) error {
	release, ok := launcherReleases[runtime.GOARCH]
	if runtime.GOOS != "linux" || !ok {
		return fmt.Errorf("DaggerLauncher requires Linux amd64 or arm64")
	}
	return ensureLauncherTo(ctx, launcher, release)
}

func ensureLauncherTo(ctx context.Context, target string, release launcherRelease) error {
	if err := checkLauncher(target, release); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, launcherDownloadURL(release.asset), nil)
	if err != nil {
		return err
	}
	res, err := assetfetch.Do(releaseClient, req, release.size+1)
	if err != nil {
		return fmt.Errorf("download DaggerLauncher from %s: %w", Repository, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download DaggerLauncher from %s: HTTP %d", Repository, res.StatusCode)
	}
	f, err := os.CreateTemp(dir, ".launcher-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := io.Copy(f, io.LimitReader(res.Body, release.size+1)); err != nil {
		return err
	}
	if err := f.Chmod(0755); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := checkLauncher(f.Name(), release); err != nil {
		return err
	}
	return os.Rename(f.Name(), target)
}

func Run(ctx context.Context, name string, c config.DaggerConfig) error {
	body, err := Build(name, c)
	if err != nil {
		return err
	}
	binary := launcher
	if c.Free {
		binary, err = freeBinary()
	} else {
		err = Ensure(ctx)
	}
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "backpack-dagger-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(body); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	releaseGuard, err := restrictPeer(ctx, name, c)
	if err != nil {
		return err
	}
	defer releaseGuard()
	cmd := exec.Command(binary, "-c", f.Name())
	cmd.Env = os.Environ()
	if c.Free {
		cmd = coreCommand(context.Background(), binary, "-c", f.Name())
	}
	env := cmd.Env
	if c.Flavor == "tun" {
		firewall, cleanup, err := firewallEnvironment()
		if err != nil {
			return err
		}
		defer cleanup()
		env = append(env, firewall...)
	}
	cmd.Env = env
	cmd.WaitDelay = 5 * time.Second
	if c.Free {
		version := FreeVersion
		if tag, ok := strings.CutPrefix(filepath.Base(filepath.Dir(binary)), "release-amd64-"); ok {
			version = tag
		}
		cmd.Env = append(env, "DC_CHANNEL=offline", "DC_VERSION="+strings.TrimSuffix(version, "-free"),
			"DC_SERVER_PUBLIC_IP="+c.IranIP)
	} else {
		cmd.Env = append(env, "DC_CHANNEL=release", "DC_VERSION="+CoreVersion,
			"DC_SERVER_PUBLIC_IP="+c.IranIP)
	}
	if c.Role == "client" && c.SetupProbePort != 0 && c.Flavor != "tun" {
		stopProbe, err := peerprobe.Serve(c.SetupProbePort, c.SetupProbeKey)
		if err != nil {
			return err
		}
		defer stopProbe()
	}
	redactor := &licenseRedactor{out: os.Stderr, secret: []byte(c.License)}
	cmd.Stdout, cmd.Stderr = redactor, redactor
	if c.Flavor == "tun" {
		if _, err := net.InterfaceByName(TUNInterface(name)); err != nil {
			defer func() {
				if err := CleanupTUN(name, c); err != nil {
					fmt.Fprintln(os.Stderr, err)
				}
			}()
		}
	}
	err = subproc.Run(ctx, cmd, 5*time.Second)
	redactor.Flush()
	if ctx.Err() != nil {
		return nil
	}
	return err
}
