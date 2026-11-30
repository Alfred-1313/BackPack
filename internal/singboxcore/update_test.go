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

	asset := archiveName(tag, arch)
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
	sums := []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), asset))
	for _, file := range releaseFiles {
		sums = fmt.Appendf(sums, "# file-sha256 %s %s %x\n", asset, file.name, sha256.Sum256(members[file.name]))
	}
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(private, app.ReleaseSignedMessage("sing-box/"+tag, sums))))
	corrupt := false
	assets := map[string][]byte{asset: archive, "SHA256SUMS": sums, "SHA256SUMS.sig": sig}
	open := func(name string) (io.ReadCloser, error) {
		if body, ok := assets[name]; ok {
			if corrupt && name == asset {
				body = []byte("modified archive")
			}
			return io.NopCloser(bytes.NewReader(body)), nil
		}
		return nil, fmt.Errorf("unexpected asset %s", name)
	}
	releaseClient = &http.Client{Transport: releaseTransportFunc(func(req *http.Request) (*http.Response, error) {
		name, _ := strings.CutPrefix(req.URL.Path, releasePath+"/download/"+tag+"/")
		body, err := open(name)
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Body: body}, nil
	})}

	root := t.TempDir()
	path := entry(root, arch)
	if err := app.WriteFileAtomic(path, []byte("existing binary"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := downloadAndActivate(context.Background(), root, arch, tag); err != nil {
		t.Fatal(err)
	}
	if active, err := activeVersion(root, arch); err != nil || active != tag {
		t.Fatalf("verified bundle not active: %q, %v", active, err)
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(filepath.Dir(target), "libcronet.so")
	if got, err := os.ReadFile(sibling); err != nil || !bytes.Equal(got, members["libcronet.so"]) {
		t.Fatalf("release lacks its matching shared library: %v", err)
	}
	corrupt = true
	if err := downloadAndActivate(context.Background(), root, arch, tag); err == nil {
		t.Fatal("modified archive was accepted")
	}
	if after, err := filepath.EvalSymlinks(path); err != nil || after != target {
		t.Fatalf("failed install changed the active release: %q, %v", after, err)
	}
	if _, err := readManifest(open, "v1.14.3", arch); err == nil {
		t.Fatal("signature matched a different version")
	}
	if err := os.WriteFile(sibling, []byte("damaged"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := activeVersion(root, arch); err == nil {
		t.Fatal("damaged shared library was accepted")
	}
}
