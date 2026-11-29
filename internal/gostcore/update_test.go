package gostcore

import (
	"bytes"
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

func TestGostReleasePreservesConfiguredPath(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, client := app.ReleasePublicKey, releaseClient
	t.Cleanup(func() { app.ReleasePublicKey, releaseClient = key, client })
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(public)

	for _, engine := range []Engine{V2, V3} {
		t.Run(engine.ID(), func(t *testing.T) {
			const arch = "amd64"
			tag, next := engine.legacyTag, "v"+engine.major+".99.0"
			body := make([]byte, 128)
			copy(body, "\x7fELF\x02\x01")
			body[18] = 62
			sums := []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(body), coreAsset(arch)))
			sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(private, app.ReleaseSignedMessage(engine.ID()+"/"+tag, sums))))
			corrupt := false
			releaseClient = &http.Client{Transport: releaseTransportFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != "github.com" || req.Header.Get("Authorization") != "" {
					t.Fatalf("unexpected release request: %s", req.URL)
				}
				prefix := engine.releasePath() + "/download/" + tag + "/"
				name, ok := strings.CutPrefix(req.URL.Path, prefix)
				if !ok {
					t.Fatalf("unexpected asset: %s", req.URL)
				}
				var payload []byte
				switch name {
				case "SHA256SUMS":
					payload = sums
				case "SHA256SUMS.sig":
					payload = sig
				case coreAsset(arch):
					payload = body
					if corrupt {
						payload = []byte("modified")
					}
				default:
					t.Fatalf("unexpected asset: %s", name)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(payload))}, nil
			})}

			root := t.TempDir()
			entry := engine.entry(root, arch)
			if err := app.WriteFileAtomic(entry, []byte("legacy"), 0755); err != nil {
				t.Fatal(err)
			}
			if active, err := engine.activeVersion(root, arch); err != nil || active != "" {
				t.Fatalf("legacy executable not recognized: %q, %v", active, err)
			}
			if err := engine.downloadAndActivate(context.Background(), root, arch, tag); err != nil {
				t.Fatal(err)
			}
			check := func() {
				t.Helper()
				if active, err := engine.activeVersion(root, arch); err != nil || active != tag {
					t.Fatalf("verified release not selected: %q, %v", active, err)
				}
				if got, err := os.ReadFile(entry); err != nil || !bytes.Equal(got, body) {
					t.Fatalf("existing tunnel path does not select the updated helper: %v", err)
				}
			}
			check()
			if _, err := engine.readManifest(next, arch, sums, sig); err == nil {
				t.Fatal("accepted a signature for a different release")
			}
			if _, err := engine.readManifest(tag, "arm64", sums, sig); err == nil {
				t.Fatal("accepted an executable for a different architecture")
			}
			corrupt = true
			if err := engine.downloadAndActivate(context.Background(), root, arch, tag); err == nil {
				t.Fatal("accepted a modified executable")
			}
			check()

			dst, err := filepath.EvalSymlinks(entry)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dst, []byte("damaged"), 0755); err != nil {
				t.Fatal(err)
			}
			if _, err := engine.activeVersion(root, arch); err == nil {
				t.Fatal("accepted a locally damaged executable")
			}
		})
	}
}

func TestGostRejectsOtherMajorSeries(t *testing.T) {
	if V2.UpdateCommand(V3.legacyTag) != "" || V3.UpdateCommand(V2.legacyTag) != "" {
		t.Fatal("GOST releases can be selected by the wrong core")
	}
}
