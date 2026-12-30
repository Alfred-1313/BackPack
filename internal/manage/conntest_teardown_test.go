//go:build linux

package manage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestCTStopAllReapsGrandchildInProcessGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	scriptPath := filepath.Join(dir, "fake-engine.sh")
	script := "#!/bin/sh\nsleep 60 &\necho $! > \"" + pidFile + "\"\nwhile :; do sleep 1; done\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	previousBinary := connTestBinary
	connTestBinary = func() (string, error) { return scriptPath, nil }
	defer func() { connTestBinary = previousBinary }()

	engine, err := startCTEngine(dir, "reap-test", "")
	if err != nil {
		t.Fatal(err)
	}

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
		ctStopAll([]*ctEngine{engine})
		t.Fatal("grandchild PID was not recorded")
	}

	ctStopAll([]*ctEngine{engine})

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(grandchildPID, 0), syscall.ESRCH) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("grandchild process %d survived ctStopAll", grandchildPID)
}

func TestConnTestIranCloseClosesHelpersAndRunsCleanupOnce(t *testing.T) {
	dir := t.TempDir()
	var calls atomic.Int32
	helper := &ctHelperProcess{
		dir: dir,
		cleanup: func() {
			calls.Add(1)
		},
	}
	s := &ConnTestIran{
		cases: []*connTestCase{
			{helper: helper},
		},
	}
	s.Close()
	s.Close()
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected cleanup to run once, got %d", got)
	}
}

func TestCTReapWorkspacesSweepsUDP2RawOnlyWhenIdle(t *testing.T) {
	prev := ctReapUDP2RawFirewalls
	defer func() { ctReapUDP2RawFirewalls = prev }()

	var sweeps atomic.Int32
	ctReapUDP2RawFirewalls = func(context.Context) error {
		sweeps.Add(1)
		return nil
	}

	base := t.TempDir()
	staleDir := filepath.Join(base, "run-12345")
	activeDir := filepath.Join(base, "run-67890")
	if err := os.Mkdir(staleDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(activeDir, 0700); err != nil {
		t.Fatal(err)
	}
	lock, err := os.Open(activeDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		t.Fatal(err)
	}

	// With an active workspace, stale dir is reaped but firewall rules stay intact.
	ctReapWorkspaces(base)
	if _, err := os.Stat(staleDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale workspace was not removed")
	}
	if got := sweeps.Load(); got != 0 {
		t.Fatalf("expected no firewall sweep while active run exists, got %d", got)
	}

	// Release active lock and recreate a stale workspace: now sweep runs once.
	lock.Close()
	ctReapWorkspaces(base)
	if got := sweeps.Load(); got != 1 {
		t.Fatalf("expected 1 firewall sweep when idle, got %d", got)
	}
}

func TestCTExtraWorkerClosesFailedJoinImmediately(t *testing.T) {
	dir := t.TempDir()
	w := &ctExtraWorker{
		dir:       dir,
		ports:     &ctExtraPorts{},
		instances: make(map[string]*ctExtraInstance),
	}
	// Passing an invalid udp2raw payload fails join without lingering in w.instances.
	_, err := w.perform(context.Background(), ConnTestLink{Host: "127.0.0.1"}, ctExtraJob{
		Action: "join",
		Name:   "bpct0123456789ab",
		Mode:   "udp2raw-faketcp",
		Token:  "not-json",
	})
	if err == nil {
		t.Fatal("expected join error for invalid payload")
	}
	if len(w.instances) != 0 {
		t.Fatalf("expected failed join not to remain in worker instances, got %d", len(w.instances))
	}
}
