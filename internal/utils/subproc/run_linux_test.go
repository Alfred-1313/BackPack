//go:build linux

package subproc

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func waitPIDDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("process %d is still alive", pid)
}

func TestRunKillsStubbornChildAndGrandchildOnCancel(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	script := `trap '' TERM
sleep 60 &
echo $! > "$1"
while :; do sleep 1; done`
	cmd := exec.Command("/bin/sh", "-c", script, "sh", pidFile)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, cmd, 150*time.Millisecond)
	}()

	var grandchildPID int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(pidFile)
		if err == nil {
			n, convErr := strconv.Atoi(strings.TrimSpace(string(raw)))
			if convErr == nil && n > 0 {
				grandchildPID = n
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if grandchildPID == 0 {
		cancel()
		t.Fatal("grandchild PID was not recorded")
	}

	cancelAt := time.Now()
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after canceling context")
	}
	if elapsed := time.Since(cancelAt); elapsed > 2*time.Second {
		t.Fatalf("Run took too long to stop stubborn child: %s", elapsed)
	}
	waitPIDDead(t, grandchildPID)
}

func TestStartSetsProcessGroupAndStopsCleanly(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "sleep 30")
	p, err := Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	pid := p.PID()
	if pid <= 0 {
		t.Fatalf("expected positive PID, got %d", pid)
	}
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		t.Fatal(err)
	}
	if pgid != pid {
		t.Fatalf("expected pgid %d to equal pid %d", pgid, pid)
	}
	_ = p.Stop(time.Second)
	select {
	case <-p.Done():
	default:
		t.Fatal("Done channel not closed after Stop")
	}
	waitPIDDead(t, pid)
}

func TestRunAlreadyCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	marker := filepath.Join(t.TempDir(), "should-not-exist")
	cmd := exec.Command("/bin/sh", "-c", "touch "+marker)
	if err := Run(ctx, cmd, 100*time.Millisecond); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("command ran despite canceled context")
	}
}
