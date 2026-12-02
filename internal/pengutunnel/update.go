package pengutunnel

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
	"time"

	"github.com/backpack/backpack/internal/assetfetch"
	"github.com/backpack/backpack/internal/app"
)

const Repository = "Alfred-1313/PenguTunnel"
const installedFromRepository = "Installed from " + Repository
const releasePath = "/" + Repository + "/releases"
const releaseURL = "https://github.com" + releasePath
const releaseAsset = "pengutunnel-linux-amd64"
const maxReleaseBinary = 64 << 20

var releaseTag = regexp.MustCompile("^v[0-9]{1,6}\\.[0-9]{1,6}\\.[0-9]{1,6}(-[a-z0-9]+(-[a-z0-9]+)*)?$")
var releaseClient = &http.Client{
	Timeout: 130 * time.Second,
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
	Installed    string
	Latest       string
	Asset        string
	NeedsInstall bool
}

func ForkUpdatesSupported() bool { return runtime.GOOS == "linux" && runtime.GOARCH == "amd64" }

func repositoryVersion() string {
	if !ForkUpdatesSupported() {
		return ""
	}
	_, tag := activeRelease(coreDir, runtime.GOARCH)
	return tag
}

func RepositoryInstalled() bool { return repositoryVersion() != "" }

func UpdateCommand(tag string) string {
	if len(tag) > 63 || !releaseTag.MatchString(tag) {
		return ""
	}
	return "sudo backpack pengutunnel update " + tag
}

func CheckUpdate(ctx context.Context) (UpdateCheck, error) {
	if !ForkUpdatesSupported() {
		return UpdateCheck{}, errors.New("PenguTunnel repository updates require Linux amd64")
	}
	res, err := getRelease(ctx, releaseURL+"/latest")
	if err != nil {
		return UpdateCheck{}, err
	}
	defer res.Body.Close()
	u := res.Request.URL
	tag, ok := strings.CutPrefix(u.Path, releasePath+"/tag/")
	if res.StatusCode != http.StatusOK || u.Scheme != "https" || u.Host != "github.com" || !ok || UpdateCommand(tag) == "" {
		return UpdateCheck{}, fmt.Errorf("could not find a stable release in %s", Repository)
	}
	installed, source, _ := InstalledVersion()
	return UpdateCheck{Installed: installed, Latest: tag, Asset: releaseAsset, NeedsInstall: source != installedFromRepository}, nil
}

func getRelease(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := assetfetch.Do(releaseClient, req, maxReleaseBinary)
	if err != nil {
		return nil, fmt.Errorf("could not reach GitHub for PenguTunnel: %w", err)
	}
	return resp, nil
}

func fetchReleaseFile(ctx context.Context, tag, name string, limit int64) ([]byte, error) {
	res, err := getRelease(ctx, releaseURL+"/download/"+tag+"/"+name)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("PenguTunnel %s returned HTTP %d for %s", tag, res.StatusCode, name)
	}
	return readReleaseFile(res.Body, name, limit)
}

func readReleaseFile(r io.Reader, name string, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("PenguTunnel release file %s exceeds its size limit", name)
	}
	return data, nil
}

func releaseDigest(tag string, sums, signed []byte) (string, error) {
	public, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(public) != ed25519.PublicKeySize {
		return "", errors.New("invalid BackPack release verification key")
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signed)))
	if err != nil || !ed25519.Verify(public, app.ReleaseSignedMessage("pengutunnel/"+tag, sums), signature) {
		return "", errors.New("invalid PenguTunnel release signature")
	}
	fields := strings.Fields(string(sums))
	if len(fields) != 2 || fields[1] != releaseAsset {
		return "", errors.New("PenguTunnel release must list one amd64 executable")
	}
	hash, err := hex.DecodeString(fields[0])
	if err != nil || len(hash) != sha256.Size {
		return "", errors.New("invalid PenguTunnel release checksum")
	}
	return hex.EncodeToString(hash), nil
}

func InstallUpdate(ctx context.Context, tag string) error {
	if !ForkUpdatesSupported() || os.Geteuid() != 0 {
		return errors.New("PenguTunnel repository updates require root on Linux amd64")
	}
	if UpdateCommand(tag) == "" {
		return errors.New("invalid PenguTunnel release tag")
	}
	installMu.Lock()
	defer installMu.Unlock()
	if _, active := activeRelease(coreDir, runtime.GOARCH); active == tag {
		return nil
	}
	return downloadAndActivate(ctx, coreDir, tag)
}

func downloadAndActivate(ctx context.Context, root, tag string) error {
	sums, err := fetchReleaseFile(ctx, tag, "SHA256SUMS", 16<<10)
	if err != nil {
		return err
	}
	sig, err := fetchReleaseFile(ctx, tag, "SHA256SUMS.sig", 1<<10)
	if err != nil {
		return err
	}
	digest, err := releaseDigest(tag, sums, sig)
	if err != nil {
		return err
	}
	body, err := fetchReleaseFile(ctx, tag, releaseAsset, maxReleaseBinary)
	if err != nil {
		return err
	}
	if len(body) < 64 || string(body[:6]) != "\x7fELF\x02\x01" || body[18] != 62 || body[19] != 0 ||
		fmt.Sprintf("%x", sha256.Sum256(body)) != digest {
		return errors.New("PenguTunnel release is not the verified Linux amd64 executable")
	}
	return installVerifiedRelease(root, tag, body, sums, sig, digest)
}

func installVerifiedRelease(root, tag string, body, sums, sig []byte, digest string) error {
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	staged, err := os.MkdirTemp(root, ".release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	for _, file := range []struct {
		name string
		body []byte
		mode os.FileMode
	}{
		{"pengutunnel", body, 0755},
		{"SHA256SUMS", sums, 0644},
		{"SHA256SUMS.sig", sig, 0644},
	} {
		if err := os.WriteFile(filepath.Join(staged, file.name), file.body, file.mode); err != nil {
			return err
		}
	}
	if err := os.Chmod(staged, 0755); err != nil {
		return err
	}
	final := filepath.Join(root, "release-amd64-"+tag)
	if err := os.Rename(staged, final); err != nil {
		if got, verifyErr := installedReleaseDigest(final, tag); verifyErr != nil || got != digest {
			return fmt.Errorf("could not activate PenguTunnel %s: %w", tag, err)
		}
	}
	return app.WriteFileAtomic(filepath.Join(root, "active-amd64"), []byte(tag+"\n"), 0644)
}

func installedReleaseDigest(dir, tag string) (string, error) {
	read := func(name string, limit int64) ([]byte, error) {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return readReleaseFile(f, name, limit)
	}
	sums, err := read("SHA256SUMS", 16<<10)
	if err != nil {
		return "", err
	}
	sig, err := read("SHA256SUMS.sig", 1<<10)
	if err != nil {
		return "", err
	}
	digest, err := releaseDigest(tag, sums, sig)
	if err != nil {
		return "", err
	}
	binary := filepath.Join(dir, "pengutunnel")
	st, err := os.Lstat(binary)
	if err != nil || !st.Mode().IsRegular() || st.Size() < 64 || st.Size() > maxReleaseBinary {
		return "", errors.New("unexpected PenguTunnel executable")
	}
	return digest, verifyExecutable(binary, digest, tag, maxReleaseBinary)
}

func activeRelease(root, arch string) (path, tag string) {
	if arch != "amd64" {
		return "", ""
	}
	pointer := filepath.Join(root, "active-amd64")
	st, err := os.Lstat(pointer)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 64 {
		return "", ""
	}
	data, err := os.ReadFile(pointer)
	tag = strings.TrimSpace(string(data))
	if err != nil || UpdateCommand(tag) == "" {
		return "", ""
	}
	dir := filepath.Join(root, "release-amd64-"+tag)
	if _, err := installedReleaseDigest(dir, tag); err != nil {
		return "", ""
	}
	return filepath.Join(dir, "pengutunnel"), tag
}
