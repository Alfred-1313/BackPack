package singboxcore

import (
	"archive/tar"
	"compress/gzip"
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
)

const Label = "sing-box"
const Repository = "Alfred-1313/sing-box"
const legacyTag = "v1.14.2"
const helperRoot = "/usr/local/lib/backpack/helpers/sing-box"
const releasePath = "/" + Repository + "/releases"
const installedSource = "Installed from " + Repository
const maxArchive = 80 << 20
const maxUnpacked = 256 << 20

var tagPattern = regexp.MustCompile("^v[0-9]{1,6}\\.[0-9]{1,6}\\.[0-9]{1,6}$")
var revisionPattern = regexp.MustCompile("^[a-f0-9]{64}-[0-9]{1,10}$")
var installMu sync.Mutex

type releaseFile struct {
	name string
	mode os.FileMode
	size int64
}

var releaseFiles = []releaseFile{
	{"sing-box", 0755, 160 << 20},
	{"libcronet.so", 0644, 48 << 20},
}

func UpdatesSupported() bool {
	return runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")
}

func entry(root, arch string) string {
	return filepath.Join(root, legacyTag+"-"+arch, "sing-box")
}

func DefaultPath() string { return entry(helperRoot, runtime.GOARCH) }

// Resolve gives the executable its release directory so its matching shared
// library is next to it. Explicit paths outside the managed slot are kept.
func Resolve(configured string) string {
	if configured == DefaultPath() {
		if path, err := filepath.EvalSymlinks(configured); err == nil {
			return path
		}
	}
	return configured
}

func archiveStem(tag, arch string) string {
	return "sing-box-" + strings.TrimPrefix(tag, "v") + "-linux-" + arch
}

func archiveName(tag, arch string) string { return archiveStem(tag, arch) + ".tar.gz" }

func UpdateCommand(tag string) string {
	if !tagPattern.MatchString(tag) {
		return ""
	}
	return "sudo backpack sing-box update " + tag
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

func request(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://github.com"+releasePath+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := releaseClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach GitHub for sing-box: %w", err)
	}
	return resp, nil
}

func CheckUpdate(ctx context.Context) (UpdateCheck, error) {
	if !UpdatesSupported() {
		return UpdateCheck{}, errors.New("sing-box repository updates require Linux amd64 or arm64")
	}
	resp, err := request(ctx, "/latest")
	if err != nil {
		return UpdateCheck{}, err
	}
	defer resp.Body.Close()
	u := resp.Request.URL
	tag, found := strings.CutPrefix(u.Path, releasePath+"/tag/")
	if resp.StatusCode != http.StatusOK || u.Scheme != "https" || u.Host != "github.com" || !found || !tagPattern.MatchString(tag) {
		return UpdateCheck{}, fmt.Errorf("could not find a stable release in %s", Repository)
	}
	installed, source, _ := InstalledVersion(ctx)
	return UpdateCheck{installed, tag, archiveName(tag, runtime.GOARCH), source != installedSource}, nil
}

func fetch(ctx context.Context, tag, asset string) (io.ReadCloser, error) {
	resp, err := request(ctx, "/download/"+tag+"/"+asset)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("sing-box %s returned HTTP %d for %s", tag, resp.StatusCode, asset)
	}
	return resp.Body, nil
}

func readSmall(open func(string) (io.ReadCloser, error), name string, limit int64) ([]byte, error) {
	f, err := open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("%s exceeds its size limit", name)
	}
	return body, nil
}

type manifest struct {
	sums, sig []byte
	digests   map[string]string
}

func readManifest(open func(string) (io.ReadCloser, error), tag, arch string) (manifest, error) {
	sums, err := readSmall(open, "SHA256SUMS", 16<<10)
	if err != nil {
		return manifest{}, err
	}
	sig, err := readSmall(open, "SHA256SUMS.sig", 1<<10)
	if err != nil {
		return manifest{}, err
	}
	key, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return manifest{}, errors.New("invalid BackPack release verification key")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(key, app.ReleaseSignedMessage("sing-box/"+tag, sums), raw) {
		return manifest{}, errors.New("invalid sing-box release signature")
	}
	asset := archiveName(tag, arch)
	digests := make(map[string]string)
	for line := range strings.SplitSeq(string(sums), "\n") {
		fields := strings.Fields(line)
		var name, digest string
		switch {
		case len(fields) == 2 && fields[1] == asset:
			name, digest = asset, fields[0]
		case len(fields) == 5 && fields[0] == "#" && fields[1] == "file-sha256" && fields[2] == asset:
			name, digest = fields[3], fields[4]
		default:
			continue
		}
		b, err := hex.DecodeString(digest)
		if err != nil || len(b) != sha256.Size || hex.EncodeToString(b) != digest || digests[name] != "" {
			return manifest{}, fmt.Errorf("invalid checksum for %s", name)
		}
		digests[name] = digest
	}
	for _, name := range []string{asset, releaseFiles[0].name, releaseFiles[1].name} {
		if digests[name] == "" {
			return manifest{}, fmt.Errorf("missing checksum for %s", name)
		}
	}
	return manifest{sums, sig, digests}, nil
}

func checkFile(dir, arch string, file releaseFile, digest string) error {
	path := filepath.Join(dir, file.name)
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm() != file.mode || st.Size() < 64 || st.Size() > file.size {
		return fmt.Errorf("invalid sing-box bundle member %s", file.name)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var header [20]byte
	machine := map[string]byte{"amd64": 62, "arm64": 183}[arch]
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return err
	}
	if machine == 0 || string(header[:6]) != "\x7fELF\x02\x01" || header[18] != machine || header[19] != 0 {
		return fmt.Errorf("%s is not a Linux %s ELF file", file.name, arch)
	}
	h := sha256.New()
	h.Write(header[:])
	if _, err := io.Copy(h, io.LimitReader(f, file.size+1)); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != digest {
		return fmt.Errorf("sing-box checksum mismatch for %s", file.name)
	}
	return nil
}

func activeVersion(root, arch string) (string, error) {
	path := entry(root, arch)
	st, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 {
		return "", nil
	}
	if st.Mode()&os.ModeSymlink == 0 {
		return "", errors.New("invalid sing-box executable")
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	parts := strings.Split(target, string(filepath.Separator))
	if len(parts) != 4 || parts[0] != ".." || parts[3] != "sing-box" || !revisionPattern.MatchString(parts[2]) {
		return "", errors.New("invalid sing-box release link")
	}
	tag, ok := strings.CutPrefix(parts[1], "release-"+arch+"-")
	if !ok || !tagPattern.MatchString(tag) {
		return "", errors.New("invalid sing-box release link")
	}
	dir := filepath.Join(root, parts[1], parts[2])
	manifest, err := readManifest(func(name string) (io.ReadCloser, error) {
		return os.Open(filepath.Join(dir, name))
	}, tag, arch)
	if err != nil {
		return "", fmt.Errorf("verify installed sing-box bundle: %v", err)
	}
	if !strings.HasPrefix(parts[2], manifest.digests[archiveName(tag, arch)]+"-") {
		return "", errors.New("invalid sing-box archive checksum in release link")
	}
	for _, file := range releaseFiles {
		if err := checkFile(dir, arch, file, manifest.digests[file.name]); err != nil {
			return "", fmt.Errorf("verify installed sing-box bundle: %v", err)
		}
	}
	return tag, nil
}

func RepositoryInstalled() bool {
	if !UpdatesSupported() {
		return false
	}
	tag, err := activeVersion(helperRoot, runtime.GOARCH)
	return err == nil && tag != ""
}

func InstalledVersion(ctx context.Context) (version, source string, err error) {
	if !UpdatesSupported() {
		return "", "", errors.New("sing-box requires Linux amd64 or arm64")
	}
	tag, err := activeVersion(helperRoot, runtime.GOARCH)
	if err != nil {
		return "", "", err
	}
	if tag != "" {
		return tag, installedSource, nil
	}
	cmd := exec.CommandContext(ctx, DefaultPath(), "version")
	cmd.WaitDelay = 500 * time.Millisecond
	if out, err := cmd.Output(); err == nil {
		first, _, _ := strings.Cut(string(out), "\n")
		if v, ok := strings.CutPrefix(first, "sing-box version "); ok {
			v = "v" + strings.TrimPrefix(strings.TrimSpace(v), "v")
			if tagPattern.MatchString(v) {
				return v, "Pinned upstream core", nil
			}
		}
	}
	return "", "Local sing-box executable", nil
}

func InstallUpdate(ctx context.Context, tag string) error {
	if !UpdatesSupported() || os.Geteuid() != 0 {
		return errors.New("sing-box repository updates require root on Linux amd64 or arm64")
	}
	if !tagPattern.MatchString(tag) {
		return errors.New("invalid sing-box release tag")
	}
	installMu.Lock()
	defer installMu.Unlock()
	if active, err := activeVersion(helperRoot, runtime.GOARCH); err == nil && active == tag {
		return nil
	}
	return downloadAndActivate(ctx, helperRoot, runtime.GOARCH, tag)
}

func downloadAndActivate(ctx context.Context, root, arch, tag string) error {
	open := func(name string) (io.ReadCloser, error) { return fetch(ctx, tag, name) }
	signed, err := readManifest(open, tag, arch)
	if err != nil {
		return err
	}
	name := archiveName(tag, arch)
	digest := signed.digests[name]
	parent := filepath.Join(root, "release-"+arch+"-"+tag)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(parent, digest+"-")
	if err != nil {
		return err
	}
	active := false
	defer func() {
		if !active {
			os.RemoveAll(dir)
		}
	}()
	raw, err := os.CreateTemp(dir, ".archive-")
	if err != nil {
		return err
	}
	defer os.Remove(raw.Name())
	defer raw.Close()
	response, err := open(name)
	if err != nil {
		return err
	}
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(raw, hash), io.LimitReader(response, maxArchive+1))
	response.Close()
	if err != nil {
		return err
	}
	if size > maxArchive || hex.EncodeToString(hash.Sum(nil)) != digest {
		return errors.New("sing-box archive checksum mismatch")
	}
	if _, err := raw.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := unpack(raw, dir, tag, arch, signed); err != nil {
		return err
	}
	if err := app.WriteFileAtomic(filepath.Join(dir, "SHA256SUMS"), signed.sums, 0644); err != nil {
		return err
	}
	if err := app.WriteFileAtomic(filepath.Join(dir, "SHA256SUMS.sig"), signed.sig, 0644); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0755); err != nil {
		return err
	}
	if err := activate(root, arch, dir); err != nil {
		return err
	}
	active = true
	return nil
}

func unpack(archive io.Reader, dir, tag, arch string, signed manifest) error {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return err
	}
	defer gz.Close()
	limit := &io.LimitedReader{R: gz, N: maxUnpacked}
	reader := tar.NewReader(limit)
	expected := make(map[string]releaseFile, len(releaseFiles))
	for _, file := range releaseFiles {
		expected[archiveStem(tag, arch)+"/"+file.name] = file
	}
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		file, needed := expected[header.Name]
		if !needed {
			continue
		}
		if header.Typeflag != tar.TypeReg || header.Size < 64 || header.Size > file.size {
			return fmt.Errorf("invalid sing-box bundle member %s", file.name)
		}
		if err := extract(dir, file, reader); err != nil {
			return err
		}
		if err := checkFile(dir, arch, file, signed.digests[file.name]); err != nil {
			return err
		}
		delete(expected, header.Name)
	}
	if limit.N == 0 || len(expected) != 0 {
		return errors.New("incomplete or oversized sing-box bundle")
	}
	return nil
}

func extract(dir string, file releaseFile, reader io.Reader) error {
	out, err := os.OpenFile(filepath.Join(dir, file.name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, file.mode)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, reader); err != nil {
		return err
	}
	if err := out.Chmod(file.mode); err != nil {
		return err
	}
	return out.Sync()
}

func activate(root, arch, dir string) error {
	path := entry(root, arch)
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	target, err := filepath.Rel(parent, filepath.Join(dir, "sing-box"))
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".activate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	link := filepath.Join(tmp, "sing-box")
	if err := os.Symlink(target, link); err != nil {
		return err
	}
	return os.Rename(link, path)
}
