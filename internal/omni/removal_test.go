package omni

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/app"
)

func TestOmniRemovalRequiresStoppedServiceAndClearedFiles(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires isolated BackPack and systemd directories")
	}
	const name = "qa-legacy-mux"
	const fixture = `#!/bin/sh
case "$1" in
show)
    if [ -e "$OMNI_REMOVAL_TEST_RUNNING" ]; then
        printf '%s\n' 'LoadState=loaded' 'ActiveState=active' 'MainPID=42'
    else
        printf '%s\n' 'LoadState=not-found' 'ActiveState=inactive' 'MainPID=0'
        exit 1
    fi
    ;;
stop)
    case "$OMNI_REMOVAL_TEST_STOP" in
    error) echo 'fixture refuses to stop'; exit 1 ;;
    ignored) exit 0 ;;
    ok) rm -f -- "$OMNI_REMOVAL_TEST_RUNNING" ;;
    esac
    ;;
*) exit 1 ;;
esac
`
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("OMNI_REMOVAL_TEST_RUNNING", filepath.Join(bin, "running"))
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "running"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(app.ConfigDir, "omnitunnel", "inst", name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	conf := filepath.Join(dir, "instance.conf")
	if err := os.WriteFile(conf, []byte("TYPE=mux\nROLE=server\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct{ mode, message string }{{"error", "fixture refuses to stop"}, {"ignored", "is still running"}} {
		t.Setenv("OMNI_REMOVAL_TEST_STOP", tc.mode)
		if err := stopInstanceForRemoval(ctx, name); err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Fatalf("stop %s: %v", tc.mode, err)
		}
		if _, err := os.Stat(conf); err != nil {
			t.Fatal("configuration disappeared after an unconfirmed stop", err)
		}
	}
	t.Setenv("OMNI_REMOVAL_TEST_STOP", "ok")
	if err := stopInstanceForRemoval(ctx, name); err != nil {
		t.Fatal(err)
	}
	unit := filepath.Join(app.ServiceDir, ServiceName(name))
	if err := os.WriteFile(unit, []byte("[Service]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(unit) })
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := verifyInstanceRemoved(ctx, name); err == nil || !strings.Contains(err.Error(), ServiceName(name)) {
		t.Fatalf("remaining service file was not reported: %v", err)
	}
	if err := os.Remove(unit); err != nil {
		t.Fatal(err)
	}
	if err := verifyInstanceRemoved(ctx, name); err != nil {
		t.Fatal(err)
	}
}
