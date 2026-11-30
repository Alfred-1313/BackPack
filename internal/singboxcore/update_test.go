package singboxcore

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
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

func TestSingBoxReleaseActivatesExecutableAndLibraryTogether(t *testing.T) {
	const tag, arch = "v1.14.2", "amd64"
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, client := app.ReleasePublicKey, releaseClient
	t.Cleanup(func() { app.ReleasePublicKey, releaseClient = key, client })
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(public)

	archiveAsset := archiveName(tag, arch)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	members := make(map[string][]byte)
	for i, file := range releaseFiles {
		body := make([]byte, 128)
		copy(body, "\x7fELF\x02\x01")
		body[18], body[64] = 62, byte(i+1)
		members[file.name] = body
		if err := tw.WriteHeader(&tar.Header{Name: archiveStem(tag, arch) + "/" + file.name, Mode: int64(file.mode), Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	archive := buf.Bytes()
	sums := []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), archiveAsset))
	for _, file := range releaseFiles {
		sums = fmt.Appendf(sums, "# file-sha256 %s %s %x\n", archiveAsset, file.name, sha256.Sum256(members[file.name]))
	}
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(private, app.ReleaseSignedMessage("sing-box/"+tag, sums))))
	corrupt := false
	assets := map[string][]byte{archiveAsset: archive, "SHA256SUMS": sums, "SHA256SUMS.sig": sig}
	release := githubRelease{Tag: tag, Assets: []asset{{Name: archiveAsset, Digest: "sha256:" + fmt.Sprintf("%x", sha256.Sum256(archive)), Size: int64(len(archive))}}}
	metadata, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	releaseClient = &http.Client{Transport: releaseTransportFunc(func(req *http.Request) (*http.Response, error) {
		var body []byte
		switch {
		case req.URL.Host == "api.github.com" && req.URL.Path == "/repos"+releasePath+"/tags/"+tag:
			body = metadata
		case req.URL.Host == "github.com" && req.URL.Path == releasePath+"/download/"+tag+"/"+archiveAsset:
			body = archive
			if corrupt {
				body = []byte("modified archive")
			}
		default:
			t.Fatalf("unexpected release request %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})}

	root := t.TempDir()
	path := entry(root, arch)
	if err := app.WriteFileAtomic(path, []byte("existing binary"), 0755); err != nil {
		t.Fatal(err)
	}
	archiveDigest := fmt.Sprintf("%x", sha256.Sum256(archive))
	dir := filepath.Join(root, "release-"+arch+"-"+tag, archiveDigest+"-1")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	files, err := unpack(bytes.NewReader(archive), dir, tag, arch)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"SHA256SUMS", "SHA256SUMS.sig"} {
		if err := os.WriteFile(filepath.Join(dir, name), assets[name], 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := activate(root, arch, dir); err != nil {
		t.Fatal(err)
	}
	if active, source, err := activeVersion(root, arch); err != nil || active != tag || source != forkSource {
		t.Fatalf("existing signed bundle did not remain readable: %q, %q, %v", active, source, err)
	}
	record, err := json.Marshal(bundleRecord{tag, archiveDigest, files})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.WriteFileAtomic(filepath.Join(dir, "release.json"), record, 0644); err != nil {
		t.Fatal(err)
	}
	if active, source, err := activeVersion(root, arch); err != nil || active != tag || source != installedSource {
		t.Fatalf("official bundle did not become active: %q, %q, %v", active, source, err)
	}
	corrupt = true
	if err := downloadAndActivate(context.Background(), root, arch, tag, func(string) {}); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("modified official archive was not rejected before activation: %v", err)
	}
	if after, err := filepath.EvalSymlinks(path); err != nil || after != filepath.Join(dir, "sing-box") {
		t.Fatalf("failed install changed the active release: %q, %v", after, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "libcronet.so"), []byte("damaged"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := activeVersion(root, arch); err == nil {
		t.Fatal("damaged shared library was accepted")
	}
}

func TestSingBoxReleaseVersionChoices(t *testing.T) {
	for input, want := range map[string]string{"1.14.2": "v1.14.2", "v1.15.0-alpha.15": "v1.15.0-alpha.15"} {
		if tag, err := NormalizeTag(input); err != nil || tag != want {
			t.Fatalf("normalize %q: %q, %v", input, tag, err)
		}
	}
	if _, err := NormalizeTag("v1.2.3/elsewhere"); err == nil {
		t.Fatal("accepted a version with a path separator")
	}
}
