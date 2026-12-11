package daggerconnect

import (
	"bufio"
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
	"syscall"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/peerprobe"
)

const (
	FreeVersion     = "v4.3.1-free"
	FreeSHA256      = "63100d0c2e168f447c1478b08544dfb145c0c2a6bc84318ed2862c7e4131b25e"
	FreeCorePath    = freeRoot + "/" + FreeVersion + "-linux-amd64/DaggerConnect"
	LauncherVersion = "v1.4.1"
	launcher        = "/usr/local/lib/backpack/helpers/daggerconnect/" + LauncherVersion + "/DaggerLauncher"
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
	"arm64": {"DaggerLauncher-arm64", "81d41e64a5979e13158bf2fa78229d181e1616f869c72d87bf318675dff21eea", 6684796},
}

// LauncherStatus verifies the pinned executable without running or downloading it.
func LauncherStatus() error {
	release, ok := launcherReleases[runtime.GOARCH]
	if runtime.GOOS != "linux" || !ok {
		return fmt.Errorf("official DaggerLauncher requires Linux amd64 or arm64")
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
	if err := LauncherStatus(); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	release := launcherReleases[runtime.GOARCH]
	dir := filepath.Dir(launcher)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	url := "https://github.com/itsFLoKi/daggerConnect/releases/download/" + LauncherVersion + "/" + release.asset
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("download official DaggerLauncher: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download official DaggerLauncher: HTTP %d", res.StatusCode)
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
	return os.Rename(f.Name(), launcher)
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
	cmd := exec.CommandContext(ctx, binary, "-c", f.Name())
	cmd.Env = os.Environ()
	if c.Free {
		cmd = coreCommand(ctx, binary, "-c", f.Name())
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
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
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
	rd, wr := io.Pipe()
	defer rd.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		reader := bufio.NewReader(rd)
		for {
			line, err := reader.ReadString('\n')
			if line != "" {
				fmt.Fprint(os.Stderr, strings.ReplaceAll(line, c.License, "[redacted]"))
			}
			if err != nil {
				return
			}
		}
	}()
	cmd.Stdout, cmd.Stderr = wr, wr
	if c.Flavor == "tun" {
		if _, err := net.InterfaceByName(TUNInterface(name)); err != nil {
			defer func() {
				if err := CleanupTUN(name, c); err != nil {
					fmt.Fprintln(os.Stderr, err)
				}
			}()
		}
	}
	err = cmd.Run()
	_ = wr.Close()
	<-done
	if ctx.Err() != nil {
		return nil
	}
	return err
}
