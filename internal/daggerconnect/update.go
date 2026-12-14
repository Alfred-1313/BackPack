package daggerconnect

import (
	"bytes"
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
	Repository  = "Alfred-1313/DaggerConnect"
	freeRoot    = "/usr/local/lib/backpack/helpers/daggerconnect"
	releasePath = "/" + Repository + "/releases"
	releaseURL  = "https://github.com" + releasePath
	freeAsset   = "DaggerConnect-free-linux-amd64"
)

var (
	updateMu      sync.Mutex
	freeTag       = regexp.MustCompile(`^v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}(?:-free)?$`)
	releaseClient = &http.Client{
		Timeout: 90 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 || req.URL.Scheme != "https" {
				return errors.New("unexpected redirect from GitHub")
			}
			switch req.URL.Host {
			case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			default:
				return errors.New("unexpected redirect from GitHub")
			}
		},
	}
)

type UpdateCheck struct {
	Installed    string
	Latest       string
	Asset        string
	NeedsInstall bool
}

func ForkUpdatesSupported() bool { return runtime.GOOS == "linux" && runtime.GOARCH == "amd64" }

func UpdateCommand(tag string) string {
	if !freeTag.MatchString(tag) {
		return ""
	}
	return "sudo backpack daggerconnect update " + tag
}

func CheckUpdate(ctx context.Context) (UpdateCheck, error) {
	if !ForkUpdatesSupported() {
		return UpdateCheck{}, errors.New("DaggerConnect updates require Linux amd64")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL+"/latest", nil)
	if err != nil {
		return UpdateCheck{}, err
	}
	res, err := releaseClient.Do(req)
	if err != nil {
		return UpdateCheck{}, errors.New("could not reach GitHub for the DaggerConnect release")
	}
	defer res.Body.Close()
	u := res.Request.URL
	tag, ok := strings.CutPrefix(u.Path, releasePath+"/tag/")
	if res.StatusCode != http.StatusOK || u.Scheme != "https" || u.Host != "github.com" || !ok || !freeTag.MatchString(tag) {
		return UpdateCheck{}, errors.New("could not find a stable DaggerConnect release in " + Repository)
	}
	version, managed := InstalledFreeVersion()
	return UpdateCheck{version, tag, freeAsset, !managed}, nil
}

func fetchReleaseFile(ctx context.Context, tag, asset string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL+"/download/"+tag+"/"+asset, nil)
	if err != nil {
		return nil, err
	}
	res, err := assetfetch.Do(releaseClient, req, limit)
	if err != nil {
		return nil, errors.New("could not reach GitHub for the DaggerConnect release")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DaggerConnect %s returned HTTP %d for %s", tag, res.StatusCode, asset)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("could not read the complete DaggerConnect release file")
	}
	return data, nil
}

func releaseDigests(tag string, sums, signature []byte) (map[string]string, error) {
	public, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(public) != ed25519.PublicKeySize {
		return nil, errors.New("invalid BackPack release verification key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signature)))
	if err != nil || !ed25519.Verify(public, app.ReleaseSignedMessage("daggerconnect/"+tag, sums), sig) {
		return nil, errors.New("invalid DaggerConnect release signature")
	}
	fields := strings.Fields(string(sums))
	if len(fields) != 2 && len(fields) != 6 {
		return nil, errors.New("DaggerConnect release must list its executable and optional compatibility runtime")
	}
	digests := make(map[string]string)
	for i := 0; i < len(fields); i += 2 {
		name := fields[i+1]
		if name != freeAsset && name != runtimeAsset && name != runtimeManifestAsset || digests[name] != "" {
			return nil, errors.New("unexpected DaggerConnect release asset")
		}
		hash, err := hex.DecodeString(fields[i])
		if err != nil || len(hash) != sha256.Size {
			return nil, errors.New("invalid DaggerConnect release checksum")
		}
		digests[name] = hex.EncodeToString(hash)
	}
	if digests[freeAsset] == "" || (len(fields) == 6 && (digests[runtimeAsset] == "" || digests[runtimeManifestAsset] == "")) {
		return nil, errors.New("incomplete DaggerConnect release")
	}
	return digests, nil
}

func InstallUpdate(ctx context.Context, tag string) error {
	if !ForkUpdatesSupported() || os.Geteuid() != 0 {
		return errors.New("DaggerConnect updates require root on Linux amd64")
	}
	if UpdateCommand(tag) == "" {
		return errors.New("invalid DaggerConnect release tag")
	}
	updateMu.Lock()
	defer updateMu.Unlock()
	if _, active := activeFreeCore(); active == tag {
		return nil
	}
	return downloadAndActivate(ctx, freeRoot, tag)
}

func downloadAndActivate(ctx context.Context, root, tag string) error {
	download := func(name string, limit int64) ([]byte, error) {
		return fetchReleaseFile(ctx, tag, name, limit)
	}
	sums, err := download("SHA256SUMS", 16<<10)
	if err != nil {
		return err
	}
	signature, err := download("SHA256SUMS.sig", 1<<10)
	if err != nil {
		return err
	}
	digests, err := releaseDigests(tag, sums, signature)
	if err != nil {
		return err
	}
	binary, err := download(freeAsset, 48<<20)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(binary)) != digests[freeAsset] || !supportedExecutable(binary) {
		return errors.New("DaggerConnect release is not the verified Linux amd64 executable")
	}
	payload := map[string][]byte{freeAsset: binary}
	for _, name := range []string{runtimeAsset, runtimeManifestAsset} {
		if digest := digests[name]; digest != "" {
			body, err := download(name, maxRuntimeBytes)
			if err != nil {
				return err
			}
			if fmt.Sprintf("%x", sha256.Sum256(body)) != digest {
				return fmt.Errorf("DaggerConnect %s checksum mismatch", name)
			}
			payload[name] = body
		}
	}
	return installVerifiedRelease(ctx, root, tag, payload, sums, signature, digests[freeAsset])
}

func supportedExecutable(binary []byte) bool {
	if len(binary) < 64 {
		return false
	}
	if string(binary[:6]) == "\x7fELF\x02\x01" && binary[18] == 62 && binary[19] == 0 {
		return true
	}
	return bytes.HasPrefix(binary, []byte("#!/usr/bin/env bash\n# BEGIN DAGGERCONNECT_DISPLAY_METADATA_V1\n")) &&
		bytes.Contains(binary, []byte("\n#CP_CORE:")) && bytes.Contains(binary, []byte("\n#CP_CORE_END\n"))
}

func installVerifiedRelease(ctx context.Context, root, tag string, payload map[string][]byte, sums, signature []byte, digest string) error {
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
		{"DaggerConnect", payload[freeAsset], 0755},
		{"SHA256SUMS", sums, 0644},
		{"SHA256SUMS.sig", signature, 0644},
	} {
		if err := app.WriteFileAtomic(filepath.Join(staged, file.name), file.body, file.mode); err != nil {
			return err
		}
	}
	if body := payload[runtimeManifestAsset]; body != nil {
		if err := unpackRuntime(staged, payload[runtimeAsset], body); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(staged, runtimeManifestAsset), body, 0644); err != nil {
			return err
		}
	}
	if payload[runtimeManifestAsset] != nil && root == freeRoot {
		if err := ensureRuntimeDependencies(ctx, staged); err != nil {
			return err
		}
	}
	// The staged parent is private until the executable and runtime are complete.
	if err := os.Chmod(staged, 0755); err != nil {
		return err
	}
	final := filepath.Join(root, "release-amd64-"+tag)
	if err := os.Rename(staged, final); err != nil {
		got, verifyErr := installedReleaseDigest(final, tag)
		if verifyErr != nil || got != digest {
			return fmt.Errorf("could not activate DaggerConnect %s: %w", tag, err)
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
		body, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err == nil && int64(len(body)) > limit {
			return nil, errors.New("oversize DaggerConnect release metadata")
		}
		return body, err
	}
	sums, err := read("SHA256SUMS", 16<<10)
	if err != nil {
		return "", err
	}
	signature, err := read("SHA256SUMS.sig", 1<<10)
	if err != nil {
		return "", err
	}
	digests, err := releaseDigests(tag, sums, signature)
	if err != nil {
		return "", err
	}
	binary := filepath.Join(dir, "DaggerConnect")
	st, err := os.Lstat(binary)
	if err != nil || !st.Mode().IsRegular() || st.Size() < 64 || st.Size() > 48<<20 {
		return "", errors.New("unexpected DaggerConnect executable")
	}
	digest := digests[freeAsset]
	if err := checkLauncher(binary, launcherRelease{"DaggerConnect", digest, st.Size()}); err != nil {
		return "", err
	}
	if expected := digests[runtimeManifestAsset]; expected != "" {
		manifest, err := read(runtimeManifestAsset, 64<<10)
		if err != nil {
			return "", err
		}
		if fmt.Sprintf("%x", sha256.Sum256(manifest)) != expected {
			return "", errors.New("DaggerConnect runtime manifest checksum mismatch")
		}
		if err := verifyRuntime(dir, manifest); err != nil {
			return "", err
		}
	}
	return digest, nil
}

func activeFreeCore() (path, tag string) {
	if !ForkUpdatesSupported() {
		return "", ""
	}
	pointer := filepath.Join(freeRoot, "active-amd64")
	st, err := os.Lstat(pointer)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 64 {
		return "", ""
	}
	data, err := os.ReadFile(pointer)
	tag = strings.TrimSpace(string(data))
	if err != nil || !freeTag.MatchString(tag) {
		return "", ""
	}
	dir := filepath.Join(freeRoot, "release-amd64-"+tag)
	if _, err := installedReleaseDigest(dir, tag); err != nil {
		return "", ""
	}
	return filepath.Join(dir, "DaggerConnect"), tag
}

func InstalledFreeVersion() (version string, managed bool) {
	if _, tag := activeFreeCore(); tag != "" {
		return tag, true
	}
	if ForkUpdatesSupported() && checkLauncher(FreeCorePath, launcherRelease{"DaggerConnect", FreeSHA256, 20915126}) == nil {
		return FreeVersion, false
	}
	return "", false
}
