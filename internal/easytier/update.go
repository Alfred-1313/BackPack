package easytier

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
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

const Repository = "Alfred-1313/Easy-Mesh"
const repositorySource = "Installed from " + Repository
const coreDir = "/usr/local/lib/backpack/helpers/easytier"
const releasePath = "/" + Repository + "/releases"
const releaseURL = "https://github.com" + releasePath
const archiveLimit = 64 << 20
const coreLimit = 128 << 20

var releaseTag = regexp.MustCompile("^v[0-9]{1,6}\\.[0-9]{1,6}\\.[0-9]{1,6}$")
var digestPattern = regexp.MustCompile("^[0-9a-f]{64}$")
var releaseClient = &http.Client{
	Timeout: 75 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) <= 5 && req.URL.Scheme == "https" && req.URL.User == nil {
			switch req.URL.Host {
			case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
		}
		return errors.New("unexpected redirect from the Easy-Mesh release repository")
	},
}

type UpdateCheck struct {
	Installed, Latest, Asset string
	NeedsInstall             bool
}

type releaseBuild struct {
	arch, directory string
	machine         byte
}

func platform() (releaseBuild, error) {
	if runtime.GOOS == "linux" {
		switch runtime.GOARCH {
		case "amd64":
			return releaseBuild{"amd64", "easytier-linux-x86_64", 62}, nil
		case "arm64":
			return releaseBuild{"arm64", "easytier-linux-aarch64", 183}, nil
		}
	}
	return releaseBuild{}, errors.New("Easy-Mesh needs Linux amd64 or arm64")
}

func (b releaseBuild) asset(tag string) string { return b.directory + "-" + tag + ".zip" }
func (b releaseBuild) activeFile() string      { return filepath.Join(coreDir, "active-"+b.arch+".json") }
func (b releaseBuild) installedPath(tag, digest string) string {
	return filepath.Join(coreDir, "releases", tag+"-"+b.arch, digest, "easytier-core")
}
func UpdatesSupported() bool {
	_, err := platform()
	return err == nil
}

func UpdateCommand(tag string) string {
	if releaseTag.MatchString(tag) {
		return "sudo backpack easy-mesh update " + tag
	}
	return ""
}

func CheckUpdate(ctx context.Context) (UpdateCheck, error) {
	b, err := platform()
	if err != nil {
		return UpdateCheck{}, err
	}
	resp, err := getRelease(ctx, releaseURL+"/latest")
	if err != nil {
		return UpdateCheck{}, err
	}
	defer resp.Body.Close()
	u := resp.Request.URL
	tag, ok := strings.CutPrefix(u.Path, releasePath+"/tag/")
	if resp.StatusCode != http.StatusOK || u.Scheme != "https" || u.Host != "github.com" || !ok || !releaseTag.MatchString(tag) {
		return UpdateCheck{}, fmt.Errorf("could not find a stable release in %s", Repository)
	}
	installed, source, _ := InstalledVersion()
	return UpdateCheck{installed, tag, b.asset(tag), source != repositorySource}, nil
}

func getRelease(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := assetfetch.Do(releaseClient, req, archiveLimit)
	if err != nil {
		return nil, fmt.Errorf("could not reach GitHub for Easy-Mesh: %w", err)
	}
	return res, nil
}

func fetchRelease(ctx context.Context, tag, asset string) (*http.Response, error) {
	res, err := getRelease(ctx, releaseURL+"/download/"+tag+"/"+asset)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("Easy-Mesh %s returned HTTP %d for %s", tag, res.StatusCode, asset)
	}
	return res, nil
}

func smallReleaseFile(ctx context.Context, tag, file string, limit int64) ([]byte, error) {
	res, err := fetchRelease(ctx, tag, file)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("Easy-Mesh %s is too large", file)
	}
	return data, nil
}

type installedRelease struct {
	Tag       string
	Manifest  []byte
	Signature []byte
}

func (r installedRelease) hashes(b releaseBuild) (archive, binary string, err error) {
	if !releaseTag.MatchString(r.Tag) {
		return "", "", errors.New("invalid Easy-Mesh release tag")
	}
	public, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(public) != ed25519.PublicKeySize {
		return "", "", errors.New("invalid BackPack release verification key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(r.Signature)))
	if err != nil || !ed25519.Verify(public, app.ReleaseSignedMessage("easy-mesh/"+r.Tag, r.Manifest), sig) {
		return "", "", errors.New("invalid Easy-Mesh release signature")
	}
	asset := b.asset(r.Tag)
	for line := range strings.SplitSeq(string(r.Manifest), "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 2 && f[1] == asset:
			if archive != "" || !digestPattern.MatchString(f[0]) {
				return "", "", errors.New("invalid Easy-Mesh archive checksum")
			}
			archive = f[0]
		case len(f) == 4 && f[0] == "#" && f[1] == "binary-sha256" && f[2] == asset:
			if binary != "" || !digestPattern.MatchString(f[3]) {
				return "", "", errors.New("invalid Easy-Mesh core checksum")
			}
			binary = f[3]
		}
	}
	if archive == "" || binary == "" {
		return "", "", fmt.Errorf("missing Easy-Mesh release checksums for %s", asset)
	}
	return archive, binary, nil
}

func verifyCore(path string, b releaseBuild, digest string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 || st.Mode().Perm()&0022 != 0 || st.Size() < 64 || st.Size() > coreLimit {
		return errors.New("invalid Easy-Mesh executable")
	}
	core, err := os.Open(path)
	if err != nil {
		return err
	}
	defer core.Close()
	var header [20]byte
	if _, err := io.ReadFull(core, header[:]); err != nil {
		return err
	}
	if string(header[:6]) != "\x7fELF\x02\x01" || header[18] != b.machine || header[19] != 0 {
		return fmt.Errorf("Easy-Mesh release is not a Linux %s executable", b.arch)
	}
	if digest == "" {
		return nil
	}
	hash := sha256.New()
	_, _ = hash.Write(header[:])
	if _, err := io.Copy(hash, io.LimitReader(core, coreLimit+1)); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != digest {
		return errors.New("Easy-Mesh executable checksum mismatch")
	}
	return nil
}

func installedCore() (path, version, source string, err error) {
	b, err := platform()
	if err != nil {
		return "", "", "", err
	}
	info, err := os.Lstat(b.activeFile())
	if errors.Is(err, os.ErrNotExist) {
		p := filepath.Join(coreDir, ReleaseVersion+"-"+b.arch, "easytier-core")
		if err := verifyCore(p, b, ""); err != nil {
			return "", "", "", err
		}
		return p, ReleaseVersion, "EasyTier core", nil
	}
	if err != nil {
		return "", "", "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 32<<10 || info.Mode().Perm()&0022 != 0 {
		return "", "", "", errors.New("invalid installed Easy-Mesh release record")
	}
	raw, err := os.ReadFile(b.activeFile())
	if err != nil {
		return "", "", "", err
	}
	var active installedRelease
	if err := json.Unmarshal(raw, &active); err != nil {
		return "", "", "", err
	}
	_, digest, err := active.hashes(b)
	if err != nil {
		return "", "", "", err
	}
	p := b.installedPath(active.Tag, digest)
	if err := verifyCore(p, b, digest); err != nil {
		return "", "", "", err
	}
	return p, active.Tag, repositorySource, nil
}

func InstalledVersion() (version, source string, err error) {
	_, version, source, err = installedCore()
	return
}

func RepositoryInstalled() bool {
	_, source, err := InstalledVersion()
	return err == nil && source == repositorySource
}

func InstallUpdate(ctx context.Context, tag string) error {
	b, err := platform()
	if err != nil {
		return err
	}
	if os.Geteuid() != 0 || !releaseTag.MatchString(tag) {
		return errors.New("install a valid Easy-Mesh release tag as root")
	}
	installMu.Lock()
	defer installMu.Unlock()
	if _, version, source, err := installedCore(); err == nil && version == tag && source == repositorySource {
		return nil
	}
	return installRepository(ctx, b, tag)
}

func installRepository(ctx context.Context, b releaseBuild, tag string) error {
	manifest, err := smallReleaseFile(ctx, tag, "SHA256SUMS", 16<<10)
	if err != nil {
		return err
	}
	signature, err := smallReleaseFile(ctx, tag, "SHA256SUMS.sig", 1<<10)
	if err != nil {
		return err
	}
	release := installedRelease{tag, manifest, signature}
	digest, binary, err := release.hashes(b)
	if err != nil {
		return err
	}
	path := b.installedPath(tag, binary)
	if err := verifyCore(path, b, binary); err != nil {
		if err := installArchive(ctx, b, tag, path, digest, binary); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(release)
	if err != nil {
		return err
	}
	return app.WriteFileAtomic(b.activeFile(), raw, 0644)
}

func installArchive(ctx context.Context, b releaseBuild, tag, path, digest, binary string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".archive-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	res, err := fetchRelease(ctx, tag, b.asset(tag))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(res.Body, archiveLimit+1))
	if err != nil {
		return err
	}
	if size > archiveLimit || hex.EncodeToString(hash.Sum(nil)) != digest {
		return errors.New("Easy-Mesh archive checksum mismatch")
	}
	z, err := zip.NewReader(tmp, size)
	if err != nil {
		return err
	}
	entry, err := z.Open(b.directory + "/easytier-core")
	if err != nil {
		return fmt.Errorf("could not read the EasyTier core from the release archive: %w", err)
	}
	defer entry.Close()
	info, err := entry.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > coreLimit {
		return errors.New("invalid Easy-Mesh core archive entry")
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".core-")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	n, err := io.Copy(out, io.LimitReader(entry, coreLimit+1))
	if err != nil {
		return err
	}
	if n != info.Size() {
		return errors.New("invalid Easy-Mesh core archive size")
	}
	if err := out.Chmod(0755); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := verifyCore(out.Name(), b, binary); err != nil {
		return err
	}
	return os.Rename(out.Name(), path)
}
