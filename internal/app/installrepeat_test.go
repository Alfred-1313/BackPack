package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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
		"/etc/systemd/system", filepath.Join(dir, "units"),
		"/var/log/backpack/install.log", filepath.Join(dir, "log", "install.log"),
	).Replace(string(source))
	const naiveStem = "naiveproxy-v154.0.8037.49-5-linux-x64"
	if err := os.Mkdir(filepath.Join(payload, naiveStem), 0700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(payload, naiveStem, "naive"), "#!/usr/bin/env bash\n[[ \"$1\" == --version ]] && echo 'naive 154.0.8037.49'\n", 0700)
	naiveArchive := filepath.Join(payload, naiveStem+".tar.xz")
	if out, err := exec.Command("tar", "-cJf", naiveArchive, "-C", payload, naiveStem).CombinedOutput(); err != nil {
		t.Fatalf("creating NaiveProxy fixture: %v\n%s", err, out)
	}
	naiveBytes, err := os.ReadFile(naiveArchive)
	if err != nil {
		t.Fatal(err)
	}
	script = strings.Replace(script, "80214dfea1767f6ecf63a3a79dc9f48b203460f51abc609357fff48dd5844c7d", fmt.Sprintf("%x", sha256.Sum256(naiveBytes)), 1)
	scriptPath := filepath.Join(dir, "install.sh")
	write(scriptPath, script, 0600)
	write(filepath.Join(payload, "backpack"), `#!/usr/bin/env bash
case "$*" in
  -v)
    echo v2.0.11-test
    if [[ "${TEST_FORK_SOURCE:-}" == 1 ]]; then echo https://github.com/Alfred-1313/BackPack; fi ;;
  'check -c '*) [[ ! -e "$TEST_BAD_CONFIG" ]] ;;
  'omni bundled'|*' supported') exit 0 ;;
  'gost-3 installed') [[ -f "$INSTALLED_CORE" ]] ;;
  'gost-2 installed') [[ -f "$SECOND_CORE" ]] ;;
  'sing-box installed') [[ -f "$SING_BOX_CORE" ]] && echo v1.14.7 ;;
  'sing-box install') touch "$SING_BOX_CORE" ;;
  'daggerconnect installed') [[ -f "$DAGGER_CORE" ]] ;;
  'easy-mesh installed') [[ -f "$EASY_MESH_CORE" ]] ;;
  'easy-mesh install')
    echo attempt >> "$EASY_MESH_ATTEMPTS"
    if [[ "${TEST_EASY_MESH:-}" == signature ]]; then
      echo 'invalid Easy-Mesh release signature' >&2
      exit 1
    fi
    if [[ "${TEST_EASY_MESH:-}" == timeout || ! -f "$BP_INSTALL_DOWNLOAD_DIR/easy-mesh.part" ]]; then
      printf 'saved bytes' > "$BP_INSTALL_DOWNLOAD_DIR/easy-mesh.part"
      echo 'could not reach GitHub for Easy-Mesh: context deadline exceeded (Client.Timeout or context cancellation while reading body)' >&2
      exit 1
    fi
    touch "$EASY_MESH_CORE" ;;
  'daggerconnect install')
    [[ ! -f "$TEST_FAIL_DAGGER" ]] || exit 59
    if [[ -n "${BP_INSTALL_PROGRESS_FILE:-}" ]]; then
      part="$BP_INSTALL_DOWNLOAD_DIR/test.part"
      truncate -s 4194304 "$part"
      printf '10485760\n%s\n' "$part" > "$BP_INSTALL_PROGRESS_FILE"
      sleep 0.8
      rm -f "$BP_INSTALL_PROGRESS_FILE"
    fi
    touch "$DAGGER_CORE"; echo daggerconnect >> "$CORE_EVENTS" ;;
  'gost-3 install'|'gost-2 install')
    mkdir "$CORE_LOCK" || exit 41
    trap 'rmdir "$CORE_LOCK"' EXIT
    printf 'start %s\n' "$1" >> "$CORE_EVENTS"
    echo 'Get:25 http://example.invalid/ubuntu Packages [100 kB]'
    sleep 0.1
    if [[ "$1" == gost-3 ]]; then touch "$INSTALLED_CORE"; else touch "$SECOND_CORE"; fi
    printf 'done %s\n' "$1" >> "$CORE_EVENTS" ;;
  '') exit 0 ;;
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
    --connect-timeout|--max-time|--speed-limit|--speed-time|-C|-D) shift ;;
  esac
  shift
done
printf '%s\n' "${1##*/}" >> "$FETCH_EVENTS"
case "$1" in
  */SHA256SUMS)
    [[ "${TEST_NO_RELEASE:-}" != 1 ]] || exit 22
    cp "$TEST_SUMS" "$3" ;;
  */naiveproxy-*.tar.xz) cp "$NAIVE_ARCHIVE" "$3" ;;
  *) cp "$TEST_ARCHIVE" "$3" ;;
esac
`, 0700)
	// Installer tests must never reach the host's actual panel service.
	write(filepath.Join(binDir, "systemctl"), `#!/usr/bin/env bash
case "$*" in
  'is-active --quiet backpack-webui.service') [[ -f "$TEST_PANEL_ACTIVE" ]] ;;
  'restart backpack-webui.service')
    version="$("$TEST_BINARY" -v)"
    version="${version%%$'\n'*}"
    printf '%s\n' "$version" >> "$TEST_RESTART_LOG"
    [[ ! -f "$TEST_FAIL_RESTART" || "$version" == v2.0.11-previous || "$version" == v2.0.0 ]] ;;
  *) exit 3 ;;
esac
`, 0700)
	env := []string{
		"PATH=" + binDir + ":" + os.Getenv("PATH"),
		"HOME=" + dir,
		"INSTALLED_CORE=" + filepath.Join(dir, "gost-installed"),
		"SECOND_CORE=" + filepath.Join(dir, "gost2-installed"),
		"SING_BOX_CORE=" + filepath.Join(dir, "sing-box-installed"),
		"NAIVE_ARCHIVE=" + naiveArchive,
		"DAGGER_CORE=" + filepath.Join(dir, "dagger-installed"),
		"EASY_MESH_CORE=" + filepath.Join(dir, "easy-mesh-installed"),
		"EASY_MESH_ATTEMPTS=" + filepath.Join(dir, "easy-mesh-attempts"),
		"TEST_FAIL_DAGGER=" + filepath.Join(dir, "dagger-fails"),
		"CORE_LOCK=" + filepath.Join(dir, "core-lock"),
		"CORE_EVENTS=" + filepath.Join(dir, "core-events"),
		"TEST_ARCHIVE=" + archive,
		"TEST_SUMS=" + sums,
		"FETCH_EVENTS=" + filepath.Join(dir, "fetch-events"),
		"TEST_BINARY=" + binary,
		"TEST_PANEL_ACTIVE=" + filepath.Join(dir, "panel-active"),
		"TEST_RESTART_LOG=" + filepath.Join(dir, "panel-restarts"),
		"TEST_FAIL_RESTART=" + filepath.Join(dir, "restart-fails"),
		"TEST_BAD_CONFIG=" + filepath.Join(dir, "bad-config"),
	}
	run := func(path, cores string, success bool, extraEnv ...string) string {
		t.Helper()
		cmd := exec.Command("bash", path)
		cmd.Env = append(append([]string(nil), env...), "TERM=xterm-256color")
		if cores != "" {
			cmd.Env = append(cmd.Env, "BP_HELPERS="+cores)
		}
		cmd.Env = append(cmd.Env, extraEnv...)
		out, err := cmd.CombinedOutput()
		if (err == nil) != success {
			t.Fatalf("installer returned %v\n%s", err, out)
		}
		if strings.Contains(string(out), "\x1b[2J") {
			t.Fatalf("installer cleared redirected output\n%s", out)
		}
		return string(out)
	}

	run(scriptPath, "gost", true)
	naiveBinary := filepath.Join(dir, "lib", "helpers", "naive", "v154.0.8037.49-5-amd64", "naive")
	for _, path := range []string{filepath.Join(dir, "sing-box-installed"), naiveBinary} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("installing an optional core did not install the default helper: %v", err)
		}
	}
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

	if err := os.Remove(filepath.Join(dir, "gost-installed")); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(dir, "core-events"), "", 0600)
	out := run(scriptPath, "gost,gost-v2", true)
	if got, err := os.ReadFile(filepath.Join(dir, "core-events")); err != nil ||
		string(got) != "start gost-3\ndone gost-3\nstart gost-2\ndone gost-2\n" {
		t.Fatalf("core downloads must finish sequentially: %q, %v", got, err)
	}
	for _, repo := range []string{"https://github.com/Alfred-1313/GOST-3", "https://github.com/Alfred-1313/GOST-2"} {
		if !strings.Contains(out, repo) {
			t.Fatalf("download report did not name %s\n%s", repo, out)
		}
	}
	if files, err := filepath.Glob(filepath.Join(installDir, ".install-step.*")); err != nil || len(files) != 0 {
		t.Fatalf("installer left progress files: %v, %v", files, err)
	}
	if scriptTool, err := exec.LookPath("script"); err == nil {
		for _, name := range []string{"gost-installed", "gost2-installed"} {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(scriptTool, "-qec", fmt.Sprintf("stty rows 30 cols 120; bash %q", scriptPath), "/dev/null")
		cmd.Env = append(append([]string(nil), env...), "TERM=xterm-256color", "BP_HELPERS=gost,gost-v2")
		board, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("interactive installer failed: %v\n%s", err, board)
		}
		if !strings.Contains(string(board), "Source: https://github.com/Alfred-1313/") ||
			!strings.Contains(string(board), "Sequential") || strings.Contains(string(board), "Get:25") {
			t.Fatalf("interactive installer must show source and phase without raw APT rows\n%s", board)
		}

		if err := os.Remove(binary); err != nil {
			t.Fatal(err)
		}
		cmd = exec.Command(scriptTool, "-qec", fmt.Sprintf("stty rows 24 cols 80; bash %q </dev/null", scriptPath), "/dev/null")
		cmd.Env = append(append([]string(nil), env...), "TERM=xterm-256color")
		cmd.Stdin = strings.NewReader("wrong\n1\nwrong\n12\n0,13\n0\n")
		picker, err := cmd.CombinedOutput()
		if err != nil || strings.Count(string(picker), "Invalid selection") != 3 ||
			!strings.Contains(string(picker), "Enter 0, 1, 2, or 3.") ||
			!strings.Contains(string(picker), "Choose cores") || !strings.Contains(string(picker), "0/17 installed") ||
			!strings.Contains(string(picker), "[ 1 ]") ||
			strings.Count(string(picker), "\x1b[2J") != 3 ||
			!strings.Contains(string(picker), "Installation complete.") {
			t.Fatalf("the colored picker should accept a valid choice after invalid input: %v\n%s", err, picker)
		}
		if strings.Contains(string(picker), "DaggerConnect Free") || strings.Contains(string(picker), "itsFLoKi/daggerConnect") {
			t.Fatalf("the picker must not offer a second legacy DaggerConnect core\n%s", picker)
		}
		first := strings.Index(string(picker), "Included cores")
		included := strings.Index(string(picker), "[ 0 ]   Install included cores")
		optional := strings.Index(string(picker), "Optional cores")
		backhaul := strings.Index(string(picker), "[ 1 ]   Backhaul")
		waterwall := strings.Index(string(picker), "[ 2 ]   WaterWall")
		if first < 0 || included <= first || optional <= included || backhaul <= optional || waterwall <= backhaul {
			t.Fatalf("included cores must appear above the numbered optional cores\n%s", picker)
		}
		defaults := string(picker)[first:included]
		for _, name := range []string{"BackPack", "sing-box", "NaiveProxy"} {
			if !strings.Contains(defaults, "          "+name) {
				t.Fatalf("missing unnumbered included core %s\n%s", name, picker)
			}
		}
		cmd = exec.Command(scriptTool, "-qec", fmt.Sprintf("stty rows 24 cols 80; bash %q </dev/null", scriptPath), "/dev/null")
		cmd.Env = append(append([]string(nil), env...), "TERM=xterm-256color")
		cmd.Stdin = strings.NewReader("1\n19\n0,9\n")
		picker, err = cmd.CombinedOutput()
		greenGOST := "\x1b[38;2;96;211;148m  [ 9 ]   GOST 3"
		if err != nil || !strings.Contains(string(picker), "Select cores:") ||
			!strings.Contains(string(picker), greenGOST) || !strings.Contains(string(picker), "[ 10 ]  GOST 2") ||
			!strings.Contains(string(picker), "[ 19 ]  Next page") || !strings.Contains(string(picker), "Page 2/2") ||
			strings.Count(string(picker), "\x1b[2J") != 4 ||
			!strings.Contains(string(picker), "\x1b[38;2;96;211;148m          NaiveProxy") ||
			strings.Contains(string(picker), "[ 12 ]  sing-box") || strings.Contains(string(picker), "[ 13 ]  NaiveProxy") ||
			!strings.Contains(string(picker), "[ 17 ]  All optional cores") || !strings.Contains(string(picker), "Not installed") {
			t.Fatalf("the paged picker must mark installed cores and accept 0 with an optional core: %v\n%s", err, picker)
		}
		if log, err := os.ReadFile(filepath.Join(dir, "log", "install.log")); err != nil ||
			!strings.Contains(string(log), "Optional cores selected: gost\n") {
			t.Fatalf("selecting 0 with GOST 3 must keep the optional selection: %v\n%s", err, log)
		}
		cmd = exec.Command(scriptTool, "-qec", fmt.Sprintf("stty rows 13 cols 34; bash %q </dev/null", scriptPath), "/dev/null")
		cmd.Env = append(append([]string(nil), env...), "TERM=xterm-256color", "NO_COLOR=1")
		cmd.Stdin = strings.NewReader("1\n19\n20\n18\n0\n")
		picker, err = cmd.CombinedOutput()
		if err != nil || strings.Count(string(picker), "Page 1/5") != 2 ||
			!strings.Contains(string(picker), "Page 2/5  19 Next  20 Prev") ||
			strings.Contains(string(picker), "Installation complete.") {
			t.Fatalf("the narrow picker must page in both directions and return without installing: %v\n%s", err, picker)
		}

		cmd = exec.Command(scriptTool, "-qec", fmt.Sprintf("stty rows 35 cols 45; bash %q </dev/null", localScript), "/dev/null")
		cmd.Env = append(append([]string(nil), env...), "TERM=xterm-256color", "NO_COLOR=1")
		cmd.Stdin = strings.NewReader("1\n0\n")
		picker, err = cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(picker), "[ 12 ]  sing-box") ||
			!strings.Contains(string(picker), "[ 13 ]  NaiveProxy") || strings.Contains(string(picker), "\x1b[38;2;") {
			t.Fatalf("an offline install must keep these cores optional, with readable uncolored choices: %v\n%s", err, picker)
		}
	}
	installedBytes, err := os.ReadFile(filepath.Join(payload, "backpack"))
	if err != nil {
		t.Fatal(err)
	}
	write(sums, checksum+fmt.Sprintf("# binary-sha256 %s %x\n", asset, sha256.Sum256(installedBytes)), 0600)
	write(filepath.Join(dir, "fetch-events"), "", 0600)
	write(filepath.Join(dir, "core-events"), "", 0600)
	out = run(scriptPath, "gost,gost-v2", true)
	if requests, err := os.ReadFile(filepath.Join(dir, "fetch-events")); err != nil || len(requests) != 0 {
		t.Fatalf("selecting optional cores must reuse working BackPack without fetching release metadata, got %q, %v\n%s", requests, err, out)
	}
	if events, err := os.ReadFile(filepath.Join(dir, "core-events")); err != nil || len(events) != 0 {
		t.Fatalf("already installed cores were downloaded again: %q, %v\n%s", events, err, out)
	}
	if !strings.Contains(out, "sing-box is already installed. Skipping download.") ||
		!strings.Contains(out, "NaiveProxy is already installed. Skipping download.") {
		t.Fatalf("rerun did not reuse both default helpers\n%s", out)
	}
	write(sums, checksum, 0600)
	write(filepath.Join(dir, "core-events"), "", 0600)
	out = run(scriptPath, "daggerconnect,dagger-free", true)
	if got, err := os.ReadFile(filepath.Join(dir, "core-events")); err != nil || string(got) != "daggerconnect\n" ||
		!strings.Contains(out, "DaggerConnect       Installed") {
		t.Fatalf("both DaggerConnect selection IDs must install the same core once: %q, %v\n%s", got, err, out)
	}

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

	original := "#!/usr/bin/env bash\n[[ \"$1\" == -v ]] && printf 'v2.0.0\\nhttps://github.com/AminMGMT/BackPack\\n'\n"
	configPath := filepath.Join(dir, "etc", "original-tunnel.toml")
	installPath := filepath.Join(dir, "etc", "install_path")
	unitDir := filepath.Join(dir, "units")
	if err := os.Mkdir(unitDir, 0700); err != nil {
		t.Fatal(err)
	}
	unitPath := filepath.Join(unitDir, "backpack-original-tunnel.service")
	tunnel := "[server]\nbind_addr = \":1234\"\ntoken = \"keep-this-token\"\n"
	unit := "[Service]\nExecStart=/usr/local/bin/backpack -c /etc/backpack/original-tunnel.toml\n"
	write(configPath, tunnel, 0600)
	write(unitPath, unit, 0644)
	write(installPath, "/existing/install/path\n", 0644)
	write(filepath.Join(dir, "panel-active"), "", 0600)
	write(binary, original, 0700)
	checkFile := func(path, want string) {
		t.Helper()
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("%s did not retain its expected contents: %v", filepath.Base(path), err)
		}
	}
	out = run(scriptPath, "gost", false, "TEST_FORK_SOURCE=1", "TEST_NO_RELEASE=1")
	if !strings.Contains(out, "Could not check the fork release") {
		t.Fatalf("missing fork release was not reported\n%s", out)
	}
	checkFile(binary, original)
	write(filepath.Join(dir, "bad-config"), "", 0600)
	out = run(scriptPath, "gost", false, "TEST_FORK_SOURCE=1")
	if !strings.Contains(out, "could not validate original-tunnel.toml") {
		t.Fatalf("incompatible original config was not reported\n%s", out)
	}
	checkFile(binary, original)
	if err := os.Remove(filepath.Join(dir, "bad-config")); err != nil {
		t.Fatal(err)
	}
	write(restarts, "", 0600)
	write(filepath.Join(dir, "restart-fails"), "", 0600)
	run(scriptPath, "gost", false, "TEST_FORK_SOURCE=1")
	checkFile(binary, original)
	checkFile(restarts, "v2.0.11-test\nv2.0.0\n")
	if err := os.Remove(filepath.Join(dir, "restart-fails")); err != nil {
		t.Fatal(err)
	}
	write(restarts, "", 0600)
	out = run(scriptPath, "gost", true, "TEST_FORK_SOURCE=1")
	if !strings.Contains(out, "Original BackPack detected") || !strings.Contains(out, "Original BackPack backed up") {
		t.Fatalf("the install with selected cores did not adopt the original BackPack\n%s", out)
	}
	if installed, err := exec.Command(binary, "-v").CombinedOutput(); err != nil || !strings.HasPrefix(string(installed), "v2.0.11-test\n") {
		t.Fatalf("the fork was not installed: %v\n%s", err, installed)
	}
	checkFile(configPath, tunnel)
	checkFile(installPath, "/existing/install/path\n")
	checkFile(unitPath, unit)
	checkFile(restarts, "v2.0.11-test\n")
	backups, err := filepath.Glob(filepath.Join(installDir, "backups", "pre-fork.*"))
	if err != nil || len(backups) != 2 {
		t.Fatalf("expected recovery backups for both attempts: %v, %v", backups, err)
	}
	for _, backup := range backups {
		checkFile(filepath.Join(backup, "backpack"), original)
		checkFile(filepath.Join(backup, "config", "original-tunnel.toml"), tunnel)
		checkFile(filepath.Join(backup, "units", "backpack-original-tunnel.service"), unit)
		if mode, err := os.Stat(backup); err != nil || mode.Mode().Perm() != 0700 {
			t.Fatalf("the migration backup is not private: %v", err)
		}
	}
	if err := os.Remove(filepath.Join(dir, "panel-active")); err != nil {
		t.Fatal(err)
	}

	if scriptTool, err := exec.LookPath("script"); err == nil {
		for _, tc := range []struct {
			name, saved, input, events               string
			existing, resume, colorless, retry, core bool
			backToMenu, exitFromMenu                 bool
			easyMesh                                 string
			attempts                                 int
			screens                                  int
		}{
			{name: "fresh-option-3", input: "3\n", events: "daggerconnect\n"},
			{name: "repeat-option-3", existing: true, input: "3\n", events: "daggerconnect\n"},
			{name: "keyboard-option-3", existing: true, input: "\x1b[B\x1b[B\x1b[B\x1b[B\n", events: "daggerconnect\n"},
			{name: "option-3-already-installed", existing: true, input: "3\n", core: true},
			{name: "resume-before-backpack-installed", resume: true, saved: "dagger-free", input: "1\n", events: "daggerconnect\n"},
			{name: "resume-option-3", existing: true, resume: true, saved: "dagger-free", input: "wrong\n\n3\n1\n", events: "daggerconnect\n", screens: 3},
			{name: "back-to-menu-then-resume", existing: true, resume: true, saved: "dagger-free", input: "0\n1\n1\n", events: "daggerconnect\n", backToMenu: true, screens: 5},
			{name: "back-to-menu-then-exit", existing: true, resume: true, saved: "dagger-free", input: "0\n0\n", backToMenu: true, exitFromMenu: true, screens: 3},
			{name: "fresh-core-picker-back", input: "18\n0\n", backToMenu: true, exitFromMenu: true, screens: 3},
			{name: "core-picker-back-to-resume", existing: true, resume: true, saved: "dagger-free", input: "2\n18\n1\n", events: "daggerconnect\n", screens: 5},
			{name: "core-picker-back-preserves-plan", existing: true, resume: true, saved: "dagger-free", input: "2\n18\n0\n0\n", backToMenu: true, exitFromMenu: true, screens: 5},
			{name: "replace-saved-selection", existing: true, resume: true, saved: "gost,gost-v2", input: "2\n3\n", events: "daggerconnect\n"},
			{name: "replace-with-backpack-only", existing: true, resume: true, saved: "gost,gost-v2", input: "2\n0\n"},
			{name: "resume-backpack-only", existing: true, resume: true, input: "1\n"},
			{name: "resume-without-colors", existing: true, resume: true, colorless: true, saved: "dagger-free", input: "1\n", events: "daggerconnect\n"},
			{name: "retry-failed-selection", input: "3\n", events: "daggerconnect\n", retry: true},
			{name: "easy-mesh-resumes-after-timeout", existing: true, input: "15\n", easyMesh: "recover", attempts: 2},
			{name: "easy-mesh-timeout-retains-the-plan", existing: true, input: "15\n", easyMesh: "timeout", attempts: 3},
			{name: "easy-mesh-signature-error-is-not-retried", existing: true, input: "15\n", easyMesh: "signature", attempts: 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				pending := filepath.Join(installDir, ".installer", "pending")
				if err := os.RemoveAll(pending); err != nil {
					t.Fatal(err)
				}
				for _, path := range []string{binary, filepath.Join(dir, "dagger-installed"), filepath.Join(dir, "easy-mesh-installed")} {
					if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
				write(filepath.Join(dir, "core-events"), "", 0600)
				write(filepath.Join(dir, "fetch-events"), "", 0600)
				write(filepath.Join(dir, "easy-mesh-attempts"), "", 0600)
				write(sums, checksum+fmt.Sprintf("# binary-sha256 %s %x\n", asset, sha256.Sum256(installedBytes)), 0600)
				existingBinary := string(installedBytes) + "\n# Existing build with a different checksum\n"
				if tc.existing {
					write(binary, existingBinary, 0700)
				}
				if tc.core {
					write(filepath.Join(dir, "dagger-installed"), "", 0600)
				}
				var savedPlan string
				if tc.resume {
					if err := os.MkdirAll(pending, 0700); err != nil {
						t.Fatal(err)
					}
					originallyInstalled := 0
					if tc.existing {
						originallyInstalled = 1
					}
					savedPlan = fmt.Sprintf("amd64:0:0:0\n%d\n1\n%s\n", originallyInstalled, tc.saved)
					write(filepath.Join(pending, "plan"), savedPlan, 0600)
					if tc.existing && tc.saved == "" {
						write(filepath.Join(pending, "backpack.sha256"), fmt.Sprintf("%x\n", sha256.Sum256([]byte(existingBinary))), 0600)
					}
				}
				runInteractive := func(input string) ([]byte, error) {
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					cmd := exec.CommandContext(ctx, scriptTool, "-qec", fmt.Sprintf("stty rows 30 cols 100; bash %q </dev/null", scriptPath), "/dev/null")
					cmd.Env = append(append([]string(nil), env...), "TERM=xterm-256color", "LC_ALL=C.UTF-8")
					cmd.Env = append(cmd.Env, "TEST_EASY_MESH="+tc.easyMesh)
					if tc.colorless {
						cmd.Env = append(cmd.Env, "NO_COLOR=1")
					}
					cmd.Stdin = strings.NewReader("1\n" + input)
					return cmd.CombinedOutput()
				}
				if tc.retry {
					failure := filepath.Join(dir, "dagger-fails")
					write(failure, "", 0600)
					output, err := runInteractive(tc.input)
					plan, planErr := os.ReadFile(filepath.Join(pending, "plan"))
					if err == nil || planErr != nil || string(plan) != "amd64:0:0:0\n0\n1\ndagger-free\n" {
						t.Fatalf("failed installation did not retain the exact selection: %v, plan %q, %v\n%s", err, plan, planErr, output)
					}
					if err := os.Remove(failure); err != nil {
						t.Fatal(err)
					}
					write(filepath.Join(dir, "fetch-events"), "", 0600)
					tc.input = "1\n"
				}
				output, err := runInteractive(tc.input)
				failed := tc.easyMesh == "timeout" || tc.easyMesh == "signature"
				if (err != nil) != failed {
					t.Fatalf("unexpected installation result: %v\n%s", err, output)
				}
				if tc.easyMesh != "" {
					attempts, readErr := os.ReadFile(filepath.Join(dir, "easy-mesh-attempts"))
					if readErr != nil || strings.Count(string(attempts), "attempt\n") != tc.attempts {
						t.Fatalf("unexpected Easy-Mesh attempts: %q, %v\n%s", attempts, readErr, output)
					}
					if strings.Contains(string(output), "Recent installer messages") || strings.Contains(string(output), "context deadline exceeded") {
						t.Fatalf("raw download errors belong in the full transcript\n%s", output)
					}
					if failed {
						plan, readErr := os.ReadFile(filepath.Join(pending, "plan"))
						if readErr != nil || string(plan) != "amd64:0:0:0\n1\n1\neasytier\n" {
							t.Fatalf("failed Easy-Mesh install did not retain the saved selection: %q, %v", plan, readErr)
						}
						if tc.easyMesh == "timeout" {
							part, readErr := os.ReadFile(filepath.Join(pending, "easytier", "easy-mesh.part"))
							if readErr != nil || string(part) != "saved bytes" || !strings.Contains(string(output), "GitHub download interrupted after 3 attempts.") {
								t.Fatalf("failed retry did not keep the partial transfer or show its cause: %q, %v\n%s", part, readErr, output)
							}
						}
						return
					}
				}
				if got, err := os.ReadFile(filepath.Join(dir, "core-events")); err != nil || string(got) != tc.events {
					t.Fatalf("installation exceeded the chosen cores: got %q, want %q, error %v\n%s", got, tc.events, err, output)
				}
				wantFetch := ""
				if (!tc.existing && !tc.retry && !tc.exitFromMenu) || tc.input == "2\n0\n" {
					wantFetch = "SHA256SUMS\n" + asset + "\n"
				}
				if got, err := os.ReadFile(filepath.Join(dir, "fetch-events")); err != nil || string(got) != wantFetch {
					t.Fatalf("unexpected BackPack downloads: got %q, want %q, error %v", got, wantFetch, err)
				}
				if tc.existing && wantFetch == "" {
					if got, err := os.ReadFile(binary); err != nil || string(got) != existingBinary {
						t.Fatalf("installer replaced working BackPack: %v", err)
					}
				}
				text := string(output)
				clear, menuStart := strings.Index(text, "\x1b[2J"), strings.Index(text, "Server setup")
				if clear < 0 || menuStart <= clear ||
					strings.Contains(text, "\x1b[?1049") || strings.Contains(text, "\x1b[3J") {
					t.Fatalf("installer must clear the visible screen without erasing scrollback\n%s", output)
				}
				if tc.screens != 0 && strings.Count(text, "\x1b[2J") != tc.screens {
					t.Fatalf("expected one clear per screen (%d total)\n%s", tc.screens, output)
				}
				if tc.resume || tc.retry {
					menu := strings.Index(text, "BackPack / Resume setup")
					if menu < 0 || !strings.Contains(text, "[ 1 ]  Continue saved setup") ||
						!strings.Contains(text, "Saved cores") || !strings.Contains(text, "[ 0 ]  Back to main menu") {
						t.Fatalf("resume menu must show the saved selection\n%s", output)
					}
					if tc.colorless == strings.Contains(text[:menu], "\x1b[38;2;") {
						t.Fatalf("resume menu did not respect NO_COLOR\n%s", output)
					}
				}
				if tc.backToMenu && strings.Count(text, "Server setup") != 2 {
					t.Fatalf("Back did not return to the main menu\n%s", output)
				}
				if tc.exitFromMenu {
					got, err := os.ReadFile(filepath.Join(pending, "plan"))
					if tc.resume && (err != nil || string(got) != savedPlan) {
						t.Fatalf("going back and exiting changed the saved plan: %q, %v", got, err)
					}
					if !tc.resume && !os.IsNotExist(err) {
						t.Fatalf("going back from a fresh selection saved a plan: %v", err)
					}
					if strings.Contains(text, "BackPack / Installation results") {
						t.Fatalf("exiting from the main menu reported an installation\n%s", output)
					}
					return
				}
				if tc.events != "" {
					start, end := strings.Index(text, "Sequential"), strings.Index(text, "BackPack / Installation results")
					if start < 0 || end <= start || !strings.Contains(text[start:end], "Selected 4") ||
						strings.Contains(text[start:end], "Alfred-1313/GOST-3") || strings.Contains(text[start:end], "Alfred-1313/WaterWall") {
						t.Fatalf("live progress must show the default set and the chosen optional core\n%s", output)
					}
					const progress = "◔  40%  4.0 MiB / 10.0 MiB  |  6.0 MiB left"
					found := false
					lines := strings.Split(text[start:end], "\n")
					for i, line := range lines[1:] {
						if strings.Contains(lines[i], "Source: https://github.com/Alfred-1313/DaggerConnect") && strings.Contains(line, progress) {
							found = true
							break
						}
					}
					if !found {
						t.Fatalf("missing measured download progress immediately below the source\n%s", output)
					}
				}
				if _, err := os.Stat(pending); !os.IsNotExist(err) {
					t.Fatalf("successful installation left an unfinished plan: %v", err)
				}
			})
		}
	}
}
