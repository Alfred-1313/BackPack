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
