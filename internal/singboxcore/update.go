package singboxcore

import (
	"archive/tar"
	"compress/gzip"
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
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/assetfetch"
	"github.com/backpack/backpack/internal/app"
)

const Label = "sing-box"
const Repository = "SagerNet/sing-box"
const legacyTag = "v1.14.2"
const helperRoot = "/usr/local/lib/backpack/helpers/sing-box"
const releasePath = "/" + Repository + "/releases"
const installedSource = "Installed from " + Repository
const forkSource = "Installed from Alfred-1313/sing-box"
const maxArchive = 80 << 20
const maxUnpacked = 256 << 20

var tagPattern = regexp.MustCompile("^v[0-9]+\\.[0-9]+\\.[0-9]+(?:[-+][0-9A-Za-z]+(?:[.-][0-9A-Za-z]+)*)?$")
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

func NormalizeTag(version string) (string, error) {
	tag := "v" + strings.TrimPrefix(strings.TrimSpace(version), "v")
	if len(tag) > 64 || !tagPattern.MatchString(tag) {
		return "", errors.New("enter a sing-box version such as v1.14.2")
	}
	return tag, nil
}

func UpdateCommand(tag string) string {
	tag, err := NormalizeTag(tag)
	if err != nil {
		return ""
	}
	return "sudo backpack sing-box update " + tag
}

type UpdateCheck struct {
	Installed, Latest, Asset string
	NeedsInstall             bool
}

type Release struct {
	Tag        string `json:"tag"`
	Prerelease bool   `json:"prerelease"`
}

type asset struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type githubRelease struct {
	Tag        string  `json:"tag_name"`
	Prerelease bool    `json:"prerelease"`
	Draft      bool    `json:"draft"`
	Assets     []asset `json:"assets"`
}

func (r githubRelease) bundle(arch string) (asset, bool) {
	if tag, err := NormalizeTag(r.Tag); err != nil || tag != r.Tag || r.Draft {
		return asset{}, false
	}
	for _, a := range r.Assets {
		digest, ok := strings.CutPrefix(a.Digest, "sha256:")
		if a.Name == archiveName(r.Tag, arch) && a.Size > 0 && a.Size <= maxArchive && ok && validDigest(digest) {
			return a, true
		}
	}
	return asset{}, false
}

var releaseClient = &http.Client{
	Timeout: 90 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) <= 5 && req.URL.Scheme == "https" && req.URL.User == nil {
			switch req.URL.Host {
			case "api.github.com", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
		}
		return errors.New("unexpected redirect from GitHub")
	},
}

func request(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "BackPack sing-box core updater")
	resp, err := assetfetch.Do(releaseClient, req, maxArchive)
	if err != nil {
		return nil, fmt.Errorf("could not reach GitHub for sing-box: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, errors.New("official sing-box release or file not found on GitHub")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("sing-box GitHub request returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func readReleases(ctx context.Context, path string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	resp, err := request(ctx, "https://api.github.com/repos"+releasePath+path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

func Releases(ctx context.Context) ([]Release, error) {
	if !UpdatesSupported() {
		return nil, errors.New("sing-box repository updates require Linux amd64 or arm64")
	}
	var releases []githubRelease
	if err := readReleases(ctx, "?per_page=20", &releases); err != nil {
		return nil, err
	}
	result := make([]Release, 0, len(releases))
	for _, release := range releases {
		if _, ok := release.bundle(runtime.GOARCH); ok {
			result = append(result, Release{release.Tag, release.Prerelease})
		}
	}
	return result, nil
}

// CheckUpdate supports the installer and older panel sessions. Explicit
// updates use the official release matching the version selected by the user.
func CheckUpdate(ctx context.Context) (UpdateCheck, error) {
	if !UpdatesSupported() {
		return UpdateCheck{}, errors.New("sing-box repository updates require Linux amd64 or arm64")
	}
	var release githubRelease
	if err := readReleases(ctx, "/latest", &release); err != nil {
		return UpdateCheck{}, err
	}
	bundle, ok := release.bundle(runtime.GOARCH)
	if !ok || release.Prerelease {
		return UpdateCheck{}, errors.New("the latest stable sing-box release has no verified build for this server")
	}
	installed, source, _ := InstalledVersion(ctx)
	return UpdateCheck{installed, release.Tag, bundle.Name, source != installedSource}, nil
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

type bundleRecord struct {
	Tag     string
	Archive string
	Files   map[string]string
}

func validDigest(digest string) bool {
	b, err := hex.DecodeString(digest)
	return err == nil && len(b) == sha256.Size && hex.EncodeToString(b) == digest
}

func readForkManifest(open func(string) (io.ReadCloser, error), tag, arch string) (bundleRecord, error) {
	sums, err := readSmall(open, "SHA256SUMS", 16<<10)
	if err != nil {
		return bundleRecord{}, err
	}
	sig, err := readSmall(open, "SHA256SUMS.sig", 1<<10)
	if err != nil {
		return bundleRecord{}, err
	}
	key, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return bundleRecord{}, errors.New("invalid BackPack release verification key")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(key, app.ReleaseSignedMessage("sing-box/"+tag, sums), raw) {
		return bundleRecord{}, errors.New("invalid sing-box release signature")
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
		if !validDigest(digest) || digests[name] != "" {
			return bundleRecord{}, fmt.Errorf("invalid checksum for %s", name)
		}
		digests[name] = digest
	}
	for _, name := range []string{asset, releaseFiles[0].name, releaseFiles[1].name} {
		if digests[name] == "" {
			return bundleRecord{}, fmt.Errorf("missing checksum for %s", name)
		}
	}
	archive := digests[asset]
	delete(digests, asset)
	return bundleRecord{tag, archive, digests}, nil
}

func fileDigest(dir, arch string, file releaseFile) (string, error) {
	path := filepath.Join(dir, file.name)
	st, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm() != file.mode || st.Size() < 64 || st.Size() > file.size {
		return "", fmt.Errorf("invalid sing-box bundle member %s", file.name)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var header [20]byte
	machine := map[string]byte{"amd64": 62, "arm64": 183}[arch]
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return "", err
	}
	if machine == 0 || string(header[:6]) != "\x7fELF\x02\x01" || header[18] != machine || header[19] != 0 {
		return "", fmt.Errorf("%s is not a Linux %s ELF file", file.name, arch)
	}
	h := sha256.New()
	h.Write(header[:])
	if _, err := io.Copy(h, io.LimitReader(f, file.size+1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func activeVersion(root, arch string) (version, source string, err error) {
	path := entry(root, arch)
	st, err := os.Lstat(path)
	if err != nil {
		return "", "", err
	}
	if st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 {
		return "", "", nil
	}
	if st.Mode()&os.ModeSymlink == 0 {
		return "", "", errors.New("invalid sing-box executable")
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", "", err
	}
	parts := strings.Split(target, string(filepath.Separator))
	if len(parts) != 4 || parts[0] != ".." || parts[3] != "sing-box" || !revisionPattern.MatchString(parts[2]) {
		return "", "", errors.New("invalid sing-box release link")
	}
	tag, ok := strings.CutPrefix(parts[1], "release-"+arch+"-")
	if !ok || len(tag) > 64 || !tagPattern.MatchString(tag) {
		return "", "", errors.New("invalid sing-box release link")
	}
	dir := filepath.Join(root, parts[1], parts[2])
	open := func(name string) (io.ReadCloser, error) { return os.Open(filepath.Join(dir, name)) }
	var record bundleRecord
	source = installedSource
	body, err := readSmall(open, "release.json", 4<<10)
	if errors.Is(err, os.ErrNotExist) {
		record, err = readForkManifest(open, tag, arch)
		source = forkSource
	} else if err == nil {
		err = json.Unmarshal(body, &record)
	}
	if err != nil {
		return "", "", fmt.Errorf("verify installed sing-box bundle: %v", err)
	}
	if record.Tag != tag || !validDigest(record.Archive) || !strings.HasPrefix(parts[2], record.Archive+"-") || !validDigest(record.Files["sing-box"]) {
		return "", "", errors.New("invalid sing-box release record")
	}
	for _, file := range releaseFiles {
		digest, err := fileDigest(dir, arch, file)
		want := record.Files[file.name]
		if file.name == "libcronet.so" && want == "" && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", "", fmt.Errorf("verify installed sing-box bundle: %v", err)
		}
		if digest != want {
			return "", "", fmt.Errorf("sing-box checksum mismatch for %s", file.name)
		}
	}
	return tag, source, nil
}

func RepositoryInstalled() bool {
	if !UpdatesSupported() {
		return false
	}
	_, source, err := activeVersion(helperRoot, runtime.GOARCH)
	return err == nil && source == installedSource
}

func InstalledVersion(ctx context.Context) (version, source string, err error) {
	if !UpdatesSupported() {
		return "", "", errors.New("sing-box requires Linux amd64 or arm64")
	}
	tag, source, err := activeVersion(helperRoot, runtime.GOARCH)
	if err != nil || tag != "" {
		return tag, source, err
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

func Install(ctx context.Context, version string, step func(string)) error {
	if !UpdatesSupported() || os.Geteuid() != 0 {
		return errors.New("sing-box repository updates require root on Linux amd64 or arm64")
	}
	tag, err := NormalizeTag(version)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	installMu.Lock()
	defer installMu.Unlock()
	if active, source, err := activeVersion(helperRoot, runtime.GOARCH); err == nil && active == tag && source == installedSource {
		return nil
	}
	return downloadAndActivate(ctx, helperRoot, runtime.GOARCH, tag, step)
}

func downloadAndActivate(ctx context.Context, root, arch, tag string, step func(string)) error {
	step("Looking up " + tag)
	var release githubRelease
	if err := readReleases(ctx, "/tags/"+tag, &release); err != nil {
		return err
	}
	bundle, ok := release.bundle(arch)
	if !ok || release.Tag != tag {
		return fmt.Errorf("%s has no official sing-box build with a SHA-256 checksum for %s", tag, arch)
	}
	digest := strings.TrimPrefix(bundle.Digest, "sha256:")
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

	step("Downloading " + tag)
	resp, err := request(ctx, "https://github.com"+releasePath+"/download/"+tag+"/"+bundle.Name)
	if err != nil {
		return err
	}
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(raw, hash), io.LimitReader(resp.Body, bundle.Size+1))
	resp.Body.Close()
	if err != nil {
		return err
	}
	if size != bundle.Size || hex.EncodeToString(hash.Sum(nil)) != digest {
		return errors.New("sing-box archive failed its size or SHA-256 check")
	}

	step("Verifying " + tag)
	if _, err := raw.Seek(0, io.SeekStart); err != nil {
		return err
	}
	files, err := unpack(raw, dir, tag, arch)
	if err != nil {
		return err
	}
	if err := checkVersion(ctx, filepath.Join(dir, "sing-box"), tag); err != nil {
		return err
	}
	body, err := json.Marshal(bundleRecord{tag, digest, files})
	if err != nil {
		return err
	}
	if err := app.WriteFileAtomic(filepath.Join(dir, "release.json"), body, 0644); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0755); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := activate(root, arch, dir); err != nil {
		return err
	}
	active = true
	return nil
}

func checkVersion(ctx context.Context, binary, tag string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "version")
	cmd.WaitDelay = time.Second
	body, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("run downloaded sing-box: %w", err)
	}
	line, _, _ := strings.Cut(string(body), "\n")
	v, ok := strings.CutPrefix(line, "sing-box version ")
	if !ok || "v"+strings.TrimPrefix(strings.TrimSpace(v), "v") != tag {
		return fmt.Errorf("the downloaded executable did not report sing-box %s", tag)
	}
	return nil
}

func unpack(archive io.Reader, dir, tag, arch string) (map[string]string, error) {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	limit := &io.LimitedReader{R: gz, N: maxUnpacked}
	reader := tar.NewReader(limit)
	expected := make(map[string]releaseFile, len(releaseFiles))
	files := make(map[string]string, len(releaseFiles))
	for _, file := range releaseFiles {
		expected[archiveStem(tag, arch)+"/"+file.name] = file
	}
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		file, needed := expected[header.Name]
		if !needed {
			continue
		}
		if files[file.name] != "" || header.Typeflag != tar.TypeReg || header.Size < 64 || header.Size > file.size {
			return nil, fmt.Errorf("invalid sing-box bundle member %s", file.name)
		}
		if err := extract(dir, file, reader); err != nil {
			return nil, err
		}
		digest, err := fileDigest(dir, arch, file)
		if err != nil {
			return nil, err
		}
		files[file.name] = digest
	}
	if limit.N == 0 || files["sing-box"] == "" {
		return nil, errors.New("incomplete or oversized sing-box bundle")
	}
	return files, nil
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
