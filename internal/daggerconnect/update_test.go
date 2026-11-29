package daggerconnect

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

func TestFreeReleaseDownloadActivation(t *testing.T) {
	const tag = "v5.0.0-free"
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	oldKey, oldClient := app.ReleasePublicKey, releaseClient
	t.Cleanup(func() { app.ReleasePublicKey, releaseClient = oldKey, oldClient })
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(pub)
	binary := make([]byte, 128)
	copy(binary, "\x7fELF\x02\x01")
	binary[18] = 62
	digest := fmt.Sprintf("%x", sha256.Sum256(binary))
	sums := []byte(digest + "  " + freeAsset + "\n")
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(private, app.ReleaseSignedMessage("daggerconnect/"+tag, sums)))
	corrupt := false
	releaseClient = &http.Client{Transport: releaseTransportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "github.com" || req.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected request: %s", req.URL)
		}
		var data string
		id, _ := strings.CutPrefix(req.URL.Path, releasePath+"/download/"+tag+"/")
		switch id {
		case freeAsset:
			data = string(binary)
			if corrupt {
				data += "invalid"
			}
		case "SHA256SUMS":
			data = string(sums)
		case "SHA256SUMS.sig":
			data = signature
		default:
			t.Fatalf("unexpected request path: %s", req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data)), Header: make(http.Header)}, nil
	})}
	root := t.TempDir()
	if err := downloadAndActivate(context.Background(), root, tag); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "release-amd64-"+tag)
	if got, err := installedReleaseDigest(dir, tag); err != nil || got != digest {
		t.Fatalf("installed release digest = %q, error %v", got, err)
	}
	corrupt = true
	if err := downloadAndActivate(context.Background(), root, tag); err == nil {
		t.Fatal("modified asset was accepted")
	}
	if got, err := os.ReadFile(filepath.Join(root, "active-amd64")); string(got) != tag+"\n" || err != nil {
		t.Fatalf("active release changed after failed install: %q, %v", got, err)
	}
	if _, err := releaseDigest("v5.1.0-free", sums, []byte(signature)); err == nil {
		t.Fatal("release signature accepted with a different tag")
	}
}

func TestFreeReleaseRedirectRestrictsHosts(t *testing.T) {
	initial, _ := http.NewRequest(http.MethodGet, releaseURL+"/download/v5.0.0-free/"+freeAsset, nil)
	redirected, _ := http.NewRequest(http.MethodGet, "https://release-assets.githubusercontent.com/file", nil)
	if err := releaseClient.CheckRedirect(redirected, []*http.Request{initial}); err != nil {
		t.Fatal(err)
	}
	redirected.URL.Host = "elsewhere.example"
	if err := releaseClient.CheckRedirect(redirected, []*http.Request{initial}); err == nil {
		t.Fatal("redirect to unrelated host was accepted")
	}
}
