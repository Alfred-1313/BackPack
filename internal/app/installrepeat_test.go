package app

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallerCanRunAgainAfterSuccess(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("uses an amd64 Linux release fixture")
	}
	source, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	installDir := filepath.Join(dir, "release-files")
	binDir := filepath.Join(dir, "bin")
	binary := filepath.Join(binDir, "backpack")
	payload := filepath.Join(dir, "payload")
	for _, name := range []string{installDir, binDir, payload} {
		if err := os.Mkdir(name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string, perm os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), perm); err != nil {
			t.Fatal(err)
		}
	}
	script := strings.NewReplacer(
		"if [[ $EUID -ne 0 ]]", "if false",
		"/root/BackPack", installDir,
		"/usr/local/bin/backpack", binary,
		"/usr/local/lib/backpack", filepath.Join(dir, "lib"),
		"/etc/backpack", filepath.Join(dir, "etc"),
		"/var/log/backpack/install.log", filepath.Join(dir, "log", "install.log"),
	).Replace(string(source))
	scriptPath := filepath.Join(dir, "install.sh")
	write(scriptPath, script, 0600)
	write(filepath.Join(payload, "backpack"), `#!/usr/bin/env bash
case "$*" in
  -v) echo v2.0.11-test ;;
  'omni bundled'|*' supported') exit 0 ;;
  'gost-3 installed') [[ -f "$INSTALLED_CORE" ]] ;;
  'gost-3 install') [[ ! -e "$INSTALLED_CORE" ]] && touch "$INSTALLED_CORE" ;;
  *' install') echo "Unexpected core install: $*" >&2; exit 40 ;;
  *) exit 1 ;;
esac
`, 0700)
	const asset = "backpack_linux_amd64.tar.gz"
	archive := filepath.Join(payload, asset)
	if out, err := exec.Command("tar", "-czf", archive, "-C", payload, "backpack").CombinedOutput(); err != nil {
		t.Fatalf("creating release fixture: %v\n%s", err, out)
	}
	archiveBytes, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	checksum := fmt.Sprintf("%x  %s\n", sha256.Sum256(archiveBytes), asset)
	sums := filepath.Join(payload, "SHA256SUMS")
	write(sums, checksum, 0600)
	write(filepath.Join(binDir, "curl"), `#!/usr/bin/env bash
while [[ "$1" == -* ]]; do
  case "$1" in
    --connect-timeout|--max-time) shift ;;
  esac
  shift
done
if [[ "$1" == */SHA256SUMS ]]; then cp "$TEST_SUMS" "$3"; else cp "$TEST_ARCHIVE" "$3"; fi
`, 0700)
	// Installer tests must never reach the host's actual panel service.
	write(filepath.Join(binDir, "systemctl"), `#!/usr/bin/env bash
case "$*" in
  'is-active --quiet backpack-webui.service') [[ -f "$TEST_PANEL_ACTIVE" ]] ;;
  'restart backpack-webui.service')
    version="$("$TEST_BINARY" -v)"
    printf '%s\n' "$version" >> "$TEST_RESTART_LOG"
    [[ ! -f "$TEST_FAIL_RESTART" || "$version" == v2.0.11-previous ]] ;;
  *) exit 3 ;;
esac
`, 0700)
	env := []string{
		"PATH=" + binDir + ":" + os.Getenv("PATH"),
		"HOME=" + dir,
		"INSTALLED_CORE=" + filepath.Join(dir, "gost-installed"),
		"TEST_ARCHIVE=" + archive,
		"TEST_SUMS=" + sums,
		"TEST_BINARY=" + binary,
		"TEST_PANEL_ACTIVE=" + filepath.Join(dir, "panel-active"),
		"TEST_RESTART_LOG=" + filepath.Join(dir, "panel-restarts"),
		"TEST_FAIL_RESTART=" + filepath.Join(dir, "restart-fails"),
	}
	run := func(path, cores string, success bool) string {
		t.Helper()
		cmd := exec.Command("bash", path)
		cmd.Env = append([]string(nil), env...)
		if cores != "" {
			cmd.Env = append(cmd.Env, "BP_HELPERS="+cores)
		}
		out, err := cmd.CombinedOutput()
		if (err == nil) != success {
			t.Fatalf("installer returned %v\n%s", err, out)
		}
		return string(out)
	}

	run(scriptPath, "gost", true)
	for _, cores := range []string{"", "gost"} {
		out := run(scriptPath, cores, true)
		if !strings.Contains(out, "GOST 3              Present") {
			t.Fatalf("rerun did not report the existing core\n%s", out)
		}
	}
	localScript := filepath.Join(installDir, "install.sh")
	localAsset := filepath.Join(installDir, asset)
	localSums := filepath.Join(installDir, "SHA256SUMS")
	write(localScript, script, 0600)
	write(localAsset, string(archiveBytes), 0600)
	write(localSums, checksum, 0600)
	run(localScript, "", true)
	run(localScript, "", true)

	// An unchanged version string must not leave an active panel on the old
	// inode after a reinstall. A failed restart must restore the working binary.
	restarts := filepath.Join(dir, "panel-restarts")
	if _, err := os.Stat(restarts); !os.IsNotExist(err) {
		t.Fatalf("installer started a panel that was not running: %v", err)
	}
	write(filepath.Join(dir, "panel-active"), "", 0600)
	previous := "#!/usr/bin/env bash\n[[ \"$1\" == -v ]] && echo v2.0.11-previous\n"
	write(binary, previous, 0700)
	run(scriptPath, "", true)
	if got, err := os.ReadFile(restarts); err != nil || string(got) != "v2.0.11-test\n" {
		t.Fatalf("active panel was not restarted on the installed build: %q, %v", got, err)
	}
	write(restarts, "", 0600)
	write(filepath.Join(dir, "restart-fails"), "", 0600)
	write(binary, previous, 0700)
	run(scriptPath, "", false)
	if got, err := os.ReadFile(binary); err != nil || string(got) != previous {
		t.Fatalf("restart failure did not restore the previous binary: %v", err)
	}
	if got, err := os.ReadFile(restarts); err != nil || string(got) != "v2.0.11-test\nv2.0.11-previous\n" {
		t.Fatalf("previous panel was not restarted after rollback: %q, %v", got, err)
	}
	for _, name := range []string{"panel-active", "restart-fails"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(scriptPath, "", true)

	write(localSums, strings.Repeat("0", 64)+"  "+asset+"\n", 0600)
	run(localScript, "", false)
	if out, err := exec.Command(binary, "-v").CombinedOutput(); err != nil || string(out) != "v2.0.11-test\n" {
		t.Fatalf("invalid release affected the working installation: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(localAsset); err != nil || string(got) != string(archiveBytes) {
		t.Fatalf("offline release was changed or removed: %v", err)
	}
}
