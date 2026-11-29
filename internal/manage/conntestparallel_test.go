package manage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/backpack/backpack/internal/tunnel/l3"
)

func TestConnectionTestStartsDirectAndSpoofWhileReverseIsConnecting(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "engine")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexec sleep 60\n"), 0700); err != nil {
		t.Fatal(err)
	}
	previousBinary := connTestBinary
	connTestBinary = func() (string, error) { return binary, nil }
	defer func() { connTestBinary = previousBinary }()

	coord := &ctCoordinator{spoofReady: make(chan struct{})}
	s := &ConnTestIran{dir: t.TempDir(), coord: coord}
	defer s.closeTestEngines()
	s.cases = []*connTestCase{
		{kind: "reverse", tr: "tcp", entry: ctPickPort(map[int]bool{}, false)},
		{kind: "direct", tr: "gre", name: "test-direct", l3: l3Spec{Carrier: l3.CarrierGRE}},
		{kind: "spoof", tr: ctSpoofToIran},
	}
	rows := make([]ConnTestResult, len(s.cases))
	for i, c := range s.cases {
		rows[i] = ConnTestResult{Kind: c.kind, Transport: c.tr, Status: ctTesting}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	direct := make(chan struct{}, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		s.runStability(ctx, "127.0.0.1", 1, true, rows, func(i int, r ConnTestResult) {
			if i == 1 && r.Phase == ctPhaseTransportConnect {
				direct <- struct{}{}
			}
		})
	}()
	defer func() { cancel(); <-finished }()
	select {
	case <-direct:
	case <-ctx.Done():
		t.Fatal("Direct waited for Reverse to finish")
	}
	for ctx.Err() == nil {
		coord.mu.Lock()
		open := coord.spoofOpen
		coord.mu.Unlock()
		if open {
			return
		}
		ctSleep(ctx, 10*time.Millisecond)
	}
	t.Fatal("Spoof waited for Reverse to finish")
}

func TestConnectionTestWaitsForEverySetupBeforeProbing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	s := &ConnTestIran{coord: &ctCoordinator{extra: &ctExtraControl{}}}
	s.cases = []*connTestCase{
		{kind: "reverse", tr: "tcp", entry: ctPickPort(map[int]bool{}, false)},
		{kind: "direct", tr: ctGostDirect, extra: true},
	}
	rows := []ConnTestResult{
		{Kind: "reverse", Transport: "tcp", Status: ctTesting},
		{Kind: "direct", Transport: ctGostDirect, Status: ctTesting},
	}
	release, setupStarted, ready := make(chan struct{}), make(chan struct{}), make(chan struct{})
	failure := make(chan struct{})
	firstProbe := make(chan bool, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.runStability(ctx, "192.0.2.1", 1, true, rows, func(i int, r ConnTestResult) {
			if i == 0 && r.Phase == ctPhaseStabilityReady {
				close(ready)
			}
			if i == 1 && r.Phase == ctPhaseTransportSetup {
				close(setupStarted)
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
			if i == 1 && r.Failure == ctFailureSetup {
				close(failure)
			}
			if i == 0 && r.Phase == ctPhaseTransportConnect {
				select {
				case <-failure:
					firstProbe <- true
				default:
					firstProbe <- false
				}
			}
		})
	}()
	defer func() { cancel(); <-done }()
	for _, event := range []<-chan struct{}{setupStarted, ready} {
		select {
		case <-event:
		case <-ctx.Done():
			t.Fatal("setup started without a separate ready phase")
		}
	}
	select {
	case <-firstProbe:
		t.Fatal("a probe started while another setup was pending")
	default:
	}
	close(release)
	select {
	case afterSetup := <-firstProbe:
		if !afterSetup {
			t.Fatal("probe started before the setup error was reported")
		}
	case <-ctx.Done():
		t.Fatal("failed setup blocked the ready transport")
	}
}
