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
