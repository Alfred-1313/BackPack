package manage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestConnTestCorePreparationSharedAcrossCarriers(t *testing.T) {
	for _, fails := range []bool{false, true} {
		t.Run(map[bool]string{false: "installed", true: "unavailable"}[fails], func(t *testing.T) {
			var calls atomic.Int32
			var p ctCorePreparation
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			failure := errors.New("release unavailable")
			var workers sync.WaitGroup
			for range 8 {
				workers.Go(func() {
					err := p.once(ctx, "easy-mesh", func() error {
						calls.Add(1)
						time.Sleep(10 * time.Millisecond)
						if fails {
							return failure
						}
						return nil
					})
					if (fails && !errors.Is(err, failure)) || (!fails && err != nil) {
						t.Errorf("prepare: %v", err)
					}
				})
			}
			workers.Wait()
			if calls.Load() != 1 {
				t.Fatalf("installed %d times", calls.Load())
			}
		})
	}
}

func TestConnTestCorePreparationWaitCanBeStopped(t *testing.T) {
	var p ctCorePreparation
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		_ = p.once(context.Background(), "matrix", func() error { close(started); <-release; return nil })
	}()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := p.once(ctx, "matrix", func() error { t.Error("started a second install"); return nil })
	close(release)
	<-done
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestConnTestCoreFamiliesAreIndependent(t *testing.T) {
	for _, tc := range []struct{ tr, id string }{
		{"easytier", "easy-mesh"}, {"easytier-direct-wss", "easy-mesh"},
		{"matrix-direct", "matrix"}, {"gost-direct", "gost-3"}, {"gost-direct-v2", "gost-2"},
		{"dagger-tun-ipip", "dagger-free"}, {"pengu-direct-icmp", "pengutunnel"},
		{"backhaul-tun-ipx", "backhaul"}, {"gre", ""},
		{"naive", "sing-box"}, {"anytls", "sing-box"}, {"xhttp", "xray"},
		{"reality", "xray"}, {"udp-padder", "udp-padder"},
	} {
		if got := ctCoreID(tc.tr); got != tc.id {
			t.Errorf("%s core=%q want %q", tc.tr, got, tc.id)
		}
	}
}

func TestConnTestCoreExitKeepsTheUsefulError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "core.log")
	log := "INFO interface ready\nWARN carrier send failed (operation not permitted)\nERROR PenguTunnel stopped: exit status 1\n"
	if err := os.WriteFile(p, []byte(log), 0600); err != nil {
		t.Fatal(err)
	}
	if got := ctLastLine(p); !strings.Contains(got, "operation not permitted") {
		t.Fatalf("lost core diagnostic: %s", got)
	}
}

func TestConnTestManagedCorePreparedOnceBeforeConfig(t *testing.T) {
	previous, install := connTestHelperBinary, connTestInstallCore
	defer func() { connTestHelperBinary, connTestInstallCore = previous, install }()
	installed, calls := false, 0
	connTestHelperBinary = func(tool string) (string, error) {
		if tool != "sing-box" {
			t.Fatalf("wrong core: %s", tool)
		}
		if !installed {
			return "", errors.New("missing sing-box")
		}
		return "/test/sing-box", nil
	}
	connTestInstallCore = func(ctx context.Context, id, version string) error {
		calls++
		if id != "sing-box" || version != "" {
			t.Fatalf("wrong request: %s %s", id, version)
		}
		installed = true
		return nil
	}
	var cores ctCorePreparation
	for range 2 {
		binary, err := ctPreparedHelper(context.Background(), &cores, "sing-box", nil)
		if err != nil || binary != "/test/sing-box" {
			t.Fatalf("helper after install: %s %v", binary, err)
		}
	}
	if calls != 1 {
		t.Fatalf("installed %d times", calls)
	}
}

func TestConnTestCoreFailureDoesNotRetryForEachReverse(t *testing.T) {
	previous := connTestInstallCore
	defer func() { connTestInstallCore = previous }()
	calls := 0
	connTestInstallCore = func(context.Context, string, string) error {
		calls++
		return errors.New("GitHub unavailable")
	}
	var cores ctCorePreparation
	for _, tr := range []string{"xhttp", "reality"} {
		if err := cores.prepare(context.Background(), tr, nil); err == nil || !strings.Contains(err.Error(), "GitHub unavailable") {
			t.Fatalf("lost install failure: %v", err)
		}
	}
	if calls != 1 {
		t.Fatalf("retried failed core %d times", calls)
	}
}

func TestConnTestPreparesTheNaiveClientBeforePeerSetup(t *testing.T) {
	previous, install := connTestHelperBinary, connTestInstallCore
	defer func() { connTestHelperBinary, connTestInstallCore = previous, install }()
	installed := false
	connTestHelperBinary = func(tool string) (string, error) {
		if tool != "naive" {
			t.Fatalf("wrong client tool: %s", tool)
		}
		if !installed {
			return "", errors.New("missing naive client")
		}
		return "/test/naive", nil
	}
	connTestInstallCore = func(ctx context.Context, id, version string) error {
		if id != "naive" || version != "" {
			t.Fatalf("wrong client core: %s %s", id, version)
		}
		installed = true
		return nil
	}
	var p ctCorePreparation
	binary, err := ctPreparedHelper(context.Background(), &p, "naive", map[string]string{"sing-box": "v1.14.2"})
	if err != nil || binary != "/test/naive" {
		t.Fatalf("client preparation: %s %v", binary, err)
	}
}

func TestConnTestMissingCoreReportsDistinctFailureAndClearLog(t *testing.T) {
	err := &ctMissingCoreError{Core: ctCoreLabel("gretap"), Reason: errors.New("network unreachable")}
	c := &connTestCase{kind: "direct", tr: "gretap"}
	c.failSetup(err)
	if c.failure != ctFailureCore {
		t.Fatalf("expected failure=%q, got %q", ctFailureCore, c.failure)
	}
	if !strings.HasPrefix(c.skip, "Iran: Gretap core is not installed") {
		t.Fatalf("unexpected Iran missing-core log detail: %q", c.skip)
	}
	row := c.skippedResult(ConnTestResult{Kind: "direct", Transport: "gretap", Total: 60})
	if row.Failure != ctFailureCore || ctStatusLabel(row) != "Missing core" {
		t.Fatalf("unexpected row status: failure=%q label=%q", row.Failure, ctStatusLabel(row))
	}
	if line := ctTerminalColumns(&row, 120); strings.Contains(line, "0/60") || !strings.Contains(line, "Missing core") {
		t.Fatalf("unexpected terminal line: %q", line)
	}

	kharejDetail := "Kharej: VortexL2 core is not installed (auto-download failed: timeout)"
	if got := ctCoreFailureDetail("Iran", kharejDetail); got != kharejDetail {
		t.Fatalf("should preserve Kharej prefix, got %q", got)
	}
	if got := ctSetupFailureCode(kharejDetail); got != ctFailureCore {
		t.Fatalf("expected %q for Kharej missing core, got %q", ctFailureCore, got)
	}
	if got := ctSetupFailureCode("Iran: missing l2tp_netlink kernel module"); got != ctFailureSetup {
		t.Fatalf("kernel module error should stay %q, got %q", ctFailureSetup, got)
	}
}
