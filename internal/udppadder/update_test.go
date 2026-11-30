package udppadder

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/app"
)

func TestUDPPadderSignedManifestRequiresBothExecutables(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	old := app.ReleasePublicKey
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(public)
	t.Cleanup(func() { app.ReleasePublicKey = old })

	const tag = "v1.8"
	sign := func(sums []byte) []byte {
		raw := ed25519.Sign(private, app.ReleaseSignedMessage("udp-padder/"+tag, sums))
		return []byte(base64.StdEncoding.EncodeToString(raw))
	}
	line := func(i int) string {
		helper := helpers[i]
		return fmt.Sprintf("%s  %s\n", helper.hash, helper.name)
	}
	sums := []byte(line(0) + line(1))
	digests, err := releaseDigests(tag, sums, sign(sums))
	if err != nil || digests[helpers[0].name] != helpers[0].hash || digests[helpers[1].name] != helpers[1].hash {
		t.Fatalf("could not verify the pair: %v", err)
	}
	if _, err := releaseDigests("v1.9", sums, sign(sums)); err == nil {
		t.Fatal("accepted a signature from a different release")
	}
	for _, malformed := range []string{line(0), line(0) + line(0)} {
		body := []byte(malformed)
		if _, err := releaseDigests(tag, body, sign(body)); err == nil {
			t.Fatal("accepted a signed manifest missing the depadder")
		}
	}
}

type testAssetTransport func(*http.Request) (*http.Response, error)

func (f testAssetTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUDPPadderRefreshesAnExpiredAssetRedirectOnce(t *testing.T) {
	old := releaseClient
	defer func() { releaseClient = old }()
	calls := 0
	releaseClient = &http.Client{Transport: testAssetTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "github.com" || req.URL.Path != "/Alfred-1313/UDP-Padder/releases/download/v1.8/SHA256SUMS" {
			t.Fatalf("unexpected asset: %s", req.URL)
		}
		status, body := 618, "expired redirect"
		if calls == 2 {
			if req.URL.Query().Get("backpack") == "" || req.Header.Get("Cache-Control") != "no-cache" {
				t.Fatal("did not refresh cached asset URL")
			}
			status, body = 200, "signed manifest bytes"
		}
		if calls > 2 {
			t.Fatal("unbounded retries")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
	})}
	body, err := releaseFile(context.Background(), "v1.8", "SHA256SUMS", 100)
	if err != nil || string(body) != "signed manifest bytes" || calls != 2 {
		t.Fatalf("asset retry: %q %v, calls=%d", body, err, calls)
	}
}
