package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOnlyStatusReadsTimeOut(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "systemctl"), []byte("#!/bin/sh\nexec /bin/sleep 3\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d)
	start := time.Now()
	if _, err := Systemctl("show", "test.service"); err == nil || time.Since(start) > 2800*time.Millisecond {
		t.Fatal("blocked on systemctl show")
	}
	if _, err := Systemctl("restart", "test.service"); err != nil {
		t.Fatal("interrupted service change", err)
	}
}
