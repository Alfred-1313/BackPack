package waterwall

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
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
	"github.com/backpack/backpack/internal/assetfetch"
)

const Repository = "Alfred-1313/WaterWall"
const releasePath = "/" + Repository + "/releases"
const releasesURL = "https://github.com" + releasePath
const updateTokenPrefix = "ww1."

var releaseTag = regexp.MustCompile("^v[0-9]{1,6}\\.[0-9]{1,6}\\.[0-9]{1,6}$")
var sha256Hex = regexp.MustCompile("^[0-9a-f]{64}$")
var releaseClient = &http.Client{
	Timeout: 60 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) <= 5 && req.URL.Scheme == "https" && req.URL.User == nil {
			switch req.URL.Host {
			case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
				return nil
			}
		}
		return fmt.Errorf("unexpected redirect from the WaterWall release repository")
	},
}

type UpdateCheck struct {
	Installed    string `json:"installed"`
	Latest       string `json:"latest"`
	Asset        string `json:"asset"`
	NeedsInstall bool   `json:"needsInstall,omitempty"`
}

func UpdatesSupported() bool { return runtime.GOOS == "linux" && runtime.GOARCH == "amd64" }

func CheckUpdate(ctx context.Context) (UpdateCheck, error) {
	if !UpdatesSupported() {
		return UpdateCheck{}, fmt.Errorf("WaterWall updates require Linux amd64")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	res, err := releaseGET(ctx, releasesURL+"/latest")
	if err != nil {
		return UpdateCheck{}, err
	}
	defer res.Body.Close()
	u := res.Request.URL
	tag, ok := strings.CutPrefix(u.Path, releasePath+"/tag/")
	if u.Scheme != "https" || u.Host != "github.com" || !ok || !validUpdateTag(tag) {
		return UpdateCheck{}, fmt.Errorf("could not find a regular WaterWall release in %s", Repository)
	}
	installed, fromRepository := InstalledVersionSource(true)
	return UpdateCheck{installed, tag, compatible.name + ".zip", !fromRepository || !Protocol17Installed()}, nil
}

func validUpdateTag(tag string) bool {
	return releaseTag.MatchString(tag) && tag != Protocol17Version
}

func UpdateCommand(tag string) string {
	if !validUpdateTag(tag) {
		return ""
	}
	return "sudo backpack waterwall update '" + updateTokenPrefix + tag + "'"
}

func UpdateTag(token string) (string, error) {
	tag, ok := strings.CutPrefix(token, updateTokenPrefix)
	if !ok || UpdateCommand(tag) == "" {
		return "", fmt.Errorf("invalid WaterWall update token")
	}
	return tag, nil
}

type installedRelease struct {
	Tag       string `json:"tag"`
	SHA256    string `json:"sha256"`
	Manifest  string `json:"manifest,omitempty"`
	Signature string `json:"signature,omitempty"`
}

func (b build) activeFile() string {
	return filepath.Join(coreDir, "active-"+b.name+".json")
}

func installedBuild(fallback build) (file, version string, fromRepository bool, err error) {
	if info, err := os.Lstat(fallback.activeFile()); err == nil && info.Mode().IsRegular() && info.Size() <= 20<<10 {
		if raw, err := os.ReadFile(fallback.activeFile()); err == nil {
			var active installedRelease
			if json.Unmarshal(raw, &active) == nil && validUpdateTag(active.Tag) && sha256Hex.MatchString(active.SHA256) {
				signed := active.Manifest != "" || active.Signature != ""
				b := build{version: active.Tag, name: fallback.name, binaryHash: active.SHA256, repository: signed}
				if !signed || releaseMatchesBinary(b, active) {
					if file, err := b.verified(); err == nil {
						return file, b.version, signed, nil
					}
				}
			}
		}
	}
	file, err = fallback.verified()
	return file, fallback.version, false, err
}

func releaseMatchesBinary(b build, active installedRelease) bool {
	_, digest, err := releaseHashes(b, []byte(active.Manifest), []byte(active.Signature))
	return err == nil && digest == b.binaryHash
}

// InstallUpdate selects the release and the build for one side of the tunnel.
func InstallUpdate(ctx context.Context, tag string, iran bool, step func(string)) (string, error) {
	if !validUpdateTag(tag) {
		return "", fmt.Errorf("invalid WaterWall release tag")
	}
	if !UpdatesSupported() {
		return "", fmt.Errorf("WaterWall updates require Linux amd64")
	}
	installMu.Lock()
	defer installMu.Unlock()
	b := selectedBuild(iran, DefaultProtocol)
	if err := ensureProtocol17(ctx, step); err != nil {
		return "", err
	}
	return b.name + ".zip", installRepositoryBuild(ctx, b, tag, step)
}

// InstallLatest installs the compatible build for Iran, the standard build
// on capable hosts, and the pinned Protocol 17 helper for both roles.
func InstallLatest(ctx context.Context, step func(string)) error {
	check, err := CheckUpdate(ctx)
	if err != nil {
		return err
	}
	installMu.Lock()
	defer installMu.Unlock()
	if err := installRepositoryBuild(ctx, compatible, check.Latest, step); err != nil {
		return err
	}
	if standardCPU() {
		if err := installRepositoryBuild(ctx, standard, check.Latest, step); err != nil {
			return err
		}
	}
	return ensureProtocol17(ctx, step)
}

func ensureProtocol17(ctx context.Context, step func(string)) error {
	if Protocol17Installed() {
		return nil
	}
	return installRepositoryBuild(ctx, protocol17, Protocol17Version, step)
}

func installRepositoryBuild(ctx context.Context, b build, tag string, step func(string)) error {
	helper := b == protocol17
	if !helper {
		if _, installed, managed, err := installedBuild(b); err == nil && managed && installed == tag {
			return nil
		}
	}
	b.version, b.repository = tag, !helper
	step("Verifying WaterWall release metadata from " + Repository)
	sums, err := releaseFile(ctx, tag, "SHA256SUMS", 16<<10)
	if err != nil {
		return err
	}
	sig, err := releaseFile(ctx, tag, "SHA256SUMS.sig", 1<<10)
	if err != nil {
		return err
	}
	b.archiveHash, b.binaryHash, err = releaseHashes(b, sums, sig)
	if err != nil {
		return err
	}
	if helper && (b.archiveHash != protocol17.archiveHash || b.binaryHash != protocol17.binaryHash) {
		return fmt.Errorf("WaterWall Protocol 17 helper does not match its pinned core")
	}
	step("Downloading and verifying " + b.name + ".zip")
	body, err := releaseFile(ctx, tag, b.name+".zip", maxCoreSize)
	if err != nil {
		return err
	}
	if _, err := b.unpack(body); err != nil {
		return err
	}
	if helper {
		return nil
	}
	active, err := json.Marshal(installedRelease{
		Tag: b.version, SHA256: b.binaryHash, Manifest: string(sums), Signature: string(sig),
	})
	if err != nil {
		return err
	}
	step("Activating WaterWall " + b.version)
	return app.WriteFileAtomic(b.activeFile(), active, 0644)
}

func releaseGET(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := assetfetch.Do(releaseClient, req, maxCoreSize)
	if err != nil {
		return nil, fmt.Errorf("could not reach the WaterWall releases in %s: %w", Repository, err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("WaterWall releases returned HTTP %d", res.StatusCode)
	}
	return res, nil
}

func releaseFile(ctx context.Context, tag, asset string, limit int64) ([]byte, error) {
	res, err := releaseGET(ctx, releasesURL+"/download/"+tag+"/"+asset)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("WaterWall release file %s exceeds its size limit", asset)
	}
	return body, nil
}

func releaseHashes(b build, sums, sig []byte) (archive, binary string, err error) {
	public, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(public) != ed25519.PublicKeySize {
		return "", "", fmt.Errorf("invalid BackPack release verification key")
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(public, app.ReleaseSignedMessage("waterwall/"+b.version, sums), signature) {
		return "", "", fmt.Errorf("invalid WaterWall release signature")
	}
	asset := b.name + ".zip"
	for line := range strings.Lines(string(sums)) {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 2 && fields[1] == asset:
			if archive != "" || !sha256Hex.MatchString(fields[0]) {
				return "", "", fmt.Errorf("invalid WaterWall archive checksum for %s", asset)
			}
			archive = fields[0]
		case len(fields) == 4 && fields[0] == "#" && fields[1] == "binary-sha256" && fields[2] == asset:
			if binary != "" || !sha256Hex.MatchString(fields[3]) {
				return "", "", fmt.Errorf("invalid WaterWall executable checksum for %s", asset)
			}
			binary = fields[3]
		}
	}
	if archive == "" || binary == "" {
		return "", "", fmt.Errorf("WaterWall release is missing checksums for %s", asset)
	}
	return archive, binary, nil
}
