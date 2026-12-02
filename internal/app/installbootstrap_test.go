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
			write("git", "#!/usr/bin/env bash\n[[ \"$1\" == clone ]] || exit 2\nmkdir backpack-source\ncp \"$TEST_INSTALLER\" backpack-source/install.sh\n")
			write("installer", "#!/usr/bin/env bash\nprintf 'build=%s helpers=%s args=%s\\n' \"$BP_BUILD_FROM_SOURCE\" \"$BP_HELPERS\" \"$*\"\n")
			cmd := exec.Command("bash", filepath.Join(dir, "bootstrap.sh"), "link", "apply", "test-link")
			cmd.Dir = dir
			for _, item := range os.Environ() {
				if !strings.HasPrefix(item, "BP_BUILD_FROM_SOURCE=") && !strings.HasPrefix(item, "BP_HELPERS=") && !strings.HasPrefix(item, "PATH=") {
					cmd.Env = append(cmd.Env, item)
				}
			}
			cmd.Env = append(cmd.Env, "PATH="+dir+":"+os.Getenv("PATH"), "BP_HELPERS=gost", "TEST_INSTALLER="+filepath.Join(dir, "installer"))
			want := requested
			if requested == "" {
				want = "0"
			} else {
				cmd.Env = append(cmd.Env, "BP_BUILD_FROM_SOURCE="+requested)
			}
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(out), "build="+want+" helpers=gost args=link apply test-link") {
				t.Fatalf("bootstrap did not forward installation mode and selection: %v\n%s", err, out)
			}
		})
	}
}
