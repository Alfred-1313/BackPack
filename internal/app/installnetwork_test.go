package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestInstallerNetworkMenu(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("uses Ubuntu amd64 installer paths and a Linux PTY")
	}
	pty, err := exec.LookPath("script")
	if err != nil {
		t.Skip("requires the script command")
	}
	source, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	const deb822 = "Types: deb\nURIs: http://archive.ubuntu.com/ubuntu\nSuites: noble noble-updates\nSigned-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg\n\nTypes: deb\nURIs: https://packages.example.com/ubuntu\nSuites: noble\n"
	const legacy = "# APT sources\ndeb http://archive.ubuntu.com/ubuntu noble main\ndeb https://packages.example.com/ubuntu noble main\n"
	const resolv = "nameserver 192.0.2.40\nsearch example.com\noptions timeout:2\n"
	const selectedMirror = "https://ubuntu.shatel.ir/ubuntu"
	for _, tc := range []struct {
		name, input, sources string
		gum                  string
		fail, resolved, back bool
		screens              int
	}{
		{name: "mirror-deb822", input: "2\n1\n\n0\n", sources: deb822, screens: 4},
		{name: "mirror-legacy", input: "2\n1\n\n0\n", sources: legacy, screens: 4},
		{name: "mirror-apt-failure", input: "2\n1\n\n0\n", sources: deb822, fail: true, screens: 4},
		{name: "mirror-back", input: "2\nwrong\n0\n0\n", sources: deb822, back: true, screens: 3},
		{name: "dns-count-back", input: "3\n8\n0\n0\n", back: true, screens: 3},
		{name: "dns-confirmation-back", input: "3\n2\n0\n0\n0\n", back: true, screens: 5},
		{name: "dns-reselect-count", input: "3\n2\n0\n1\ny\n0\n0\n", screens: 6},
		{name: "dns-apply", input: "3\n2\ny\n\n0\n", screens: 4},
		{name: "dns-keyboard", input: "\x1b[A\x1b[A\n\x1b[B\x1b[B\n\x1b[B\n\n0\n", screens: 4},
		{name: "gum-selection", gum: "[ 3 ]  DNS", input: "g2\ny\n\n0\n", screens: 4},
		{name: "gum-fallback", gum: "invalid option", input: "g3\n2\ny\n\n0\n", screens: 4},
		{name: "dns-cancel", input: "3\n2\nn\n\n0\n", screens: 4},
		{name: "dns-rollback", input: "3\n2\ny\n\n0\n", fail: true, screens: 4},
		{name: "dns-resolved", input: "3\n2\ny\n\n0\n", resolved: true, screens: 4},
		{name: "dns-resolved-rollback", input: "3\n2\ny\n\n0\n", resolved: true, fail: true, screens: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, data string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("os-release", "ID=ubuntu\nVERSION_CODENAME=noble\n")
			if tc.resolved {
				write("stub-resolv.conf", "nameserver 127.0.0.53\n")
				if err := os.Symlink(filepath.Join(dir, "stub-resolv.conf"), filepath.Join(dir, "resolv.conf")); err != nil {
					t.Fatal(err)
				}
			} else {
				write("resolv.conf", resolv)
			}
			sourcesFile := "ubuntu.sources"
			if tc.sources == legacy {
				sourcesFile = "sources.list"
			}
			if tc.sources != "" {
				write(sourcesFile, tc.sources)
			}
			script := strings.NewReplacer(
				"if [[ $EUID -ne 0 ]]", "if false",
				"/root/BackPack", dir+"/install",
				"/etc/backpack", dir+"/etc-backpack",
				"/etc/os-release", dir+"/os-release",
				"/etc/apt/sources.list.d/ubuntu.sources", dir+"/ubuntu.sources",
				"/etc/apt/sources.list", dir+"/sources.list",
				"/etc/resolv.conf", dir+"/resolv.conf",
				"/run/systemd/resolve/*", dir+"/stub-resolv.conf",
				"/etc/systemd/resolved.conf.d/90-backpack-dns.conf", dir+"/resolved/90-backpack-dns.conf",
			).Replace(string(source))
			write("install.sh", script)
			if tc.gum != "" {
				write("gum", "#!/usr/bin/env bash\n[[ \"$1\" == choose ]] || exit 1\nprintf '%s\\n' \"$TEST_GUM\"\n")
			}
			write("curl", `#!/usr/bin/env bash
while [[ $# -gt 1 ]]; do
  if [[ "$1" == -o ]]; then destination="$2"; shift; fi
  shift
done
case "$1" in
  *shatel*/InRelease) speed=450000 ;;
  *iranserver*/InRelease) speed=300000 ;;
  *) exit 22 ;;
esac
printf '%s\n' '-----BEGIN PGP SIGNED MESSAGE-----' > "$destination"
printf '%s' "$speed"
`)
			write("apt-get", `#!/usr/bin/env bash
[[ "$*" == *Dir::Etc::sourcelist=* && "$*" == *'APT::Update::Error-Mode=any'* ]] || exit 3
[[ "$TEST_FAIL" != 1 ]]
`)
			write("resolvectl", "#!/usr/bin/env bash\nprintf '%s\\n' 'Global: 192.0.2.40'\n")
			write("systemctl", "#!/usr/bin/env bash\n[[ \"$*\" == *systemd-resolved ]]\n")
			write("dig", `#!/usr/bin/env bash
case "$2" in
  @1.1.1.1) speed=11 ;;
  @9.9.9.9) speed=18 ;;
  @8.8.8.8) speed=31 ;;
  @8.8.4.4) printf ';; ->>HEADER<<- opcode: QUERY, status: NXDOMAIN, id: 1\n'; exit 0 ;;
  github.com.) [[ "$TEST_FAIL" != 1 ]] || exit 1; speed=11 ;;
  *) exit 1 ;;
esac
printf ';; ->>HEADER<<- opcode: QUERY, status: NOERROR, id: 1\nexample.com. 1 IN A 192.0.2.1\n;; Query time: %s msec\n' "$speed"
`)
			ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, pty, "-qec", `bash "$TEST_INSTALLER" </dev/null`, "/dev/null")
			cmd.Env = []string{"TERM=xterm-256color", "LC_ALL=C.UTF-8", "NO_COLOR=1", "PATH=" + dir + ":" + os.Getenv("PATH"),
				"TEST_INSTALLER=" + dir + "/install.sh", "TEST_GUM=" + tc.gum}
			if tc.fail {
				cmd.Env = append(cmd.Env, "TEST_FAIL=1")
			}
			cmd.Stdin = strings.NewReader(tc.input)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("installer menu failed: %v\n%s", err, output)
			}
			text := string(output)
			if strings.Count(text, "\x1b[2J") != tc.screens || strings.Contains(text, "\x1b[3J") {
				t.Fatalf("expected one visible clear per screen (%d total)\n%s", tc.screens, output)
			}
			if tc.back && (strings.Count(text, "Server setup") != 2 ||
				strings.Contains(text, "BackPack / Installation results") || strings.Contains(text, "Running apt-get update")) {
				t.Fatalf("Back must return directly to the main menu without changing settings\n%s", output)
			}
			switch {
			case tc.sources != "":
				header := strings.Index(text, "Ubuntu Mirror Speed Tester")
				probe := strings.Index(text, "✓ [5] "+selectedMirror)
				ranking := strings.Index(text, "Ranking by Speed (Working Mirrors)")
				fastest := strings.Index(text, "\n[1] "+selectedMirror)
				next := strings.Index(text, "\n[2] https://mirror.iranserver.com/ubuntu")
				if header < 0 || probe <= header || ranking <= probe || fastest <= ranking || next <= fastest ||
					!strings.Contains(text, "✗ [1] https://ubuntu.pishgaman.net/ubuntu") ||
					!strings.Contains(text, "Select a mirror number to use (1-2)") {
					t.Fatalf("expected smirror's probe output followed by a ranked selection\n%s", output)
				}
				if tc.back && !strings.Contains(text, "Invalid selection. Enter a mirror number or 0 to go back.") {
					t.Fatalf("invalid mirror selection must keep the prompt available\n%s", output)
				}
				if strings.Contains(text, "Done! Mirror updated successfully.") == (tc.fail || tc.back) {
					t.Fatalf("mirror update success must follow successful APT validation\n%s", output)
				}
				want := tc.sources
				if !tc.fail && !tc.back {
					want = strings.ReplaceAll(want, "http://archive.ubuntu.com/ubuntu", selectedMirror)
				}
				if got, err := os.ReadFile(filepath.Join(dir, sourcesFile)); err != nil || string(got) != want {
					t.Fatalf("unexpected sources: %q, %v\n%s", got, err, output)
				}
			case tc.resolved:
				if link, err := os.Readlink(filepath.Join(dir, "resolv.conf")); err != nil || link != filepath.Join(dir, "stub-resolv.conf") {
					t.Fatalf("resolved symlink changed: %q, %v\n%s", link, err, output)
				}
				got, err := os.ReadFile(filepath.Join(dir, "resolved", "90-backpack-dns.conf"))
				if (tc.fail && !os.IsNotExist(err)) || (!tc.fail && (err != nil || !strings.Contains(string(got), "DNS=1.1.1.1 9.9.9.9"))) {
					t.Fatalf("unexpected resolved config: %q, %v\n%s", got, err, output)
				}
			default:
				want := resolv
				if tc.name == "dns-apply" || tc.name == "dns-keyboard" || tc.gum != "" {
					want = "nameserver 1.1.1.1\nnameserver 9.9.9.9\nsearch example.com\noptions timeout:2\n"
				}
				if tc.name == "dns-reselect-count" {
					want = "nameserver 1.1.1.1\nsearch example.com\noptions timeout:2\n"
					if strings.Count(text, "Testing real DNS replies") != 1 || strings.Count(text, "\n  Fastest working resolvers") != 2 {
						t.Fatalf("changing the count should reuse the probe results\n%s", output)
					}
				}
				if got, err := os.ReadFile(filepath.Join(dir, "resolv.conf")); err != nil || string(got) != want || (!tc.back && !strings.Contains(text, "Fastest working resolvers")) {
					t.Fatalf("unexpected resolver config: %q, %v\n%s", got, err, output)
				}
			}
		})
	}
}
