package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A fresh Kharej server often has neither git nor a Go compiler. The one-line
// installer must download the published release install.sh via curl or wget
// without invoking git or BP_BUILD_FROM_SOURCE=1.
func TestSourceInstallCommandWorksWithoutGit(t *testing.T) {
	cmd := SourceInstallCommand("link", "apply", "backpack://p.demo")
	for _, forbidden := range []string{"git clone", "BP_BUILD_FROM_SOURCE"} {
		if strings.Contains(cmd, forbidden) {
			t.Fatalf("install command must not require %q: %s", forbidden, cmd)
		}
	}
	if !strings.Contains(cmd, ReleaseInstallURL) {
		t.Fatalf("install command missing %q: %s", ReleaseInstallURL, cmd)
	}
	if runtime.GOOS != "linux" {
		t.Skip("Linux shell execution test")
	}
	for _, tool := range []string{"sh", "bash", "mktemp", "rm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("#!/usr/bin/env bash\nprintf 'helpers=%s args=%s\\n' \"${BP_HELPERS:-}\" \"$*\"\n"))
	}))
	defer srv.Close()

	for _, downloader := range []string{"curl", "wget"} {
		t.Run("only-"+downloader, func(t *testing.T) {
			dlPath, err := exec.LookPath(downloader)
			if err != nil {
				t.Skipf("%s is not installed", downloader)
			}
			// Build a minimal PATH that contains NO git and ONLY the chosen downloader.
			binDir := t.TempDir()
			for _, name := range []string{"sh", "bash", "mktemp", "rm"} {
				p, err := exec.LookPath(name)
				if err != nil {
					t.Skipf("%s not found", name)
				}
				if err := os.Symlink(p, filepath.Join(binDir, name)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(dlPath, filepath.Join(binDir, downloader)); err != nil {
				t.Fatal(err)
			}
			c := exec.Command(filepath.Join(binDir, "sh"), "-c", SourceInstallGretapCommand("backpack://p.abc123"))
			c.Env = []string{"PATH=" + binDir, "BP_INSTALL_URL=" + srv.URL + "/install.sh"}
			out, err := c.CombinedOutput()
			if err != nil {
				t.Fatalf("command failed without git (using %s): %v\n%s", downloader, err, out)
			}
			want := "helpers=gretap args=link apply backpack://p.abc123\n"
			if string(out) != want {
				t.Fatalf("got %q, want %q", string(out), want)
			}
		})
	}
}
