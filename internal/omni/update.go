package omni

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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

const releasePath = "/Alfred-1313/OmniTunnel/releases"
const releaseURL = "https://github.com" + releasePath
const releaseAsset = "omnitunnel-linux-amd64.tar.gz"
const bundledRelease = "v0.1.0"

var releaseTag = regexp.MustCompile(`^v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$`)
var releaseHTTP = &http.Client{Timeout: 90 * time.Second}

type UpdateCheck struct {
	Installed string `json:"installed"`
	Latest    string `json:"latest"`
	Asset     string `json:"asset"`
}

func ForkUpdatesSupported() bool { return runtime.GOOS == "linux" && runtime.GOARCH == "amd64" }

func InstalledVersion() (version, source string) {
	if _, tag := activeRelease(helperRoot); tag != "" {
		return tag, "Installed from Alfred-1313/OmniTunnel"
	}
	if ForkUpdatesSupported() && Bundled() {
		return bundledRelease, "Alfred-1313/OmniTunnel · included in BackPack"
	}
	if rev := InstalledRevision(); rev != "" {
		return "Revision " + rev[:7], "Included in BackPack"
	}
	return "", "Not installed"
}

func CheckUpdate(ctx context.Context) (UpdateCheck, error) {
	if !ForkUpdatesSupported() {
		return UpdateCheck{}, fmt.Errorf("OmniTunnel fork updates require Linux amd64")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL+"/latest", nil)
	if err != nil {
		return UpdateCheck{}, err
	}
	res, err := releaseHTTP.Do(req)
	if err != nil {
		return UpdateCheck{}, err
	}
	defer res.Body.Close()
	u := res.Request.URL
	tag, ok := strings.CutPrefix(u.Path, releasePath+"/tag/")
	if res.StatusCode != http.StatusOK || u.Scheme != "https" || u.Host != "github.com" || !ok || !releaseTag.MatchString(tag) {
		return UpdateCheck{}, fmt.Errorf("could not find a stable Release in Alfred-1313/OmniTunnel")
	}
	installed, _ := InstalledVersion()
	return UpdateCheck{installed, tag, releaseAsset}, nil
}

func UpdateCommand(tag string) string {
	if !releaseTag.MatchString(tag) {
		return ""
	}
	return "sudo backpack omni update " + tag
}

// InstallBundledRelease installs the fork package pinned by this BackPack build.
// An independently updated installation takes precedence on upgrades.
func InstallBundledRelease(ctx context.Context) error {
	if !ForkUpdatesSupported() || os.Geteuid() != 0 {
		return fmt.Errorf("OmniTunnel fork installation requires root on Linux amd64")
	}
	if _, installed := activeRelease(helperRoot); installed != "" {
		return nil
	}
	if !Bundled() {
		return InstallUpdate(ctx, bundledRelease)
	}
	archive, err := payloadFS.ReadFile(bundleName())
	if err != nil {
		return err
	}
	return activateRelease(helperRoot, bundledRelease, archive)
}

func activeRelease(root string) (manager, tag string) {
	if !ForkUpdatesSupported() {
		return "", ""
	}
	target, err := os.Readlink(filepath.Join(root, "active-amd64"))
	if err != nil {
		return "", ""
	}
	tag, ok := strings.CutPrefix(target, "release-amd64-")
	if !ok || !releaseTag.MatchString(tag) {
		return "", ""
	}
	dir := filepath.Join(root, target)
	if !verifiedBundleDir(dir) {
		return "", ""
	}
	return filepath.Join(dir, "manager"), tag
}

func releaseFile(ctx context.Context, tag, asset string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL+"/download/"+tag+"/"+asset, nil)
	if err != nil {
		return nil, err
	}
	res, err := assetfetch.Do(releaseHTTP, req, limit)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OmniTunnel %s returned HTTP %d for %s", tag, res.StatusCode, asset)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("OmniTunnel release file %s exceeds its size limit", asset)
	}
	return data, nil
}

func signedAssetDigest(tag string, sums, signature []byte) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(app.ReleasePublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("the OmniTunnel release verification key is invalid")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signature)))
	if err != nil || !ed25519.Verify(key, app.ReleaseSignedMessage("omnitunnel/"+tag, sums), sig) {
		return nil, fmt.Errorf("the OmniTunnel %s release signature is invalid", tag)
	}
	var digest []byte
	for line := range strings.Lines(string(sums)) {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[1] != releaseAsset {
			continue
		}
		if digest != nil {
			return nil, fmt.Errorf("the OmniTunnel release lists the archive more than once")
		}
		digest, err = hex.DecodeString(fields[0])
		if err != nil || len(digest) != sha256.Size {
			return nil, fmt.Errorf("the OmniTunnel release archive checksum is invalid")
		}
	}
	if digest == nil {
		return nil, fmt.Errorf("the OmniTunnel release archive checksum is missing")
	}
	return digest, nil
}

// InstallUpdate keeps each verified release in its own directory. Selecting it
// is atomic, and running services can continue using their existing bundle.
func InstallUpdate(ctx context.Context, tag string) error {
	if UpdateCommand(tag) == "" {
		return fmt.Errorf("invalid OmniTunnel release tag")
	}
	if !ForkUpdatesSupported() || os.Geteuid() != 0 {
		return fmt.Errorf("OmniTunnel fork updates require root on Linux amd64")
	}
	if _, active := activeRelease(helperRoot); active == tag {
		return nil
	}
	sums, err := releaseFile(ctx, tag, "SHA256SUMS", 16<<10)
	if err != nil {
		return err
	}
	sig, err := releaseFile(ctx, tag, "SHA256SUMS.sig", 1<<10)
	if err != nil {
		return err
	}
	digest, err := signedAssetDigest(tag, sums, sig)
	if err != nil {
		return err
	}
	archive, err := releaseFile(ctx, tag, releaseAsset, 48<<20)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(archive)
	if !bytes.Equal(hash[:], digest) {
		return fmt.Errorf("the OmniTunnel %s archive checksum does not match", tag)
	}
	return activateRelease(helperRoot, tag, archive)
}

func activateRelease(root, tag string, archive []byte) error {
	if err := ensureBundleRoot(root); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, ".release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	payload := filepath.Join(stage, "payload")
	if err := os.Mkdir(payload, 0755); err != nil {
		return err
	}
	if err := unpackBundle(payload, bytes.NewReader(archive)); err != nil {
		return err
	}
	name := "release-amd64-" + tag
	final := filepath.Join(root, name)
	if err := os.Rename(payload, final); err != nil && !verifiedBundleDir(final) {
		return err
	}
	pointer := filepath.Join(stage, "active")
	if err := os.Symlink(name, pointer); err != nil {
		return err
	}
	return os.Rename(pointer, filepath.Join(root, "active-amd64"))
}
