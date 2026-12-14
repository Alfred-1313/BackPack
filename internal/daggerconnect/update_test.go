package daggerconnect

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

func TestFreeReleaseDownloadActivation(t *testing.T) {
	for _, tag := range []string{"v5.0.0", "v5.0.0-free", "v4.3.1-free"} {
		t.Run(tag, func(t *testing.T) { testFreeReleaseDownloadActivation(t, tag) })
	}
}

func testFreeReleaseDownloadActivation(t *testing.T, tag string) {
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
	if tag == "v5.0.0" {
		binary = []byte("#!/usr/bin/env bash\n# BEGIN DAGGERCONNECT_DISPLAY_METADATA_V1\nexit 0\n#CP_CORE:fixture\n#CP_CORE_END\n")
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(binary))
	sums := []byte(digest + "  " + freeAsset + "\n")
	payload := map[string][]byte{freeAsset: binary}
	if tag == "v4.3.1-free" {
		files := map[string][]byte{runtimeLoader: []byte("private runtime loader"), "libc.so.6": []byte("private libc")}
		var archive bytes.Buffer
		gz := gzip.NewWriter(&archive)
		tr := tar.NewWriter(gz)
		hashes := make(map[string]string)
		for name, body := range files {
			if err := tr.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(body))}); err != nil {
				t.Fatal(err)
			}
			if _, err := tr.Write(body); err != nil {
				t.Fatal(err)
			}
			hashes[name] = fmt.Sprintf("%x", sha256.Sum256(body))
		}
		if err := tr.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		payload[runtimeAsset] = archive.Bytes()
		manifest, err := json.Marshal(compatibilityRuntime{fmt.Sprintf("%x", sha256.Sum256(archive.Bytes())), hashes})
		if err != nil {
			t.Fatal(err)
		}
		payload[runtimeManifestAsset] = manifest
		for _, name := range []string{runtimeAsset, runtimeManifestAsset} {
			sums = append(sums, []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(payload[name]), name))...)
		}
	}
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(private, app.ReleaseSignedMessage("daggerconnect/"+tag, sums)))
	corrupt := false
	releaseClient = &http.Client{Transport: releaseTransportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "github.com" || req.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected request: %s", req.URL)
		}
		var data string
		id, _ := strings.CutPrefix(req.URL.Path, releasePath+"/download/"+tag+"/")
		switch id {
		case freeAsset, runtimeAsset, runtimeManifestAsset:
			data = string(payload[id])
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
	if tag == "v4.3.1-free" {
		path := filepath.Join(dir, "lib", runtimeLoader)
		if err := os.WriteFile(path, []byte("modified runtime"), 0755); err != nil {
			t.Fatal(err)
		}
		if _, err := installedReleaseDigest(dir, tag); err == nil {
			t.Fatal("modified installed runtime was accepted")
		}
	}
	if _, err := releaseDigests("v5.1.0-free", sums, []byte(signature)); err == nil {
		t.Fatal("release signature accepted with a different tag")
	}
}

func TestDaggerLatestAcceptsStableVersionAndKeepsPreviousSelectable(t *testing.T) {
	for _, tag := range []string{"v5.0.0", "v4.3.1-free"} {
		if UpdateCommand(tag) == "" {
			t.Fatalf("valid release %s cannot be selected", tag)
		}
	}
	for _, tag := range []string{"v5.0.0/../../other", "v5.0.0;id", "v5.0.0-beta", ""} {
		if UpdateCommand(tag) != "" {
			t.Fatalf("invalid release %q accepted", tag)
		}
	}
	oldClient := releaseClient
	t.Cleanup(func() { releaseClient = oldClient })
	releaseClient = &http.Client{Transport: releaseTransportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != releasePath+"/latest" {
			t.Fatalf("initial install did not request latest: %s", req.URL)
		}
		final, _ := http.NewRequest(http.MethodGet, releaseURL+"/tag/v5.0.0", nil)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: final}, nil
	})}
	if ForkUpdatesSupported() {
		result, err := CheckUpdate(context.Background())
		if err != nil || result.Latest != "v5.0.0" {
			t.Fatalf("latest release = %+v, error %v", result, err)
		}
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

func TestLauncherDownloadsFromDaggerConnectRepository(t *testing.T) {
	if UpdateCommand(LauncherReleaseTag) != "" {
		t.Fatalf("launcher tag %q must not be offered as a Free release", LauncherReleaseTag)
	}
	for arch, rel := range launcherReleases {
		url := launcherDownloadURL(rel.asset)
		want := "https://github.com/" + Repository + "/releases/download/" + LauncherReleaseTag + "/" + rel.asset
		if url != want {
			t.Fatalf("%s launcher URL = %q, want %q", arch, url, want)
		}
		if strings.Contains(strings.ToLower(url), "itsfloki") {
			t.Fatalf("%s launcher URL still points outside %s: %q", arch, Repository, url)
		}
	}

	body := []byte("verified-dagger-launcher-fixture")
	digest := fmt.Sprintf("%x", sha256.Sum256(body))
	fixture := launcherRelease{asset: "DaggerLauncher", digest: digest, size: int64(len(body))}
	corrupt := false
	oldClient := releaseClient
	t.Cleanup(func() { releaseClient = oldClient })
	releaseClient = &http.Client{Transport: releaseTransportFunc(func(req *http.Request) (*http.Response, error) {
		wantPath := releasePath + "/download/" + LauncherReleaseTag + "/" + fixture.asset
		if req.URL.Host != "github.com" || req.URL.Path != wantPath {
			t.Fatalf("unexpected launcher download request: %s", req.URL)
		}
		payload := string(body)
		if corrupt {
			payload = "tampered-dagger-launcher-fixture"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload)), Header: make(http.Header)}, nil
	})}

	target := filepath.Join(t.TempDir(), LauncherVersion, fixture.asset)
	corrupt = true
	if err := ensureLauncherTo(context.Background(), target, fixture); err == nil {
		t.Fatal("tampered DaggerLauncher download was accepted")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("tampered DaggerLauncher left file behind: %v", err)
	}

	corrupt = false
	if err := ensureLauncherTo(context.Background(), target, fixture); err != nil {
		t.Fatalf("valid DaggerLauncher download failed: %v", err)
	}
	if err := checkLauncher(target, fixture); err != nil {
		t.Fatalf("installed DaggerLauncher failed verification: %v", err)
	}
}
