package webui

import "testing"

func TestBackPackUpdatePreservesRunningProgress(t *testing.T) {
	var record updateRecord
	if !record.tryStart() {
		t.Fatal("did not start the first update")
	}
	record.log("Checking signature")
	if record.tryStart() {
		t.Fatal("started a second update")
	}
	running, restarting, lines, _ := record.snapshot()
	if !running || restarting || len(lines) != 1 || lines[0] != "Checking signature" {
		t.Fatalf("running progress was replaced: %v, %v", running, lines)
	}
	record.finish(nil, true)
	if running, restarting, _, _ := record.snapshot(); running || !restarting {
		t.Fatal("the completed update did not report its pending panel restart")
	}
	if !record.tryStart() {
		t.Fatal("could not start after the first update finished")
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
