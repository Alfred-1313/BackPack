package manage

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/app"
)

func TestReleaseCatalogueFiltersAndOrders(t *testing.T) {
	const assets = `[{"name":"linux.tar.gz","state":"uploaded"},{"name":"SHA256SUMS","state":"uploaded"},{"name":"SHA256SUMS.sig","state":"uploaded"}]`
	body := fmt.Sprintf(`[
		{"tag_name":"v2.0.8","assets":%[1]s},
		{"tag_name":"v2.0.11","assets":%[1]s},
		{"tag_name":"v2.0.8","assets":%[1]s},
		{"tag_name":"v2.1.0","assets":%[1]s},
		{"tag_name":"v2.0.12-rc1","assets":%[1]s},
		{"tag_name":"v2.0.13","prerelease":true,"assets":%[1]s},
		{"tag_name":"v2.0.14","draft":true,"assets":%[1]s},
		{"tag_name":"v2.0.15","assets":[{"name":"linux.tar.gz","state":"uploaded"}]}
	]`, assets)
	out, err := readUpdateReleases(strings.NewReader(body), "linux.tar.gz", "v2.0.11")
	if err != nil || out.Current != "v2.0.11" || !slices.Equal(out.Tags, []string{"v2.1.0", "v2.0.11", "v2.0.8"}) {
		t.Fatalf("catalogue = %+v, %v", out, err)
	}
}

func TestReleasePinVerifiesBothVersions(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	oldKey, oldTransport := app.ReleasePublicKey, http.DefaultTransport
	t.Cleanup(func() { app.ReleasePublicKey, http.DefaultTransport = oldKey, oldTransport })
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(pub)
	for _, tag := range []string{"v2.0.79", "v2.0.80"} {
		archive := []byte("archive for " + tag)
		sums := []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), app.AssetName()))
		signature := base64.StdEncoding.EncodeToString(ed25519.Sign(key, app.ReleaseSignedMessage(tag, sums)))
		pin := releasePin{tag: tag, manifest: fmt.Sprintf("%x", sha256.Sum256(sums))}
		decoded, err := parseReleaseToken(pin.token())
		if err != nil || decoded != pin {
			t.Fatalf("release token did not round trip: %+v, %v", decoded, err)
		}
		http.DefaultTransport = releaseCheckTransport(func(r *http.Request) (*http.Response, error) {
			prefix := "/Alfred-1313/BackPack/releases/download/" + tag + "/"
			name, ok := strings.CutPrefix(r.URL.Path, prefix)
			if !ok {
				t.Fatalf("not downloading selected tag: %s", r.URL.Path)
			}
			var body string
			switch name {
			case app.AssetName():
				body = string(archive)
			case "SHA256SUMS":
				body = string(sums)
			case sigAssetName:
				body = signature
			default:
				t.Fatalf("unexpected asset: %s", name)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		})
		report := updateReporter{log: func(string) {}}
		if _, got, err := downloadVerifiedUpdate(decoded, t.TempDir(), report); err != nil || got != pin.manifest {
			t.Fatalf("%s could not verify the pinned archive: %q, %v", tag, got, err)
		}
		decoded.manifest = strings.Repeat("0", 64)
		if _, _, err := downloadVerifiedUpdate(decoded, t.TempDir(), report); err == nil || !strings.Contains(err.Error(), "does not match the token") {
			t.Fatalf("changed checksum pin accepted: %v", err)
		}
		signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, app.ReleaseSignedMessage("v2.0.11", sums)))
		if _, _, err := downloadVerifiedUpdate(pin, t.TempDir(), report); err == nil {
			t.Fatal("accepted a signature for a different version")
		}
	}
	if _, err := parseReleaseToken(releaseTokenPrefix + "../v2.0.79/" + strings.Repeat("0", 64)); err == nil {
		t.Fatal("accepted a non-version path")
	}
}
