package udppadder

import (
	"context"
	"crypto/ed25519"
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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/assetfetch"
	"github.com/backpack/backpack/internal/app"
)

const Repository = "Alfred-1313/UDP-Padder"
const LegacyVersion = "v1.8"
const repositorySource = "Installed from " + Repository
const releasePath = "/" + Repository + "/releases"
const releaseURL = "https://github.com" + releasePath
const maxBinarySize = 2 << 20

var tagPattern = regexp.MustCompile("^v[0-9]{1,6}\\.[0-9]{1,6}(\\.[0-9]{1,6})?(-[a-z0-9]+(-[a-z0-9]+)*)?$")
var updateMu sync.Mutex
var releaseClient = &http.Client{
	Timeout: 30 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) <= 5 && req.URL.Scheme == "https" && req.URL.User == nil {
			switch req.URL.Host {
			case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
		}
		return errors.New("unexpected redirect from GitHub")
	},
}

type UpdateCheck struct {
	Installed, Latest, Asset string
	NeedsInstall             bool
}

func UpdatesSupported() bool { return runtime.GOOS == "linux" && runtime.GOARCH == "amd64" }

func UpdateCommand(tag string) string {
	if len(tag) <= 63 && tagPattern.MatchString(tag) {
		return "sudo backpack udp-padder update " + tag
	}
	return ""
}

func CheckUpdate(ctx context.Context) (UpdateCheck, error) {
	if !UpdatesSupported() {
		return UpdateCheck{}, errors.New("UDP Padder releases require Linux amd64")
	}
	res, err := requestRelease(ctx, releaseURL+"/latest")
	if err != nil {
		return UpdateCheck{}, err
	}
	defer res.Body.Close()
	u := res.Request.URL
	tag, ok := strings.CutPrefix(u.Path, releasePath+"/tag/")
	if res.StatusCode != http.StatusOK || u.Scheme != "https" || u.Host != "github.com" || !ok || UpdateCommand(tag) == "" {
		return UpdateCheck{}, fmt.Errorf("could not find a release in %s", Repository)
	}
	installed, source, _ := InstalledVersion()
	return UpdateCheck{Installed: installed, Latest: tag, Asset: "udp_padder2 and udp_depadder2", NeedsInstall: source != repositorySource}, nil
}

func requestRelease(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	res, err := assetfetch.Do(releaseClient, req, maxBinarySize)
	if err != nil {
		return nil, fmt.Errorf("could not reach GitHub for UDP Padder: %w", err)
	}
	return res, nil
}

func boundedRead(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("UDP Padder release file exceeds its size limit")
	}
	return data, err
}

func releaseFile(ctx context.Context, tag, name string, limit int64) ([]byte, error) {
	target := releaseURL + "/download/" + tag + "/" + name
	res, err := requestRelease(ctx, target)
	if err != nil {
		return nil, err
	}
	// GitHub/CDN can replay an expired signed asset redirect (HTTP 618 or 403).
	// Refresh that redirect once; the manifest signature and checksums still apply.
	if res.StatusCode == 618 || res.StatusCode == http.StatusForbidden {
		res.Body.Close()
		res, err = requestRelease(ctx, target+"?backpack="+strconv.FormatInt(time.Now().UnixNano(), 10))
		if err != nil {
			return nil, err
		}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("UDP Padder %s returned HTTP %d for %s", tag, res.StatusCode, name)
	}
	return boundedRead(res.Body, limit)
}

func releaseDigests(tag string, sums, signed []byte) (map[string]string, error) {
	key, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("invalid BackPack release verification key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signed)))
	if err != nil || !ed25519.Verify(key, app.ReleaseSignedMessage("udp-padder/"+tag, sums), sig) {
		return nil, errors.New("invalid UDP Padder release signature")
	}
	fields := strings.Fields(string(sums))
	if len(fields) != 2*len(helpers) {
		return nil, errors.New("UDP Padder release must list both executables")
	}
	digests := make(map[string]string, len(helpers))
	for i := 0; i < len(fields); i += 2 {
		hash, err := hex.DecodeString(fields[i])
		if err != nil || len(hash) != 32 {
			return nil, errors.New("invalid UDP Padder release checksum")
		}
		digests[fields[i+1]] = hex.EncodeToString(hash)
	}
	for _, helper := range helpers {
		if digests[helper.name] == "" {
			return nil, fmt.Errorf("UDP Padder release is missing %s", helper.name)
		}
	}
	return digests, nil
}

func InstallUpdate(ctx context.Context, tag string) error {
	if !UpdatesSupported() || os.Geteuid() != 0 {
		return errors.New("UDP Padder updates require root on Linux amd64")
	}
	if UpdateCommand(tag) == "" {
		return errors.New("invalid UDP Padder release tag")
	}
	updateMu.Lock()
	defer updateMu.Unlock()
	if err := EnsureRuntime(ctx); err != nil {
		return err
	}
	if _, current, source, err := installedPair(); err == nil && current == tag && source == repositorySource {
		return nil
	}
	sums, err := releaseFile(ctx, tag, "SHA256SUMS", 16<<10)
	if err != nil {
		return err
	}
	sig, err := releaseFile(ctx, tag, "SHA256SUMS.sig", 1<<10)
	if err != nil {
		return err
	}
	digests, err := releaseDigests(tag, sums, sig)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir, 0755); err != nil {
		return err
	}
	staged, err := os.MkdirTemp(Dir, ".release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	for _, helper := range helpers {
		name := helper.name
		binary, err := releaseFile(ctx, tag, name, maxBinarySize)
		if err != nil {
			return err
		}
		if err := verifyBytes(name, binary, digests[name]); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(staged, name), binary, 0755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(staged, "SHA256SUMS"), sums, 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(staged, "SHA256SUMS.sig"), sig, 0644); err != nil {
		return err
	}
	if err := os.Chmod(staged, 0755); err != nil {
		return err
	}
	final := releaseDir(tag)
	if err := os.Rename(staged, final); err != nil {
		existing, readErr := readFile(filepath.Join(final, "SHA256SUMS"), 16<<10)
		if readErr != nil || string(existing) != string(sums) || verifyRelease(final, tag) != nil {
			return fmt.Errorf("could not activate UDP Padder %s: %w", tag, err)
		}
	}
	return app.WriteFileAtomic(filepath.Join(Dir, "active-amd64"), []byte(tag+"\n"), 0644)
}

func releaseDir(tag string) string { return filepath.Join(Dir, "release-amd64-"+tag) }

func readFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return boundedRead(f, limit)
}

func verifyRelease(dir, tag string) error {
	sums, err := readFile(filepath.Join(dir, "SHA256SUMS"), 16<<10)
	if err != nil {
		return err
	}
	sig, err := readFile(filepath.Join(dir, "SHA256SUMS.sig"), 1<<10)
	if err != nil {
		return err
	}
	digests, err := releaseDigests(tag, sums, sig)
	if err != nil {
		return err
	}
	return verifyPair(dir, digests)
}

func installedPair() (dir, version, source string, err error) {
	if !UpdatesSupported() {
		return "", "", "", errors.New("UDP Padder requires Linux amd64")
	}
	pointer := filepath.Join(Dir, "active-amd64")
	selection, err := readFile(pointer, 64)
	if errors.Is(err, os.ErrNotExist) {
		return Dir, LegacyVersion, "Supplied binaries verified", verifyPair(Dir, nil)
	}
	if err != nil {
		return "", "", "", err
	}
	tag := strings.TrimSpace(string(selection))
	if UpdateCommand(tag) == "" {
		return "", "", "", errors.New("invalid installed UDP Padder release tag")
	}
	dir = releaseDir(tag)
	return dir, tag, repositorySource, verifyRelease(dir, tag)
}

func InstalledVersion() (string, string, error) {
	_, version, source, err := installedPair()
	if err != nil {
		return "", "", err
	}
	return version, source, nil
}

func RepositoryInstalled() bool {
	_, source, err := InstalledVersion()
	return err == nil && source == repositorySource
}
