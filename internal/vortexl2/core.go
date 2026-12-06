// Package vortexl2 installs and runs the upstream VortexL2 L2TPv3 module.
package vortexl2

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/assetfetch"
)

const (
	Label          = "VortexL2"
	Repository     = "Alfred-1313/VortexL2"
	Version        = "v4.0.0"
	commit         = "78f2a4878b87e86e8e64f4f4c132d457cadf1142"
	moduleDigest   = "d73d9f57bdfd53d32e9597dc844f3b8f048fc0ec98f26f9a786ca20a868079c6"
	licenseDigest  = "025eaf411c21b034c6b1975b88d910774cb1e18c9d8a332dbc11582101c5a76b"
	module         = "vortexl2/tunnel.py"
	directory      = "/usr/local/lib/backpack/helpers/vortexl2/" + Version
	InstallTimeout = 45 * time.Second
	maxSource      = 64 << 10
)

//go:embed setup.py
var setup string

func Supported() bool { return runtime.GOOS == "linux" }

func UpdateCommand(tag string) string {
	if tag != Version {
		return ""
	}
	return "sudo backpack vortexl2 update " + tag
}

func source() ([]byte, error) {
	f, err := os.Open(filepath.Join(directory, "tunnel.py"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return checkedSource(f, moduleDigest)
}

func checkedSource(r io.Reader, want string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxSource+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSource || fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		return nil, fmt.Errorf("VortexL2 source checksum does not match %s", Version)
	}
	return data, nil
}

func InstalledVersion() (string, error) {
	if _, err := source(); err != nil {
		return "", err
	}
	if _, err := exec.LookPath("python3"); err != nil {
		return "", fmt.Errorf("VortexL2 needs Python 3")
	}
	return Version, nil
}

func Require() error {
	if _, err := InstalledVersion(); err != nil {
		return fmt.Errorf("VortexL2 is unavailable: install the verified core with sudo backpack vortexl2 install (requires Python 3): %w", err)
	}
	return nil
}

var client = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

func InstallUpdate(ctx context.Context, tag string) error {
	if !Supported() || tag != Version {
		return fmt.Errorf("the verified VortexL2 release is %s for Linux", Version)
	}
	if os.Geteuid() != 0 {
		return fmt.Errorf("installing VortexL2 requires root")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		return fmt.Errorf("install Python 3 before installing VortexL2")
	}
	if _, err := InstalledVersion(); err == nil {
		return nil
	}
	for _, file := range []struct{ path, name, digest string }{
		{"LICENSE", "LICENSE", licenseDigest},
		{module, "tunnel.py", moduleDigest},
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://raw.githubusercontent.com/"+Repository+"/"+commit+"/"+file.path, nil)
		if err != nil {
			return err
		}
		res, err := assetfetch.Do(client, req, maxSource)
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return fmt.Errorf("VortexL2 %s download returned HTTP %d", file.name, res.StatusCode)
		}
		data, err := checkedSource(res.Body, file.digest)
		res.Body.Close()
		if err != nil {
			return fmt.Errorf("verify VortexL2 %s: %w", file.name, err)
		}
		if err := os.MkdirAll(directory, 0755); err != nil {
			return err
		}
		if err := app.WriteFileAtomic(filepath.Join(directory, file.name), data, 0644); err != nil {
			return err
		}
	}
	return nil
}

type Endpoint struct {
	Local, Remote, Interface                         string
	TunnelID, PeerTunnelID, SessionID, PeerSessionID uint32
}

// Create provisions one object using verified upstream source. The caller
// owns the created tunnel and must clean it up if the next setup step fails.
func (e Endpoint) Create(object string) error {
	if object != "tunnel" && object != "session" {
		return fmt.Errorf("unknown VortexL2 object")
	}
	code, err := source()
	if err != nil {
		return fmt.Errorf("load VortexL2: %w", err)
	}
	input, err := json.Marshal(struct {
		Endpoint
		Object, Source string
	}{Endpoint: e, Object: object, Source: string(code)})
	if err != nil {
		return err
	}
	cmd := exec.Command("python3", "-I", "-B", "-c", setup)
	cmd.Stdin = strings.NewReader(string(input))
	if out, err := cmd.CombinedOutput(); err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("VortexL2 %s: %s", object, msg)
		}
		return fmt.Errorf("VortexL2 %s: %w", object, err)
	}
	return nil
}
