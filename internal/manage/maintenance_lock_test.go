package manage

import (
	"path/filepath"
	"testing"
)

func TestUpdateAndTunnelChangesCannotOverlap(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".update.lock")
	edit, err := lockMaintenanceFile(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer edit.Close()
	other, err := lockMaintenanceFile(path, false)
	if err != nil {
		t.Fatal("unrelated tunnel edit should remain possible", err)
	}
	defer other.Close()
	if update, err := lockMaintenanceFile(path, true); err == nil {
		update.Close()
		t.Fatal("update entered during tunnel change")
	}
	edit.Close()
	if update, err := lockMaintenanceFile(path, true); err == nil {
		update.Close()
		t.Fatal("update ignored second edit")
	}
	other.Close()
	update, err := lockMaintenanceFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer update.Close()
	if edit, err := lockMaintenanceFile(path, false); err == nil {
		edit.Close()
		t.Fatal("edit entered during update")
	}
	update.Close()
	edit, err = lockMaintenanceFile(path, false)
	if err != nil {
		t.Fatal(err)
	}
	edit.Close()
}
