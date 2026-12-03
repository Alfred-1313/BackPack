package wattunnelcore

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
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
)

const (
	Label      = "WatTunnel"
	Repository = "Alfred-1313/WatTunnel"
	dir        = "/usr/local/lib/backpack/helpers/wattunnel"
	engine     = "wattun-linux-amd64"
	releaseURL = "https://github.com/" + Repository + "/releases"
	maxAsset   = 32 << 20
)

// Signing key embedded in WatTunnel v4.1.1's official installer.
const releasePublicKey = `-----BEGIN PUBLIC KEY-----
MIIBojANBgkqhkiG9w0BAQEFAAOCAY8AMIIBigKCAYEA0j+yK26CzKRD+am5rQZJ
v8zChkZ5HuwQ4uBtj2mKfFRG8mrj7XN3iW60QEj7Le/fAYtk4hHvqsxb6Xhxw303
+rFCBxKr+mwc3GOB/zVh/fzNqN2pXzKCT+mSKiaDfwUmCizKFNUUCCnhNVpEx9hl
A4B4n5iBgxW0G/ks4hOujx6teaKUN44+cZNgPshPSQ5KdiqQBi0rFCiSAKBCh1vL
j07u5S/mvU8L8u9M6sUzST0mXcGw9WKQmAiIOCqAwLiyV1RtDodgaCIxLPJ93Qo/
uK4DzYX3Ker8lW6MRKXgX3fAVXoyj/ZaE3oh1ZibVefAy6w7qB74JvQPv4nFvS/Y
VJXpxiHiqE/YMdHbS9eCQnqjHVKmGWvBVPo/IlUiJFbl8nIEFZVij32Cp8A4awO2
IORyD7iC8bA7AZHruzVfiUtrYA5XhBTRJplqws8kM0Ig4sLrws0HPOY4xOBRtSVh
vgY6Qw/EWglth/K24PEC8AiuJYIRRkn/Kq+SBIRu8qVrAgMBAAE=
-----END PUBLIC KEY-----
`

var (
	tagPattern = regexp.MustCompile(`^v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)
	installMu  sync.Mutex
	assets     = [...]string{engine}
	client     = &http.Client{Timeout: 40 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) <= 5 && r.URL.Scheme == "https" && r.URL.User == nil {
			switch r.URL.Host {
			case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
		}
		return errors.New("unexpected redirect for WatTunnel release")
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
	return "sudo backpack wattunnel update " + tag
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
		return Release{}, errors.New("WatTunnel requires Linux amd64")
	}
	res, err := request(ctx, releaseURL+"/latest")
	if err != nil {
		return Release{}, err
	}
	defer res.Body.Close()
	tag, ok := strings.CutPrefix(res.Request.URL.Path, "/"+Repository+"/releases/tag/")
	if res.StatusCode != http.StatusOK || res.Request.URL.Host != "github.com" || !ok || !tagPattern.MatchString(tag) {
		return Release{}, fmt.Errorf("could not find a stable WatTunnel release in %s", Repository)
	}
	installed, _ := InstalledVersion()
	return Release{installed, tag, engine}, nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(body)) > limit {
		return nil, errors.New("WatTunnel release asset exceeds its size limit")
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
		return nil, fmt.Errorf("WatTunnel %s returned HTTP %d for %s", tag, res.StatusCode, name)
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

func digests(sums, sig []byte) (map[string]string, error) {
	block, _ := pem.Decode([]byte(releasePublicKey))
	if block == nil {
		return nil, errors.New("invalid WatTunnel release key")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := parsed.(*rsa.PublicKey)
	if err != nil || !ok {
		return nil, errors.New("invalid WatTunnel release key")
	}
	check := sha256.Sum256(sums)
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, check[:], sig); err != nil {
		return nil, errors.New("invalid WatTunnel release signature")
	}
	result := make(map[string]string)
	for line := range strings.SplitSeq(strings.TrimSpace(string(sums)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || result[fields[1]] != "" {
			return nil, errors.New("invalid WatTunnel checksum manifest")
		}
		hash, err := hex.DecodeString(fields[0])
		if err != nil || len(hash) != sha256.Size {
			return nil, errors.New("invalid WatTunnel asset checksum")
		}
		result[fields[1]] = hex.EncodeToString(hash)
	}
	for _, name := range assets {
		if result[name] == "" {
			return nil, fmt.Errorf("WatTunnel release is missing %s", name)
		}
	}
	return result, nil
}

func checkBytes(name string, data []byte, want string) error {
	if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		return fmt.Errorf("WatTunnel checksum mismatch for %s", name)
	}
	if name == engine && (len(data) < 64 || string(data[:6]) != "\x7fELF\x02\x01" || data[18] != 62 || data[19] != 0) {
		return errors.New("WatTunnel engine is not a Linux amd64 binary")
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
	expected, err := digests(sums, sig)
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
			return fmt.Errorf("WatTunnel asset %s is not a protected executable", name)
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
		return "", errors.New("WatTunnel requires Linux amd64")
	}
	current, err := readFile(filepath.Join(dir, "active-amd64"), 64)
	if err != nil {
		return "", err
	}
	tag := strings.TrimSpace(string(current))
	if !tagPattern.MatchString(tag) {
		return "", errors.New("invalid installed WatTunnel tag")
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
		return errors.New("WatTunnel installation requires root on Linux amd64")
	}
	if !tagPattern.MatchString(tag) {
		return errors.New("invalid WatTunnel release tag")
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
	expected, err := digests(sums, sig)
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
	versionCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	version, err := exec.CommandContext(versionCtx, filepath.Join(stage, engine), "-version").Output()
	if err != nil || strings.TrimSpace(string(version)) != "wattun "+strings.TrimPrefix(tag, "v") {
		return errors.New("WatTunnel binary version does not match the requested release")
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
			return fmt.Errorf("activate WatTunnel %s: %w", tag, err)
		}
	}
	return app.WriteFileAtomic(filepath.Join(dir, "active-amd64"), []byte(tag+"\n"), 0644)
}
