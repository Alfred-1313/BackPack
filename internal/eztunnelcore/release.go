package eztunnelcore

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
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
	Label      = "EZTunnel"
	Repository = "Alfred-1313/EZTunnel"
	dir        = "/usr/local/lib/backpack/helpers/eztunnel"
	engine     = "eztunnel"
	releaseURL = "https://github.com/" + Repository + "/releases"
	maxAsset   = 32 << 20
	archive    = "eztunnel-linux-x86_64.tar.gz"
	member     = "eztunnel-linux/bin/eztunnel"

	// The original v0.13.0 manifest covers the standalone binary. Pin the
	// official archive for that release as well. Later manifests may sign it.
	archiveV0130   = "6837598e2522cedf4a8bb88b01c57ef9b66cb6af1ca40c044c2670a686b3469f"
	InstallTimeout = 6 * time.Minute
)

var (
	tagPattern = regexp.MustCompile(`^v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)
	installMu  sync.Mutex
	assets     = [...]string{engine}
	client     = &http.Client{Timeout: 4 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) <= 5 && r.URL.Scheme == "https" && r.URL.User == nil {
			switch r.URL.Host {
			case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
		}
		return errors.New("unexpected redirect for EZTunnel release")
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
	return "sudo backpack eztunnel update " + tag
}

func request(ctx context.Context, transport *http.Client, url string, limit int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	return assetfetch.Do(transport, req, limit)
}

func CheckUpdate(ctx context.Context) (Release, error) {
	if !Supported() {
		return Release{}, errors.New("EZTunnel requires Linux amd64")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := request(ctx, client, releaseURL+"/latest", maxAsset)
	if err != nil {
		return Release{}, err
	}
	defer res.Body.Close()
	tag, ok := strings.CutPrefix(res.Request.URL.Path, "/"+Repository+"/releases/tag/")
	if res.StatusCode != http.StatusOK || res.Request.URL.Host != "github.com" || !ok || !tagPattern.MatchString(tag) {
		return Release{}, fmt.Errorf("could not find a stable EZTunnel release in %s", Repository)
	}
	installed, _ := InstalledVersion()
	return Release{installed, tag, engine}, nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(body)) > limit {
		return nil, errors.New("EZTunnel release asset exceeds its size limit")
	}
	return body, err
}

func download(ctx context.Context, tag, name string, limit int64) ([]byte, error) {
	url := releaseURL + "/download/" + tag + "/" + name
	httpClient := client
	if limit < maxAsset {
		metadata := *client
		metadata.Timeout = 20 * time.Second
		httpClient = &metadata
	}
	data, err := fetchReleaseFile(ctx, httpClient, url, limit)
	if err != nil {
		return nil, fmt.Errorf("download EZTunnel %s %s: %w", tag, name, err)
	}
	return data, nil
}

func fetchReleaseFile(ctx context.Context, transport *http.Client, url string, limit int64) ([]byte, error) {
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		res, err := request(ctx, transport, url, limit)
		if err == nil {
			if res.StatusCode == http.StatusOK {
				data, readErr := readLimited(res.Body, limit)
				res.Body.Close()
				if readErr == nil {
					return data, nil
				}
				err = readErr
			} else {
				status := res.StatusCode
				res.Body.Close()
				err = fmt.Errorf("HTTP %d", status)
				switch status {
				case 618, http.StatusForbidden, http.StatusRequestTimeout, http.StatusBadGateway,
					http.StatusServiceUnavailable, http.StatusGatewayTimeout:
					last = err
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					url = fmt.Sprintf("%s?backpack=%d", strings.SplitN(url, "?", 2)[0], time.Now().UnixNano())
					continue
				default:
					return nil, err
				}
			}
		}
		last = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var networkErr net.Error
		if !(errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
			errors.As(err, &networkErr) && networkErr.Timeout()) {
			break
		}
	}
	return nil, last
}

func readFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimited(f, limit)
}

func digests(tag string, sums, signed []byte) (map[string]string, error) {
	pub, keyErr := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	sig, sigErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signed)))
	if keyErr != nil || len(pub) != ed25519.PublicKeySize || sigErr != nil ||
		!ed25519.Verify(pub, app.ReleaseSignedMessage("eztunnel/"+tag, sums), sig) {
		return nil, errors.New("invalid EZTunnel release signature")
	}
	result := make(map[string]string)
	for line := range strings.SplitSeq(strings.TrimSpace(string(sums)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || result[fields[1]] != "" {
			return nil, errors.New("invalid EZTunnel checksum manifest")
		}
		hash, err := hex.DecodeString(fields[0])
		if err != nil || len(hash) != sha256.Size {
			return nil, errors.New("invalid EZTunnel asset checksum")
		}
		result[fields[1]] = hex.EncodeToString(hash)
	}
	for _, name := range assets {
		if result[name] == "" {
			return nil, fmt.Errorf("EZTunnel release is missing %s", name)
		}
	}
	return result, nil
}

func checkBytes(name string, data []byte, want string) error {
	if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		return fmt.Errorf("EZTunnel checksum mismatch for %s", name)
	}
	if name == engine && (len(data) < 64 || string(data[:6]) != "\x7fELF\x02\x01" || data[18] != 62 || data[19] != 0) {
		return errors.New("EZTunnel engine is not a Linux amd64 binary")
	}
	return nil
}

func unpackEngine(data []byte) ([]byte, error) {
	compressed, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer compressed.Close()
	files := tar.NewReader(io.LimitReader(compressed, maxAsset+(16<<20)))
	for {
		header, err := files.Next()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("EZTunnel binary is missing from the release archive")
		}
		if err != nil {
			return nil, err
		}
		if header.Name == member {
			if header.Typeflag != tar.TypeReg || header.Size < 64 || header.Size > maxAsset {
				return nil, errors.New("invalid EZTunnel binary in the release archive")
			}
			return readLimited(files, maxAsset)
		}
	}
}

func downloadEngine(ctx context.Context, tag string, expected map[string]string) ([]byte, error) {
	digest := expected[archive]
	if digest == "" && tag == "v0.13.0" {
		digest = archiveV0130
	}
	if digest == "" {
		return download(ctx, tag, engine, maxAsset)
	}
	data, err := download(ctx, tag, archive, maxAsset)
	if err != nil {
		return nil, err
	}
	if err := checkBytes(archive, data, digest); err != nil {
		return nil, err
	}
	return unpackEngine(data)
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
	expected, err := digests(tag, sums, sig)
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
			return fmt.Errorf("EZTunnel asset %s is not a protected executable", name)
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
		return "", errors.New("EZTunnel requires Linux amd64")
	}
	current, err := readFile(filepath.Join(dir, "active-amd64"), 64)
	if err != nil {
		return "", err
	}
	tag := strings.TrimSpace(string(current))
	if !tagPattern.MatchString(tag) {
		return "", errors.New("invalid installed EZTunnel tag")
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
		return errors.New("EZTunnel installation requires root on Linux amd64")
	}
	if !tagPattern.MatchString(tag) {
		return errors.New("invalid EZTunnel release tag")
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
	expected, err := digests(tag, sums, sig)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	body, err := downloadEngine(ctx, tag, expected)
	if err != nil {
		return err
	}
	if err := checkBytes(engine, body, expected[engine]); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, engine), body, 0755); err != nil {
		return err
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
			return fmt.Errorf("activate EZTunnel %s: %w", tag, err)
		}
	}
	return app.WriteFileAtomic(filepath.Join(dir, "active-amd64"), []byte(tag+"\n"), 0644)
}
