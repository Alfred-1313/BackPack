package eztunnelcore

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestEZTunnelDownloadRetriesInterruptedBody(t *testing.T) {
	t.Setenv("BP_INSTALL_DOWNLOAD_DIR", "")
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "8")
		if attempts.Add(1) == 1 {
			fmt.Fprint(w, "partial")
			return
		}
		fmt.Fprint(w, "complete")
	}))
	defer server.Close()
	body, err := fetchReleaseFile(t.Context(), server.Client(), server.URL+"/releases/download/v0.13.0/"+archive, 32)
	if err != nil || string(body) != "complete" || attempts.Load() != 2 {
		t.Fatalf("download returned %q, %v after %d request(s)", body, err, attempts.Load())
	}
}

func TestEZTunnelArchiveAcceptsOnlyTheExpectedRegularMember(t *testing.T) {
	engineBytes := bytes.Repeat([]byte{42}, 64)
	for _, tc := range []struct {
		name, path string
		kind       byte
		body       []byte
		valid      bool
	}{
		{"regular", member, tar.TypeReg, engineBytes, true},
		{"symlink", member, tar.TypeSymlink, nil, false},
		{"wrong path", "../eztunnel", tar.TypeReg, engineBytes, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			tw := tar.NewWriter(gz)
			if err := tw.WriteHeader(&tar.Header{Name: tc.path, Size: int64(len(tc.body)), Typeflag: tc.kind}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(tc.body); err != nil {
				t.Fatal(err)
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
			if err := gz.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := unpackEngine(buf.Bytes())
			if tc.valid && (err != nil || !bytes.Equal(got, tc.body)) || !tc.valid && err == nil {
				t.Fatalf("unexpected archive result %d bytes, %v", len(got), err)
			}
		})
	}
}
