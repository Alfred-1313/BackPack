package assetfetch

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestReleaseProgressWhileResuming(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BP_INSTALL_DOWNLOAD_DIR", dir)
	progress := filepath.Join(t.TempDir(), "progress")
	t.Setenv("BP_INSTALL_PROGRESS_FILE", progress)
	finish := make(chan struct{})
	finished := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=4-" || r.Header.Get("If-Range") != `"revision"` {
			t.Errorf("unexpected resume request: %v", r.Header)
		}
		w.Header().Set("ETag", `"revision"`)
		w.Header().Set("Content-Range", "bytes 4-9/10")
		w.Header().Set("Content-Length", "6")
		w.WriteHeader(http.StatusPartialContent)
		fmt.Fprint(w, "56")
		w.(http.Flusher).Flush()
		<-finish
		fmt.Fprint(w, "7890")
	}))
	defer server.Close()
	defer func() {
		if !finished {
			close(finish)
		}
	}()
	req, err := http.NewRequest(http.MethodGet, server.URL+"/releases/download/v1/core", nil)
	if err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(req.URL.Host+req.URL.Path)))
	part := filepath.Join(dir, key+".part")
	if err := os.WriteFile(part, []byte("1234"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, key+".validator"), []byte(`"revision"`), 0600); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		res, err := Do(server.Client(), req, 20)
		if err == nil {
			defer res.Body.Close()
			var body []byte
			body, err = io.ReadAll(res.Body)
			if err == nil && string(body) != "1234567890" {
				err = fmt.Errorf("downloaded %q", body)
			}
		}
		result <- err
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		metadata, _ := os.ReadFile(progress)
		info, err := os.Stat(part)
		if string(metadata) == "10\n"+part+"\n" && err == nil && info.Size() == 6 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected a 6/10-byte transfer in progress, got %q (stat %v, %v)", metadata, info, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(finish)
	finished = true
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(progress); !os.IsNotExist(err) {
		t.Fatalf("progress remained after the download: %v", err)
	}
}

func TestInterruptedReleaseAssetResumes(t *testing.T) {
	for _, supportsRange := range []bool{true, false} {
		t.Run(fmt.Sprintf("ranges=%v", supportsRange), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("BP_INSTALL_DOWNLOAD_DIR", dir)
			const asset = "1234567890"
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("ETag", `"revision1"`)
				if calls.Add(1) == 1 {
					w.Header().Set("Content-Length", "10")
					fmt.Fprint(w, asset[:4])
					return
				}
				if r.Header.Get("Range") != "bytes=4-" || r.Header.Get("If-Range") != `"revision1"` {
					t.Errorf("resume request did not ask for the saved offset: %v", r.Header)
				}
				if supportsRange {
					w.Header().Set("Content-Range", "bytes 4-9/10")
					w.Header().Set("Content-Length", "6")
					w.WriteHeader(http.StatusPartialContent)
					fmt.Fprint(w, asset[4:])
				} else {
					fmt.Fprint(w, asset)
				}
			}))
			defer server.Close()
			req, err := http.NewRequest(http.MethodGet, server.URL+"/releases/download/v1/core", nil)
			if err != nil {
				t.Fatal(err)
			}
			if res, err := Do(server.Client(), req, 20); err == nil {
				res.Body.Close()
				t.Fatal("a truncated response was accepted")
			}
			res, err := Do(server.Client(), req, 20)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil || string(body) != asset || res.StatusCode != 200 {
				t.Fatalf("got %q, %v, %v", body, res.StatusCode, err)
			}
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 1 || !strings.HasSuffix(files[0].Name(), ".complete") {
				t.Fatalf("completed download must be available without its partial file, got %v, %v", files, err)
			}
			server.Close()
			cached, err := Do(server.Client(), req, 20)
			if err != nil {
				t.Fatalf("reuse must work after disconnecting the download server: %v", err)
			}
			defer cached.Body.Close()
			body, err = io.ReadAll(cached.Body)
			if err != nil || string(body) != asset || calls.Load() != 2 {
				t.Fatalf("expected saved bytes without a third request, got %q, %v, %d requests", body, err, calls.Load())
			}
		})
	}
}
