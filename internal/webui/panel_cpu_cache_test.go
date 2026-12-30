package webui

import (
	"bytes"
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

	"github.com/backpack/backpack/internal/unitmetrics"
)

func TestReadUnitMetricsCachedCoalescesWithinTTL(t *testing.T) {
	prev := readUnitMetrics
	defer func() {
		readUnitMetrics = prev
		unitMetricsCache.Forget()
	}()
	unitMetricsCache.Forget()

	var calls atomic.Int32
	readUnitMetrics = func(targets []unitmetrics.Target) map[string]unitmetrics.Sample {
		calls.Add(1)
		return map[string]unitmetrics.Sample{
			targets[0].Unit: {Source: "Service IP", In: 100, Out: 200},
		}
	}

	targets := []unitmetrics.Target{{Unit: "bp-test-unit.service", Port: "443", Peer: "198.51.100.1", Dial: true}}
	for range 5 {
		got := readUnitMetricsCached(targets)
		if got[targets[0].Unit].In != 100 {
			t.Fatalf("unexpected sample: %v", got)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 read within TTL, got %d", got)
	}

	unitMetricsCache.Forget()
	_ = readUnitMetricsCached(targets)
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected refresh after Forget(), got %d calls", got)
	}
}

func TestMTProxyFillCachesNFTReadsWithinTTL(t *testing.T) {
	prev := readMTProxyLiveNFT
	defer func() { readMTProxyLiveNFT = prev }()

	var calls atomic.Int32
	readMTProxyLiveNFT = func(context.Context) (mtProxyNFT, error) {
		n := calls.Add(1)
		return mtProxyNFT{
			counters: map[string]mtProxyCounter{"p_abc": {Bytes: uint64(n) * 1000}},
		}, nil
	}

	m := &mtProxyTraffic{
		usage: map[string][]mtProxyUsage{
			"tun1": {{ID: "abc", Mode: "tls", Label: "TLS"}},
		},
	}
	for range 5 {
		rows := []TunnelInfo{{Name: "tun1"}}
		m.fill(rows)
		if rows[0].MTProxyBytes == nil || *rows[0].MTProxyBytes != 1000 {
			t.Fatalf("unexpected MTProxyBytes: %v", rows[0].MTProxyBytes)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 nft read within TTL, got %d", got)
	}

	m.invalidateNFTCache()
	rows := []TunnelInfo{{Name: "tun1"}}
	m.fill(rows)
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected refresh after invalidateNFTCache(), got %d calls", got)
	}
}

func TestDialedCachePrunesStaleEntries(t *testing.T) {
	dialedCache.mu.Lock()
	old := dialedCache.byKey
	dialedCache.byKey = map[string]dialedEntry{
		"dst|stale.invalid:443": {at: time.Now().Add(-dialedCachePrune - time.Minute), rtt: 10},
	}
	dialedCache.mu.Unlock()
	defer func() {
		dialedCache.mu.Lock()
		dialedCache.byKey = old
		dialedCache.mu.Unlock()
	}()

	_ = dialedRTT("127.0.0.1", "1")

	dialedCache.mu.Lock()
	_, exists := dialedCache.byKey["dst|stale.invalid:443"]
	dialedCache.mu.Unlock()
	if exists {
		t.Fatal("stale dialedCache entry was not pruned")
	}
}

func TestHostToolProcessReapsStubbornGrandchild(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	script := `trap '' TERM
sleep 60 &
echo $! > "$1"
while :; do sleep 1; done`

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- hostToolProcess(ctx, dir, &out, "/bin/sh", "-c", script, "sh", pidFile)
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

	cancel()
	select {
	case <-done:
	case <-time.After(7 * time.Second):
		t.Fatal("hostToolProcess did not exit after cancel")
	}

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(grandchildPID, 0), syscall.ESRCH) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("grandchild process %d survived hostToolProcess cancellation", grandchildPID)
}
