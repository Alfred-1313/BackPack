package gostcore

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
	"time"

	"github.com/backpack/backpack/internal/assetfetch"
	"github.com/backpack/backpack/internal/app"
)

const helpersDir = "/usr/local/lib/backpack/helpers"
const maxBinary = 64 << 20

// Engine tracks one GOST major release and its existing executable path.
type Engine struct {
	major, helper, legacyTag string
}

var (
	V2 = Engine{major: "2", helper: "gost-v2", legacyTag: "v2.12.0"}
	V3 = Engine{major: "3", helper: "gost", legacyTag: "v3.2.6"}
)

func (g Engine) ID() string         { return "gost-" + g.major }
func (g Engine) Label() string      { return "GOST " + g.major }
func (g Engine) Repository() string { return "Alfred-1313/GOST-" + g.major }
func (g Engine) root() string       { return filepath.Join(helpersDir, g.helper) }
func (g Engine) releasePath() string {
	return "/" + g.Repository() + "/releases"
}

var tagPattern = regexp.MustCompile("^v[23]\\.[0-9]{1,6}\\.[0-9]{1,6}$")

func (g Engine) validTag(tag string) bool {
	return tagPattern.MatchString(tag) && strings.HasPrefix(tag, "v"+g.major+".")
}

func UpdatesSupported() bool {
	return runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")
}

func (g Engine) UpdateCommand(tag string) string {
	if !g.validTag(tag) {
		return ""
	}
	return "sudo backpack " + g.ID() + " update " + tag
}

func (g Engine) entry(root, arch string) string {
	return filepath.Join(root, g.legacyTag+"-"+arch, "gost")
}

func releaseDir(root, arch, tag, digest string) string {
	return filepath.Join(root, "release-"+arch+"-"+tag, digest)
}

func coreAsset(arch string) string { return "gost-linux-" + arch }

func (g Engine) readManifest(tag, arch string, sums, signed []byte) (string, error) {
	public, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(public) != ed25519.PublicKeySize {
		return "", errors.New("invalid BackPack release verification key")
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signed)))
	if err != nil || !ed25519.Verify(public, app.ReleaseSignedMessage(g.ID()+"/"+tag, sums), signature) {
		return "", fmt.Errorf("invalid %s release signature", g.Label())
	}
	var digest string
	for line := range strings.SplitSeq(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[1] != coreAsset(arch) {
			continue
		}
		if digest != "" || !validDigest(fields[0]) {
			return "", fmt.Errorf("invalid %s executable checksum", g.Label())
		}
		digest = fields[0]
	}
	if digest == "" {
		return "", fmt.Errorf("missing %s executable checksum for %s", g.Label(), arch)
	}
	return digest, nil
}

func validDigest(s string) bool {
	raw, err := hex.DecodeString(s)
	return err == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == s
}

func readLimited(r io.Reader, name string, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds its size limit", name)
	}
	return data, nil
}

func readSmall(dir, name string, limit int64) ([]byte, error) {
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimited(f, name, limit)
}

func coreMatches(path, digest string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 ||
		st.Mode().Perm()&0022 != 0 || st.Size() < 64 || st.Size() > maxBinary {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	hash := sha256.New()
	_, err = io.Copy(hash, io.LimitReader(f, maxBinary+1))
	return err == nil && hex.EncodeToString(hash.Sum(nil)) == digest
}

// activeVersion reads the managed link and verifies the executable it selects.
// A regular executable is a legacy installation.
func (g Engine) activeVersion(root, arch string) (string, error) {
	entry := g.entry(root, arch)
	st, err := os.Lstat(entry)
	if err != nil {
		return "", err
	}
	if st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 {
		return "", nil
	}
	if st.Mode()&os.ModeSymlink == 0 {
		return "", fmt.Errorf("invalid %s executable path", g.Label())
	}
	target, err := os.Readlink(entry)
	if err != nil {
		return "", err
	}
	parts := strings.Split(target, string(filepath.Separator))
	if len(parts) != 4 || parts[0] != ".." || parts[3] != "gost" {
		return "", fmt.Errorf("invalid %s release link", g.Label())
	}
	tag, found := strings.CutPrefix(parts[1], "release-"+arch+"-")
	digest := parts[2]
	if !found || !g.validTag(tag) || !validDigest(digest) {
		return "", fmt.Errorf("invalid %s release link", g.Label())
	}
	dir := releaseDir(root, arch, tag, digest)
	sums, err := readSmall(dir, "SHA256SUMS", 16<<10)
	if err != nil {
		return "", fmt.Errorf("read %s release manifest: %v", g.Label(), err)
	}
	sig, err := readSmall(dir, "SHA256SUMS.sig", 1<<10)
	if err != nil {
		return "", fmt.Errorf("read %s release signature: %v", g.Label(), err)
	}
	want, err := g.readManifest(tag, arch, sums, sig)
	if err != nil {
		return "", err
	}
	if want != digest || !coreMatches(filepath.Join(dir, "gost"), digest) {
		return "", fmt.Errorf("%s executable checksum mismatch", g.Label())
	}
	return tag, nil
}

func (g Engine) RepositoryInstalled() bool {
	if !UpdatesSupported() {
		return false
	}
	tag, err := g.activeVersion(g.root(), runtime.GOARCH)
	return err == nil && tag != ""
}

func (g Engine) InstalledVersion(ctx context.Context) (version, source string, err error) {
	if !UpdatesSupported() {
		return "", "", fmt.Errorf("%s requires Linux amd64 or arm64", g.Label())
	}
	tag, err := g.activeVersion(g.root(), runtime.GOARCH)
	if err != nil {
		return "", "", err
	}
	if tag != "" {
		return tag, "Installed from " + g.Repository(), nil
	}
	cmd := exec.CommandContext(ctx, g.entry(g.root(), runtime.GOARCH), "-V")
	cmd.WaitDelay = 500 * time.Millisecond
	if out, err := cmd.CombinedOutput(); err == nil {
		fields := strings.Fields(string(out))
		if len(fields) >= 2 && fields[0] == "gost" {
			tag := "v" + strings.TrimPrefix(fields[1], "v")
			if g.validTag(tag) {
				return tag, "Pinned upstream core", nil
			}
		}
	}
	return "", "Local GOST executable", nil
}

type UpdateCheck struct {
	Installed, Latest, Asset string
	NeedsInstall             bool
}

var releaseClient = &http.Client{
	Timeout: 90 * time.Second,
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

func (g Engine) request(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://github.com"+g.releasePath()+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := assetfetch.Do(releaseClient, req, maxBinary)
	if err != nil {
		return nil, fmt.Errorf("could not reach GitHub for %s: %w", g.Label(), err)
	}
	return resp, nil
}

func (g Engine) CheckUpdate(ctx context.Context) (UpdateCheck, error) {
	if !UpdatesSupported() {
		return UpdateCheck{}, fmt.Errorf("%s repository updates require Linux amd64 or arm64", g.Label())
	}
	resp, err := g.request(ctx, "/latest")
	if err != nil {
		return UpdateCheck{}, err
	}
	defer resp.Body.Close()
	u := resp.Request.URL
	tag, found := strings.CutPrefix(u.Path, g.releasePath()+"/tag/")
	if resp.StatusCode != http.StatusOK || u.Scheme != "https" || u.Host != "github.com" || !found || !g.validTag(tag) {
		return UpdateCheck{}, fmt.Errorf("could not find a stable %s release in %s", g.Label(), g.Repository())
	}
	installed, source, _ := g.InstalledVersion(ctx)
	return UpdateCheck{installed, tag, coreAsset(runtime.GOARCH), source != "Installed from "+g.Repository()}, nil
}

func (g Engine) fetch(ctx context.Context, tag, name string, limit int64) ([]byte, error) {
	resp, err := g.request(ctx, "/download/"+tag+"/"+name)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s %s returned HTTP %d for %s", g.Label(), tag, resp.StatusCode, name)
	}
	return readLimited(resp.Body, name, limit)
}

func (g Engine) InstallUpdate(ctx context.Context, tag string) error {
	if !UpdatesSupported() || os.Geteuid() != 0 {
		return fmt.Errorf("%s repository updates require root on Linux amd64 or arm64", g.Label())
	}
	if !g.validTag(tag) {
		return fmt.Errorf("invalid %s release tag", g.Label())
	}
	if active, err := g.activeVersion(g.root(), runtime.GOARCH); err == nil && active == tag {
		return nil
	}
	return g.downloadAndActivate(ctx, g.root(), runtime.GOARCH, tag)
}

func (g Engine) downloadAndActivate(ctx context.Context, root, arch, tag string) error {
	sums, err := g.fetch(ctx, tag, "SHA256SUMS", 16<<10)
	if err != nil {
		return err
	}
	sig, err := g.fetch(ctx, tag, "SHA256SUMS.sig", 1<<10)
	if err != nil {
		return err
	}
	digest, err := g.readManifest(tag, arch, sums, sig)
	if err != nil {
		return err
	}
	body, err := g.fetch(ctx, tag, coreAsset(arch), maxBinary)
	if err != nil {
		return err
	}
	machine := map[string]byte{"amd64": 62, "arm64": 183}[arch]
	if machine == 0 || len(body) < 64 || string(body[:6]) != "\x7fELF\x02\x01" || body[18] != machine || body[19] != 0 ||
		fmt.Sprintf("%x", sha256.Sum256(body)) != digest {
		return fmt.Errorf("%s release is not the verified Linux %s executable", g.Label(), arch)
	}
	dir := releaseDir(root, arch, tag, digest)
	for _, file := range []struct {
		name string
		body []byte
		mode os.FileMode
	}{
		{"gost", body, 0755}, {"SHA256SUMS", sums, 0644}, {"SHA256SUMS.sig", sig, 0644},
	} {
		if err := app.WriteFileAtomic(filepath.Join(dir, file.name), file.body, file.mode); err != nil {
			return err
		}
	}
	return g.activate(root, arch, dir)
}

func (g Engine) activate(root, arch, dir string) error {
	entry := g.entry(root, arch)
	parent := filepath.Dir(entry)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	target, err := filepath.Rel(parent, filepath.Join(dir, "gost"))
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".gost-activate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	link := filepath.Join(stage, "gost")
	if err := os.Symlink(target, link); err != nil {
		return err
	}
	// Keep paths embedded in existing GOST configurations and services.
	return os.Rename(link, entry)
}
