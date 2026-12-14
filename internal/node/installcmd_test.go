package node

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/backpack/backpack/internal/app"
)

func installerFixture(t *testing.T, body string) string {
	t.Helper()
	for _, command := range []string{"sh", "bash"} {
		if _, err := exec.LookPath(command); err != nil {
			t.Skipf("%s is not installed", command)
		}
	}
	if _, err := exec.LookPath("curl"); err != nil {
		if _, err := exec.LookPath("wget"); err != nil {
			t.Skip("neither curl nor wget is installed")
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/install.sh" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("BP_INSTALL_URL", srv.URL+"/install.sh")
	return srv.URL
}

func TestTheInstallCommandRunsTheInstaller(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	installerFixture(t, "set -e\n"+
		`test "${BP_BUILD_FROM_SOURCE:-0}" != 1`+"\n"+
		"read -r line || true\n"+
		`printf '%s\n' "$line" "$@" > `+quote(marker)+"\n")

	link := `backpack://token'$(exit 7)`
	out, err := exec.Command("sh", "-c", app.SourceInstallCommand("link", "apply", link)+" < /dev/null").CombinedOutput()
	if err != nil {
		t.Fatalf("the install line failed: %v\n%s", err, out)
	}
	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if want := "\nlink\napply\n" + link + "\n"; string(got) != want {
		t.Fatalf("installer output %q, want %q", got, want)
	}
}

func TestTheUpgradeCommandRestartsTheTunnelsAfterInstalling(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	bin := filepath.Join(dir, "backpack")
	installerFixture(t, "echo installed >> "+quote(log)+"\n")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"bin $*\" >> "+quote(log)+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command("sh", "-c", upgradeCommand(app.SourceInstallCommand(), bin)).CombinedOutput()
	if err != nil {
		t.Fatalf("the upgrade line failed: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(log)
	if string(got) != "installed\nbin --restart-all\n" {
		t.Fatalf("the upgrade did %q; want the installer, then --restart-all", got)
	}
}

func TestTheUpgradeCommandStopsWhenTheInstallerFails(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	bin := filepath.Join(dir, "backpack")
	base := installerFixture(t, "exit 3\n")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho restarted >> "+quote(log)+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := exec.Command("sh", "-c", upgradeCommand(app.SourceInstallCommand(), bin)).Run(); err == nil {
		t.Fatal("a failing installer did not fail the upgrade")
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("the tunnels were restarted after the installer failed")
	}
	t.Setenv("BP_INSTALL_URL", base+"/missing.sh")
	if err := exec.Command("sh", "-c", upgradeCommand(app.SourceInstallCommand(), bin)).Run(); err == nil {
		t.Fatal("a failed download did not fail the upgrade")
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("the tunnels were restarted after the download failed")
	}
}
