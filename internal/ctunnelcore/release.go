package ctunnelcore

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
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/assetfetch"
)

const (
	Label      = "C-Tunnel"
	Repository = "Alfred-1313/C-Tunnel"
	dir        = "/usr/local/lib/backpack/helpers/ctunnel"
	engine     = "ctunnel-engine-linux-amd64"
	kernel     = "ctunnel-kernel.sh"
	releaseURL = "https://github.com/" + Repository + "/releases"
	maxAsset   = 32 << 20
)

var (
	tagPattern = regexp.MustCompile(`^v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)
	installMu  sync.Mutex
	assets     = [...]string{engine, kernel}
	client     = &http.Client{Timeout: 40 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) <= 5 && r.URL.Scheme == "https" && r.URL.User == nil {
			switch r.URL.Host {
			case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
		}
		return errors.New("unexpected redirect for C-Tunnel release")
	}}
)

type Release struct {
	Installed, Latest, Asset string
}

func Supported() bool { return runtime.GOOS == "linux" && runtime.GOARCH == "amd64" }

func UpdateCommand(tag string) string {
	if !tagPattern.MatchString(tag) {
		return ""
	}
	return "sudo backpack ctunnel update " + tag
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
		return Release{}, errors.New("C-Tunnel requires Linux amd64")
	}
	res, err := request(ctx, releaseURL+"/latest")
	if err != nil {
		return Release{}, err
	}
	defer res.Body.Close()
	tag, ok := strings.CutPrefix(res.Request.URL.Path, "/"+Repository+"/releases/tag/")
	if res.StatusCode != http.StatusOK || res.Request.URL.Host != "github.com" || !ok || !tagPattern.MatchString(tag) {
		return Release{}, fmt.Errorf("could not find a stable C-Tunnel release in %s", Repository)
	}
	installed, _ := InstalledVersion()
	return Release{installed, tag, engine + " and " + kernel}, nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(body)) > limit {
		return nil, errors.New("C-Tunnel release asset exceeds its size limit")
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
		return nil, fmt.Errorf("C-Tunnel %s returned HTTP %d for %s", tag, res.StatusCode, name)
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

func digests(tag string, sums, sig []byte) (map[string]string, error) {
	key, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("invalid BackPack release key")
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(key, app.ReleaseSignedMessage("ctunnel/"+tag, sums), signature) {
		return nil, errors.New("invalid C-Tunnel release signature")
	}
	result := make(map[string]string)
	for line := range strings.SplitSeq(strings.TrimSpace(string(sums)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || result[fields[1]] != "" {
			return nil, errors.New("invalid C-Tunnel checksum manifest")
		}
		hash, err := hex.DecodeString(fields[0])
		if err != nil || len(hash) != sha256.Size {
			return nil, errors.New("invalid C-Tunnel asset checksum")
		}
		result[fields[1]] = hex.EncodeToString(hash)
	}
	for _, name := range assets {
		if result[name] == "" {
			return nil, fmt.Errorf("C-Tunnel release is missing %s", name)
		}
	}
	return result, nil
}

func checkBytes(name string, data []byte, want string) error {
	if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		return fmt.Errorf("C-Tunnel checksum mismatch for %s", name)
	}
	if name == engine && (len(data) < 64 || string(data[:6]) != "\x7fELF\x02\x01" || data[18] != 62 || data[19] != 0) {
		return errors.New("C-Tunnel engine is not a Linux amd64 binary")
	}
	return nil
}

func versionDir(tag string) string { return filepath.Join(dir, "release-"+tag+"-amd64") }

func verifyInstalled(tag string) error {
	root := versionDir(tag)
	sums, err := readFile(filepath.Join(root, "SHA256SUMS"), 16<<10)
	if err != nil {
		return err
	}
	sig, err := readFile(filepath.Join(root, "SHA256SUMS.sig"), 1024)
	if err != nil {
		return err
	}
	expected, err := digests(tag, sums, sig)
	if err != nil {
		return err
	}
	for _, name := range assets {
		path := filepath.Join(root, name)
		st, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Mode().Perm()&0111 == 0 {
			return fmt.Errorf("C-Tunnel asset %s is not a protected executable", name)
		}
		body, err := readFile(path, maxAsset)
		if err != nil {
			return err
		}
		if err := checkBytes(name, body, expected[name]); err != nil {
			return err
		}
	}
	return nil
}

func InstalledVersion() (string, error) {
	if !Supported() {
		return "", errors.New("C-Tunnel requires Linux amd64")
	}
	current, err := readFile(filepath.Join(dir, "active-amd64"), 64)
	if err != nil {
		return "", err
	}
	tag := strings.TrimSpace(string(current))
	if !tagPattern.MatchString(tag) {
		return "", errors.New("invalid installed C-Tunnel tag")
	}
	if err := verifyInstalled(tag); err != nil {
		return "", err
	}
	return tag, nil
}

func Ensure(ctx context.Context) error {
	if _, err := InstalledVersion(); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	release, err := CheckUpdate(ctx)
	if err != nil {
		return err
	}
	return InstallUpdate(ctx, release.Latest)
}

func InstallUpdate(ctx context.Context, tag string) error {
	if !Supported() || os.Geteuid() != 0 {
		return errors.New("C-Tunnel installation requires root on Linux amd64")
	}
	if !tagPattern.MatchString(tag) {
		return errors.New("invalid C-Tunnel release tag")
	}
	installMu.Lock()
	defer installMu.Unlock()
	if current, _ := InstalledVersion(); current == tag {
		return nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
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
	expected, err := digests(tag, sums, sig)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, name := range assets {
		body, err := download(ctx, tag, name, maxAsset)
		if err != nil {
			return err
		}
		if err := checkBytes(name, body, expected[name]); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stage, name), body, 0755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(stage, "SHA256SUMS"), sums, 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "SHA256SUMS.sig"), sig, 0644); err != nil {
		return err
	}
	if err := os.Chmod(stage, 0755); err != nil {
		return err
	}
	if err := os.Rename(stage, versionDir(tag)); err != nil {
		old, readErr := readFile(filepath.Join(versionDir(tag), "SHA256SUMS"), 16<<10)
		if readErr != nil || string(old) != string(sums) || verifyInstalled(tag) != nil {
			return fmt.Errorf("activate C-Tunnel %s: %w", tag, err)
		}
	}
	return app.WriteFileAtomic(filepath.Join(dir, "active-amd64"), []byte(tag+"\n"), 0644)
}
