package naive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/assetfetch"
)

// Keep the client release identical to install.sh's verified optional helper.
const ClientVersion = "v154.0.8037.49-5"
const clientRoot = "/usr/local/lib/backpack/helpers/naive"

func ClientPath() string { return filepath.Join(clientRoot, ClientVersion+"-"+runtime.GOARCH, "naive") }

const repository = "klzgrad/naiveproxy"
const clientArchiveLimit = 128 << 20

var clientTag = regexp.MustCompile(`^v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}(-[0-9]{1,6})?$`)

func releasePath(root, arch, tag string) string {
	return filepath.Join(root, tag+"-"+arch, "naive")
}

func installedClient(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 && info.Mode().Perm()&0022 == 0
}

func activeClient(root, arch string) string {
	marker := filepath.Join(root, "active-"+arch)
	info, err := os.Lstat(marker)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() > 64 {
		return ""
	}
	raw, err := os.ReadFile(marker)
	tag := strings.TrimSpace(string(raw))
	if err != nil || !clientTag.MatchString(tag) {
		return ""
	}
	path := releasePath(root, arch, tag)
	if !installedClient(path) {
		return ""
	}
	return path
}

// ResolveClient preserves explicit custom paths and lets saved managed
// configurations pick up the selected release at their next start.
func ResolveClient(path string) string {
	if path == ClientPath() {
		if active := activeClient(clientRoot, runtime.GOARCH); active != "" {
			return active
		}
	}
	return path
}

type clientRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name   string `json:"name"`
		Digest string `json:"digest"`
		Size   int64  `json:"size"`
	} `json:"assets"`
}

func latestRelease(ctx context.Context) (clientRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+repository+"/releases/latest", nil)
	if err != nil {
		return clientRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return clientRelease{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return clientRelease{}, fmt.Errorf("NaiveProxy latest release returned HTTP %d", resp.StatusCode)
	}
	var release clientRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&release); err != nil {
		return clientRelease{}, err
	}
	if release.Draft || release.Prerelease || !clientTag.MatchString(release.Tag) {
		return clientRelease{}, errors.New("NaiveProxy returned an invalid stable release")
	}
	return release, nil
}

func clientStem(tag, assetArch string) string {
	return "naiveproxy-" + tag + "-linux-" + assetArch
}

func clientDigest(release clientRelease, assetArch string) (string, error) {
	expected := clientStem(release.Tag, assetArch) + ".tar.xz"
	for _, asset := range release.Assets {
		if asset.Name != expected || asset.Size <= 0 || asset.Size > clientArchiveLimit {
			continue
		}
		raw, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if sum, err := hex.DecodeString(raw); ok && err == nil && len(sum) == sha256.Size {
			return hex.EncodeToString(sum), nil
		}
	}
	return "", fmt.Errorf("NaiveProxy %s has no verified %s archive", release.Tag, assetArch)
}

func InstallLatest(ctx context.Context, log func(string)) error {
	if !InstallationSupported() || os.Geteuid() != 0 {
		return errors.New("NaiveProxy installation requires root on Linux amd64 or arm64")
	}
	release, err := latestRelease(ctx)
	if err != nil {
		return err
	}
	log("Latest stable release " + release.Tag)
	arch := runtime.GOARCH
	assetArch, pin, err := clientPin(arch)
	if err != nil {
		return err
	}
	digest := pin
	if release.Tag != ClientVersion {
		digest, err = clientDigest(release, assetArch)
		if err != nil {
			return err
		}
	}
	if err := installClientRelease(ctx, clientRoot, arch, release.Tag, assetArch, digest); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if activeClient(clientRoot, arch) == releasePath(clientRoot, arch, release.Tag) {
		return nil
	}
	return app.WriteFileAtomic(filepath.Join(clientRoot, "active-"+arch), []byte(release.Tag+"\n"), 0644)
}

func InstallationSupported() bool {
	return runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")
}

func clientPin(arch string) (assetArch, digest string, err error) {
	switch arch {
	case "amd64":
		return "x64", "80214dfea1767f6ecf63a3a79dc9f48b203460f51abc609357fff48dd5844c7d", nil
	case "arm64":
		return "arm64", "8f4d917fa39a5d8cf1c17fc12ffd99ba84c015b62b43461d09cc074ca4114d8d", nil
	}
	return "", "", errors.New("NaiveProxy requires Linux amd64 or arm64")
}

func EnsureClient(ctx context.Context) error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return errors.New("NaiveProxy installation requires root on Linux")
	}
	if activeClient(clientRoot, runtime.GOARCH) != "" {
		return nil
	}
	return installClient(ctx, clientRoot, runtime.GOARCH)
}

func installClient(ctx context.Context, root, arch string) error {
	assetArch, digest, err := clientPin(arch)
	if err != nil {
		return err
	}
	return installClientRelease(ctx, root, arch, ClientVersion, assetArch, digest)
}

func installClientRelease(ctx context.Context, root, arch, tag, assetArch, digest string) error {
	final := filepath.Dir(releasePath(root, arch, tag))
	if installedClient(filepath.Join(final, "naive")) {
		return nil
	}
	if _, err := os.Lstat(final); err == nil {
		return errors.New("existing NaiveProxy release failed validation")
	}
	if err := ensureClientExtractor(ctx); err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, ".stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	stem := clientStem(tag, assetArch)
	url := "https://github.com/" + repository + "/releases/download/" + tag + "/" + stem + ".tar.xz"
	client := &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) <= 5 && req.URL.Scheme == "https" && req.URL.User == nil {
			switch req.URL.Host {
			case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
		}
		return errors.New("unexpected NaiveProxy release redirect")
	}}
	fetch := func(url string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Cache-Control", "no-cache")
		return assetfetch.Do(client, req, clientArchiveLimit)
	}
	res, err := fetch(url)
	if err != nil {
		return fmt.Errorf("download NaiveProxy: %w", err)
	}
	if res.StatusCode == 618 || res.StatusCode == http.StatusForbidden {
		res.Body.Close()
		res, err = fetch(url + "?backpack=" + strconv.FormatInt(time.Now().UnixNano(), 10))
		if err != nil {
			return fmt.Errorf("download NaiveProxy: %w", err)
		}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("NaiveProxy release returned HTTP %d", res.StatusCode)
	}
	archive := filepath.Join(stage, "archive.tar.xz")
	f, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hash), io.LimitReader(res.Body, clientArchiveLimit+1))
	res.Body.Close()
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > clientArchiveLimit || fmt.Sprintf("%x", hash.Sum(nil)) != digest {
		return errors.New("NaiveProxy archive checksum mismatch")
	}
	// Only the pinned executable member is extracted from the verified archive.
	cmd := exec.CommandContext(ctx, "tar", "-xJf", archive, "-C", stage, "--strip-components=1", stem+"/naive")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("unpack NaiveProxy: %w: %.500s", err, out)
	}
	binary := filepath.Join(stage, "naive")
	fi, err := os.Lstat(binary)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return errors.New("NaiveProxy archive contains no regular executable")
	}
	if err := os.Chmod(binary, 0755); err != nil {
		return err
	}
	if err := os.Remove(archive); err != nil {
		return err
	}
	if err := os.Chmod(stage, 0755); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(stage, final); err != nil && !installedClient(filepath.Join(final, "naive")) {
		return err
	}
	return nil
}

func ensureClientExtractor(ctx context.Context) error {
	_, xzErr := exec.LookPath("xz")
	_, tarErr := exec.LookPath("tar")
	if xzErr == nil && tarErr == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return errors.New("NaiveProxy requires tar and xz-utils; install them as root")
	}
	for _, manager := range []string{"apt-get", "dnf", "yum"} {
		if _, err := exec.LookPath(manager); err != nil {
			continue
		}
		args := []string{"install", "-y", "tar", "xz"}
		if manager == "apt-get" {
			args = []string{"install", "-y", "--no-install-recommends", "tar", "xz-utils"}
		}
		cmd := exec.CommandContext(ctx, manager, args...)
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_MODE=l")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("NaiveProxy extractor dependencies: %w: %.1000s", err, out)
		}
		return nil
	}
	return errors.New("NaiveProxy requires tar and xz-utils; no supported package manager found")
}
