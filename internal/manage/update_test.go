package manage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/backpack/backpack/internal/app"
)

type releaseCheckTransport func(*http.Request) (*http.Response, error)

func (f releaseCheckTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCheckUpdateDeadlineIncludesSignature(t *testing.T) {
	restoreTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = restoreTransport })
	http.DefaultTransport = releaseCheckTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch {
		case strings.HasSuffix(req.URL.Path, "/releases/latest"):
			body = fmt.Sprintf(`{"tag_name":%q}`, app.Version)
		case strings.HasSuffix(req.URL.Path, "/SHA256SUMS"):
			body = fmt.Sprintf("# binary-sha256 %s %064x\n", app.AssetName(), 1)
		case strings.HasSuffix(req.URL.Path, "/SHA256SUMS.sig"):
			<-req.Context().Done()
			return nil, req.Context().Err()
		default:
			return nil, fmt.Errorf("unexpected release request %s", req.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})

	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	tag, available, _, err := CheckUpdate(ctx)
	if !errors.Is(err, context.DeadlineExceeded) || tag != app.Version || available {
		t.Fatalf("check returned tag %q, available %v, error %v", tag, available, err)
	}
	if !strings.Contains(err.Error(), "signature") {
		t.Fatalf("expected the deadline during the signature fetch, got %v", err)
	}
}

const sumsFile = `b6d6e94459a69ff58f9bf5219c802673459edf41e411e01d81b0bf8c42835607  backpack_linux_amd64.tar.gz
19bb7c77150be971a798bf6b4f63f638f24b33eb60605e70ccd6f776431cf6ea  backpack_linux_arm64.tar.gz
`

func TestHashForPicksTheRightAsset(t *testing.T) {
	got := hashFor(sumsFile, "backpack_linux_arm64.tar.gz")
	want := "19bb7c77150be971a798bf6b4f63f638f24b33eb60605e70ccd6f776431cf6ea"
	if got != want {
		t.Fatalf("hashFor = %q, want %q", got, want)
	}
}

func TestHashForUnknownAsset(t *testing.T) {
	// An asset with no published checksum must yield an empty string, not the
	// hash of some other file — installing the wrong binary would be worse
	// than installing an unverified one.
	if got := hashFor(sumsFile, "backpack_linux_riscv.tar.gz"); got != "" {
		t.Fatalf("hashFor for an unlisted asset = %q, want empty", got)
	}
}

func TestHashForBinaryModeMarker(t *testing.T) {
	// sha256sum writes "hash *name" in binary mode; both forms must parse.
	sums := "abc123  plain.tar.gz\ndef456 *binary.tar.gz\n"
	if got := hashFor(sums, "binary.tar.gz"); got != "def456" {
		t.Fatalf("hashFor with a binary-mode marker = %q, want def456", got)
	}
}

func TestHashForIgnoresJunkLines(t *testing.T) {
	sums := "# a comment\n\nnot-a-valid-line\nabc123  real.tar.gz\n"
	if got := hashFor(sums, "real.tar.gz"); got != "abc123" {
		t.Fatalf("hashFor = %q, want abc123", got)
	}
}

func TestVerifyChecksumAcceptsAndRejects(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "asset.tar.gz")
	content := []byte("pretend this is a release archive")
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	good := hex.EncodeToString(sum[:])

	if err := verifyChecksum(path, good); err != nil {
		t.Fatalf("a matching checksum was rejected: %v", err)
	}
	// Case must not matter — checksum files in the wild use both.
	if err := verifyChecksum(path, "ABCDEF"+good[6:]); err == nil {
		t.Fatal("a wrong checksum was accepted")
	}

	// The case that actually protects the user: the file changed in transit.
	if err := os.WriteFile(path, append(content, 'x'), 0644); err != nil {
		t.Fatal(err)
	}
	if err := verifyChecksum(path, good); err == nil {
		t.Fatal("a tampered file passed verification")
	}
}
