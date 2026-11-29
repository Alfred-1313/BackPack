package daggerconnect

import (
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

	"github.com/backpack/backpack/internal/app"
)

const (
	freeRoot    = "/usr/local/lib/backpack/helpers/daggerconnect"
	releaseRepo = "Alfred-1313/DaggerConnect"
	releaseAPI  = "https://api.github.com/repos/" + releaseRepo + "/releases"
	freeAsset   = "DaggerConnect-free-linux-amd64"
	tokenFile   = "/etc/backpack-credentials/dagger-github.token"
)

var (
	freeTag       = regexp.MustCompile(`^v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}-free$`)
	githubToken   = regexp.MustCompile(`^github_pat_[A-Za-z0-9_]{20,250}$`)
	releaseClient = &http.Client{
		Timeout: 90 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 1 || req.URL.Scheme != "https" ||
				(req.URL.Host != "release-assets.githubusercontent.com" && req.URL.Host != "objects.githubusercontent.com") ||
				via[0].Header.Get("Accept") != "application/octet-stream" {
				return errors.New("unexpected redirect from GitHub")
			}
			req.Header.Del("Authorization")
			return nil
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

func ReleaseAccessPath() string {
	if path := os.Getenv("BP_DAGGER_GITHUB_TOKEN_FILE"); path != "" {
		return path
	}
	return tokenFile
}

func SaveReleaseAccess(ctx context.Context, body []byte) error {
	if !ForkUpdatesSupported() || os.Geteuid() != 0 {
		return errors.New("setting DaggerConnect access requires root on Linux amd64")
	}
	token := strings.TrimSpace(string(body))
	if !githubToken.MatchString(token) {
		return errors.New("use a fine-grained GitHub token with Contents read access to Alfred-1313/DaggerConnect")
	}
	if _, err := fetchRelease(ctx, token, "/latest"); err != nil {
		return err
	}
	path := ReleaseAccessPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return app.WriteFileAtomic(path, []byte(token+"\n"), 0600)
}

func readReleaseToken(path string) (string, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("DaggerConnect uses a private GitHub repository. Configure read-only GitHub access on this server first.")
	}
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 1024 {
		return "", errors.New("the GitHub token file must be a private regular file with permissions 0600")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("could not read the DaggerConnect GitHub token file")
	}
	token := strings.TrimSpace(string(body))
	if !githubToken.MatchString(token) {
		return "", errors.New("use a fine-grained GitHub token with Contents read access to Alfred-1313/DaggerConnect")
	}
	return token, nil
}

type freeRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"assets"`
}

func fetchReleaseFile(ctx context.Context, token, resource, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseAPI+resource, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	res, err := releaseClient.Do(req)
	if err != nil {
		return nil, errors.New("could not reach GitHub for the DaggerConnect release")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return nil, errors.New("GitHub denied access or the DaggerConnect release is missing; check the release tag and token access")
	default:
		return nil, fmt.Errorf("DaggerConnect release request returned HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("could not read the complete DaggerConnect release file")
	}
	return data, nil
}

func fetchRelease(ctx context.Context, token, resource string) (freeRelease, error) {
	body, err := fetchReleaseFile(ctx, token, resource, "application/vnd.github+json", 1<<20)
	var release freeRelease
	if err != nil {
		return release, err
	}
	if err := json.Unmarshal(body, &release); err != nil || release.Draft || release.Prerelease || !freeTag.MatchString(release.Tag) {
		return release, errors.New("GitHub did not return a stable DaggerConnect Free release")
	}
	return release, nil
}

func (release freeRelease) asset(name string) (string, error) {
	for _, item := range release.Assets {
		if item.Name == name && item.ID > 0 && item.State == "uploaded" {
			return fmt.Sprintf("/assets/%d", item.ID), nil
		}
	}
	return "", fmt.Errorf("DaggerConnect %s is missing %s", release.Tag, name)
}

func CheckUpdate(ctx context.Context) (UpdateCheck, error) {
	if !ForkUpdatesSupported() {
		return UpdateCheck{}, errors.New("DaggerConnect Free updates require Linux amd64")
	}
	token, err := readReleaseToken(ReleaseAccessPath())
	if err != nil {
		return UpdateCheck{}, err
	}
	release, err := fetchRelease(ctx, token, "/latest")
	if err != nil {
		return UpdateCheck{}, err
	}
	for _, name := range []string{freeAsset, "SHA256SUMS", "SHA256SUMS.sig"} {
		if _, err := release.asset(name); err != nil {
			return UpdateCheck{}, err
		}
	}
	version, managed := InstalledFreeVersion()
	return UpdateCheck{version, release.Tag, freeAsset, !managed}, nil
}

func releaseDigest(tag string, sums, signature []byte) (string, error) {
	public, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(public) != ed25519.PublicKeySize {
		return "", errors.New("invalid BackPack release verification key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signature)))
	if err != nil || !ed25519.Verify(public, app.ReleaseSignedMessage("daggerconnect/"+tag, sums), sig) {
		return "", errors.New("invalid DaggerConnect release signature")
	}
	fields := strings.Fields(string(sums))
	if len(fields) != 2 || fields[1] != freeAsset {
		return "", errors.New("DaggerConnect release must list one amd64 executable")
	}
	hash, err := hex.DecodeString(fields[0])
	if err != nil || len(hash) != sha256.Size {
		return "", errors.New("invalid DaggerConnect release checksum")
	}
	return hex.EncodeToString(hash), nil
}

func InstallUpdate(ctx context.Context, tag string) error {
	if !ForkUpdatesSupported() || os.Geteuid() != 0 {
		return errors.New("DaggerConnect Free updates require root on Linux amd64")
	}
	if UpdateCommand(tag) == "" {
		return errors.New("invalid DaggerConnect Free release tag")
	}
	if _, active := activeFreeCore(); active == tag {
		return nil
	}
	token, err := readReleaseToken(ReleaseAccessPath())
	if err != nil {
		return err
	}
	return downloadAndActivate(ctx, freeRoot, token, tag)
}

func downloadAndActivate(ctx context.Context, root, token, tag string) error {
	release, err := fetchRelease(ctx, token, "/tags/"+tag)
	if err != nil {
		return err
	}
	if release.Tag != tag {
		return errors.New("GitHub returned a different DaggerConnect release")
	}

	download := func(name string, limit int64) ([]byte, error) {
		path, err := release.asset(name)
		if err != nil {
			return nil, err
		}
		return fetchReleaseFile(ctx, token, path, "application/octet-stream", limit)
	}
	sums, err := download("SHA256SUMS", 16<<10)
	if err != nil {
		return err
	}
	signature, err := download("SHA256SUMS.sig", 1<<10)
	if err != nil {
		return err
	}
	digest, err := releaseDigest(tag, sums, signature)
	if err != nil {
		return err
	}
	binary, err := download(freeAsset, 48<<20)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(binary)) != digest || len(binary) < 64 ||
		string(binary[:6]) != "\x7fELF\x02\x01" || binary[18] != 62 || binary[19] != 0 {
		return errors.New("DaggerConnect release is not the verified Linux amd64 executable")
	}
	return installVerifiedRelease(root, tag, binary, sums, signature, digest)
}

func installVerifiedRelease(root, tag string, binary, sums, signature []byte, digest string) error {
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
		{"DaggerConnect", binary, 0755},
		{"SHA256SUMS", sums, 0644},
		{"SHA256SUMS.sig", signature, 0644},
	} {
		if err := app.WriteFileAtomic(filepath.Join(staged, file.name), file.body, file.mode); err != nil {
			return err
		}
	}
	// The staged parent is private until all three files are complete.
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
	digest, err := releaseDigest(tag, sums, signature)
	if err != nil {
		return "", err
	}
	binary := filepath.Join(dir, "DaggerConnect")
	st, err := os.Lstat(binary)
	if err != nil || !st.Mode().IsRegular() || st.Size() < 64 || st.Size() > 48<<20 {
		return "", errors.New("unexpected DaggerConnect executable")
	}
	return digest, checkLauncher(binary, launcherRelease{"DaggerConnect", digest, st.Size()})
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
	if ForkUpdatesSupported() && checkLauncher(FreeCorePath, launcherRelease{"DaggerConnect", FreeSHA256, 15487184}) == nil {
		return FreeVersion, false
	}
	return "", false
}
