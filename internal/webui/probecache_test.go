package webui

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestLatencyProbesRenewWithoutBlockingOrServingStaleAnswers(t *testing.T) {
	key := t.Name()
	var runs atomic.Int32
	call := func() int { runs.Add(1); return 42 }
	if n, ready := asyncTunnelProbe(key, call); ready || n != -1 {
		t.Fatalf("first poll made up a reading: %d", n)
	}
	rows := []TunnelInfo{{State: "online", Ping: -1, latencyKey: key}}
	waitForLatency(rows)
	if rows[0].Ping != 42 {
		t.Fatal("one-shot command missed the result")
	}
	probeMu.Lock()
	probes[key].at = time.Now().Add(-time.Minute)
	probeMu.Unlock()
	unblock := make(chan struct{})
	defer close(unblock)
	slow := func() int { runs.Add(1); <-unblock; return 9 }
	for range 2 {
		if n, ready := asyncTunnelProbe(key, slow); ready || n != -1 {
			t.Fatalf("expired latency reused: %d", n)
		}
	}
	probeMu.Lock()
	busy := probes[key].busy
	probeMu.Unlock()
	if !busy || runs.Load() > 2 {
		t.Fatal("expected one renewal")
	}
}
