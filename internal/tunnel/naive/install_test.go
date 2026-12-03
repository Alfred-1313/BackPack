package naive

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNaiveOfficialClientInstall(t *testing.T) {
	if os.Getenv("BP_TEST_NAIVE_INSTALL") != "1" {
		t.Skip("downloads the pinned official client")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	root := t.TempDir()
	if err := installClient(ctx, root, "amd64"); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(root, ClientVersion+"-amd64", "naive")
	out, err := exec.CommandContext(ctx, binary, "--version").CombinedOutput()
	if err != nil || !strings.Contains(string(out), strings.TrimSuffix(strings.TrimPrefix(ClientVersion, "v"), "-5")) {
		t.Fatalf("client version: %s %v", out, err)
	}
	if err := installClient(ctx, root, "amd64"); err != nil {
		t.Fatalf("existing client: %v", err)
	}
}

func TestActiveNaiveClientAcceptsOnlyAnInstalledReleaseTag(t *testing.T) {
	root := t.TempDir()
	path := releasePath(root, "amd64", "v154.0.8037.49-6")
	if err := os.Mkdir(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("test executable"), 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "active-amd64")
	for _, candidate := range []struct{ tag, want string }{
		{"v154.0.8037.49-6", path}, {"v154.0.8037.49-7", ""}, {"../arbitrary-binary", ""},
	} {
		if err := os.WriteFile(marker, []byte(candidate.tag+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if got := activeClient(root, "amd64"); got != candidate.want {
			t.Errorf("%s resolves to %q, want %q", candidate.tag, got, candidate.want)
		}
	}
}
