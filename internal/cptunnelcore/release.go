package cptunnelcore

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/assetfetch"
	"github.com/backpack/backpack/internal/xraycore"
)

const (
	Label      = "CP-Tunnel"
	Repository = "Alfred-1313/CP-Tunnel"
	dir        = "/usr/local/lib/backpack/helpers/cp-tunnel"
	releaseURL = "https://github.com/" + Repository + "/releases"
	maxAsset   = 48 << 20
)

var (
	tagPattern = regexp.MustCompile(`^v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)
	installMu  sync.Mutex
	client     = &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) <= 5 && r.URL.Scheme == "https" && r.URL.User == nil {
			switch r.URL.Host {
			case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
		}
		return errors.New("unexpected redirect for CP-Tunnel release")
	}}
)

type Release struct {
	Installed, Latest, Asset string
}

func Supported() bool {
	return runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")
}

func assetForArch(arch string) (string, error) {
	switch arch {
	case "amd64":
		return "cptunnel-linux-amd64", nil
	case "arm64":
		return "cptunnel-linux-arm64", nil
	default:
		return "", fmt.Errorf("CP-Tunnel requires Linux amd64 or arm64 (got %s)", arch)
	}
}

func UpdateCommand(tag string) string {
	if !tagPattern.MatchString(tag) {
		return ""
	}
	return "sudo backpack cptunnel update " + tag
}

func request(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	return assetfetch.Do(client, req, maxAsset)
}

func CheckUpdate(ctx context.Context) (Release, error) {
	if !Supported() {
		return Release{}, errors.New("CP-Tunnel requires Linux amd64 or arm64")
	}
	asset, err := assetForArch(runtime.GOARCH)
	if err != nil {
		return Release{}, err
	}
	res, err := request(ctx, releaseURL+"/latest")
	if err != nil {
		return Release{}, err
	}
	defer res.Body.Close()
	tag, ok := strings.CutPrefix(res.Request.URL.Path, "/"+Repository+"/releases/tag/")
	if res.StatusCode != http.StatusOK || res.Request.URL.Host != "github.com" || !ok || !tagPattern.MatchString(tag) {
		return Release{}, fmt.Errorf("could not find a stable CP-Tunnel release in %s", Repository)
	}
	installed, _ := InstalledVersion()
	return Release{installed, tag, asset}, nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(body)) > limit {
		return nil, errors.New("CP-Tunnel release asset exceeds its size limit")
	}
	return body, err
}

func download(ctx context.Context, tag, name string, limit int64) ([]byte, error) {
	url := releaseURL + "/download/" + tag + "/" + name
	res, err := request(ctx, url)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == 618 || res.StatusCode == http.StatusForbidden {
		res.Body.Close()
		res, err = request(ctx, fmt.Sprintf("%s?backpack=%d", url, time.Now().UnixNano()))
		if err != nil {
			return nil, err
		}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CP-Tunnel %s returned HTTP %d for %s", tag, res.StatusCode, name)
	}
	return readLimited(res.Body, limit)
}

func readFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimited(f, limit)
}

func digests(tag string, sums, sig []byte, asset string) (map[string]string, error) {
	key, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("invalid BackPack release key")
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(key, app.ReleaseSignedMessage("cptunnel/"+tag, sums), signature) {
		return nil, errors.New("invalid CP-Tunnel release signature")
	}
	result := make(map[string]string)
	for line := range strings.SplitSeq(strings.TrimSpace(string(sums)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || result[fields[1]] != "" {
			return nil, errors.New("invalid CP-Tunnel checksum manifest")
		}
		hash, err := hex.DecodeString(fields[0])
		if err != nil || len(hash) != sha256.Size {
			return nil, errors.New("invalid CP-Tunnel asset checksum")
		}
		result[fields[1]] = hex.EncodeToString(hash)
	}
	if asset != "" && result[asset] == "" {
		return nil, fmt.Errorf("CP-Tunnel release is missing %s", asset)
	}
	return result, nil
}

func checkBytes(arch, name string, data []byte, want string) error {
	if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		return fmt.Errorf("CP-Tunnel checksum mismatch for %s", name)
	}
	if len(data) < 64 || string(data[:6]) != "\x7fELF\x02\x01" {
		return errors.New("CP-Tunnel binary is not a 64-bit Linux ELF executable")
	}
	switch arch {
	case "amd64":
		if data[18] != 62 || data[19] != 0 {
			return errors.New("CP-Tunnel binary is not a Linux amd64 executable")
		}
	case "arm64":
		if data[18] != 183 || data[19] != 0 {
			return errors.New("CP-Tunnel binary is not a Linux arm64 executable")
		}
	}
	return nil
}

func versionDir(tag string) string {
	return filepath.Join(dir, "release-"+tag+"-"+runtime.GOARCH)
}

func verifyInstalled(tag string) error {
	asset, err := assetForArch(runtime.GOARCH)
	if err != nil {
		return err
	}
	root := versionDir(tag)
	sums, err := readFile(filepath.Join(root, "SHA256SUMS"), 16<<10)
	if err != nil {
		return err
	}
	sig, err := readFile(filepath.Join(root, "SHA256SUMS.sig"), 1024)
	if err != nil {
		return err
	}
	expected, err := digests(tag, sums, sig, asset)
	if err != nil {
		return err
	}
	path := filepath.Join(root, asset)
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Mode().Perm()&0111 == 0 {
		return fmt.Errorf("CP-Tunnel binary %s is not a protected executable", asset)
	}
	body, err := readFile(path, maxAsset)
	if err != nil {
		return err
	}
	return checkBytes(runtime.GOARCH, asset, body, expected[asset])
}

func InstalledVersion() (string, error) {
	if !Supported() {
		return "", errors.New("CP-Tunnel requires Linux amd64 or arm64")
	}
	raw, err := readFile(filepath.Join(dir, "version"), 64)
	if err != nil {
		return "", err
	}
	tag := strings.TrimSpace(string(raw))
	if !tagPattern.MatchString(tag) {
		return "", errors.New("invalid installed CP-Tunnel version")
	}
	if err := verifyInstalled(tag); err != nil {
		return "", err
	}
	return tag, nil
}

func BinaryStatus() error { _, err := InstalledVersion(); return err }

func BinaryPath() (string, error) {
	tag, err := InstalledVersion()
	if err != nil {
		return "", err
	}
	asset, err := assetForArch(runtime.GOARCH)
	if err != nil {
		return "", err
	}
	return filepath.Join(versionDir(tag), asset), nil
}

// ResolveXray locates BackPack's managed Xray binary, falling back to an
// existing system xray executable if present.
func ResolveXray() string {
	managed := xraycore.Resolve(xraycore.DefaultPath())
	if st, err := os.Stat(managed); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 {
		return managed
	}
	if sys, err := exec.LookPath("xray"); err == nil && sys != "" {
		return sys
	}
	return ""
}

func ensureXray(ctx context.Context) error {
	if ResolveXray() != "" {
		return nil
	}
	if !xraycore.UpdatesSupported() {
		return errors.New("CP-Tunnel requires Xray on Linux amd64 or arm64")
	}
	return xraycore.InstallLatest(ctx, func(string) {})
}

func Ensure(ctx context.Context) error {
	if !Supported() {
		return errors.New("CP-Tunnel requires Linux amd64 or arm64")
	}
	if err := BinaryStatus(); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := InstallUpdate(ctx, ""); err != nil {
			return err
		}
	}
	return ensureXray(ctx)
}

func InstallUpdate(ctx context.Context, tag string) error {
	if !Supported() {
		return errors.New("CP-Tunnel requires Linux amd64 or arm64")
	}
	asset, err := assetForArch(runtime.GOARCH)
	if err != nil {
		return err
	}
	if tag == "" {
		info, err := CheckUpdate(ctx)
		if err != nil {
			return err
		}
		tag = info.Latest
	}
	if !tagPattern.MatchString(tag) {
		return errors.New("invalid CP-Tunnel release version")
	}
	installMu.Lock()
	defer installMu.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	sums, err := download(ctx, tag, "SHA256SUMS", 16<<10)
	if err != nil {
		return err
	}
	sig, err := download(ctx, tag, "SHA256SUMS.sig", 1024)
	if err != nil {
		return err
	}
	expected, err := digests(tag, sums, sig, asset)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.Chmod(stage, 0o755); err != nil {
		return err
	}
	body, err := download(ctx, tag, asset, maxAsset)
	if err != nil {
		return err
	}
	if err := checkBytes(runtime.GOARCH, asset, body, expected[asset]); err != nil {
		return err
	}
	for _, file := range []struct {
		name string
		data []byte
		mode os.FileMode
	}{
		{asset, body, 0o755},
		{"SHA256SUMS", sums, 0o644},
		{"SHA256SUMS.sig", sig, 0o644},
	} {
		if err := os.WriteFile(filepath.Join(stage, file.name), file.data, file.mode); err != nil {
			return err
		}
	}
	target := versionDir(tag)
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	if err := os.Rename(stage, target); err != nil {
		return err
	}
	if err := verifyInstalled(tag); err != nil {
		_ = os.RemoveAll(target)
		return err
	}
	return app.WriteFileAtomic(filepath.Join(dir, "version"), []byte(tag+"\n"), 0o644)
}
