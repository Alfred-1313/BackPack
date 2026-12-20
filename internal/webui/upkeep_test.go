package webui

import (
	"errors"
	"testing"
)

func TestBackPackUpdatePreservesRunningProgress(t *testing.T) {
	var record updateRecord
	if !record.tryStart() {
		t.Fatal("did not start the first update")
	}
	record.log("Checking signature")
	if record.tryStart() {
		t.Fatal("started a second update")
	}
	running, restarting, lines, _, _, _ := record.snapshot()
	if !running || restarting || len(lines) != 1 || lines[0] != "Checking signature" {
		t.Fatalf("running progress was replaced: %v, %v", running, lines)
	}
	record.finishRelease(nil, true, "")
	if running, restarting, _, _, _, _ := record.snapshot(); running || !restarting {
		t.Fatal("the completed update did not report its pending panel restart")
	}
	if !record.tryStart() {
		t.Fatal("could not start after the first update finished")
	}
}

func TestReleaseTokenHandoffBeforeRestart(t *testing.T) {
	var record updateRecord
	record.tryStart()
	if record.finishRelease(errors.New("restored previous version"), true, "stale") != nil {
		t.Fatal("a failed release armed the handoff")
	}
	if _, _, _, _, token, _ := record.snapshot(); token != "" {
		t.Fatal("a failed release returned a token")
	}
	record.tryStart()
	if record.finishRelease(nil, true, "release token") == nil || record.tryStart() {
		t.Fatal("did not reserve the update until the token is delivered")
	}
	running, restarting, _, err, token, handoff := record.snapshot()
	if running || !restarting || err != "" || token != "release token" || handoff == nil {
		t.Fatalf("unexpected status: running=%v restarting=%v error=%q token=%q", running, restarting, err, token)
	}
}

// A backup is named from the list, never by path: the handlers that restore,
// test, delete and serve one must not be steerable at another file.
func TestBackupNamesCannotLeaveTheFolder(t *testing.T) {
	for _, name := range []string{"", "../webui.json", "/etc/passwd", "a/b.tar.gz", "x.json", "..", "backups/x.tar.gz"} {
		if _, ok := backupPath(name); ok {
			t.Errorf("backupPath(%q) was accepted", name)
		}
	}
}
