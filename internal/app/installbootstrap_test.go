package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallerBootstrapUsesReleaseUnlessSourceRequested(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses Linux installer paths")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("requires bash")
	}
	source, err := os.ReadFile("../../install-source.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, requested := range []string{"", "1"} {
		t.Run("source="+requested, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, body string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("bootstrap.sh", strings.ReplaceAll(strings.ReplaceAll(string(source), "\r\n", "\n"), "if (( EUID != 0 )); then", "if false; then"))
			write("git", `#!/usr/bin/env bash
if [[ "$1" == clone ]]; then
  echo 'Cloning into backpack-source...' >&2
  mkdir -p backpack-source/.git
  cp "$TEST_INSTALLER" backpack-source/install.sh
  exit
fi
[[ "$1" == -C && "$2" == backpack-source ]] || exit 2
shift 2
case "$*" in
  'remote get-url origin') echo 'https://github.com/Alfred-1313/BackPack.git' ;;
  'branch --show-current') echo main ;;
  'status --porcelain') ;;
  'pull --ff-only --quiet origin main')
    echo 'From https://github.com/Alfred-1313/BackPack' >&2
    echo 'Fast-forward'
    [[ -z ${TEST_PULL_ERROR:-} ]] || { echo 'GitHub unavailable' >&2; exit 1; }
    ;;
  *) exit 2 ;;
esac
`)
			write("installer", "#!/usr/bin/env bash\nprintf 'build=%s helpers=%s args=%s\\n' \"$BP_BUILD_FROM_SOURCE\" \"$BP_HELPERS\" \"$*\"\n")
			var env []string
			for _, item := range os.Environ() {
				if !strings.HasPrefix(item, "BP_BUILD_FROM_SOURCE=") && !strings.HasPrefix(item, "BP_HELPERS=") && !strings.HasPrefix(item, "PATH=") {
					env = append(env, item)
				}
			}
			env = append(env, "PATH="+dir+":"+os.Getenv("PATH"), "BP_HELPERS=gost", "TEST_INSTALLER="+filepath.Join(dir, "installer"))
			want := requested
			if requested == "" {
				want = "0"
			} else {
				env = append(env, "BP_BUILD_FROM_SOURCE="+requested)
			}
			run := func(extra string) (string, error) {
				cmd := exec.Command("bash", filepath.Join(dir, "bootstrap.sh"), "link", "apply", "test-link")
				cmd.Dir = dir
				cmd.Env = append(append([]string(nil), env...), extra)
				out, err := cmd.CombinedOutput()
				return string(out), err
			}
			for _, step := range []string{"clone", "pull"} {
				out, err := run("TEST_PULL_ERROR=")
				if err != nil || out != "build="+want+" helpers=gost args=link apply test-link\n" {
					t.Fatalf("bootstrap %s did not quietly forward installation mode and selection: %v\n%s", step, err, out)
				}
			}
			out, err := run("TEST_PULL_ERROR=1")
			if err == nil || !strings.Contains(out, "GitHub unavailable") || strings.Contains(out, "args=link apply test-link") {
				t.Fatalf("bootstrap failed to report the Git error: %v\n%s", err, out)
			}
		})
	}
}
