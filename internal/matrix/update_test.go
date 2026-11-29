package matrix

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/app"
)

type releaseTransportFunc func(*http.Request) (*http.Response, error)

func (f releaseTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMatrixReleaseDownloadAndActivation(t *testing.T) {
	const tag = "v1.0.37"
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, client := app.ReleasePublicKey, releaseClient
	t.Cleanup(func() { app.ReleasePublicKey, releaseClient = key, client })
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(public)

	binary := make([]byte, 128)
	copy(binary, "\x7fELF\x02\x01")
	binary[18] = 62
	sums := fmt.Sprintf("%x  %s\n", sha256.Sum256(binary), releaseAsset)
	signed := base64.StdEncoding.EncodeToString(ed25519.Sign(private, app.ReleaseSignedMessage("matrix/"+tag, []byte(sums))))
	corrupt := false
	releaseClient = &http.Client{Transport: releaseTransportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "github.com" || req.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected release request: %s", req.URL)
		}
		name, _ := strings.CutPrefix(req.URL.Path, releasePath+"/download/"+tag+"/")
		var body string
		switch name {
		case "SHA256SUMS":
			body = sums
		case "SHA256SUMS.sig":
			body = signed
		case releaseAsset:
			body = string(binary)
			if corrupt {
				body += "corrupt"
			}
		default:
			t.Fatalf("unexpected asset: %s", name)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}

	root := t.TempDir()
	if err := downloadAndActivate(context.Background(), root, tag); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(releaseDir(root, tag, fmt.Sprintf("%x", sha256.Sum256(binary))), "tincd")
	if path, version, err := activeRelease(root); err != nil || path != want || version != tag {
		t.Fatalf("verified release did not become active: %q, %q", path, version)
	}
	corrupt = true
	if err := downloadAndActivate(context.Background(), root, tag); err == nil {
		t.Fatal("modified executable accepted")
	}
	if _, version, err := activeRelease(root); err != nil || version != tag {
		t.Fatal("failed download changed the active release")
	}
	if _, err := releaseDigest("v1.0.38", []byte(sums), []byte(signed)); err == nil {
		t.Fatal("signed manifest accepted for a different version")
	}
	if err := os.WriteFile(want, []byte("damaged"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := activeRelease(root); err == nil {
		t.Fatal("changed local executable accepted")
	}
	corrupt = false
	if err := downloadAndActivate(context.Background(), root, tag); err != nil {
		t.Fatal(err)
	}
	if path, version, err := activeRelease(root); err != nil || path != want || version != tag {
		t.Fatalf("could not repair the current release: %q, %q, %v", path, version, err)
	}
}
