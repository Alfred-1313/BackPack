package webui

import (
	"testing"
	"time"

	psnet "github.com/shirou/gopsutil/v4/net"
)

func TestSelectHostNetCountersExcludesLoopbackAndVirtual(t *testing.T) {
	counters := []psnet.IOCountersStat{
		{Name: "lo", BytesSent: 314595153017, BytesRecv: 314595153017},
		{Name: "eth0", BytesSent: 416745720594, BytesRecv: 423783895174},
		{Name: "docker0", BytesSent: 1000, BytesRecv: 2000},
		{Name: "br-6f8009087f9f", BytesSent: 74484084, BytesRecv: 11949752},
		{Name: "veth63da567", BytesSent: 67891308, BytesRecv: 5440896},
		{Name: "bpo40716842", BytesSent: 3528, BytesRecv: 0},
		{Name: "ts-bench-mux", BytesSent: 3024, BytesRecv: 0},
		{Name: "tailscale0", BytesSent: 3024, BytesRecv: 86},
		{Name: "gre0", BytesSent: 0, BytesRecv: 0},
		{Name: "gretap0", BytesSent: 0, BytesRecv: 0},
		{Name: "erspan0", BytesSent: 0, BytesRecv: 0},
	}
	isVirtual := func(name string) bool { return name != "eth0" }
	got := selectHostNetCounters(counters, isVirtual)
	if len(got) != 1 {
		t.Fatalf("expected only eth0, got %v", got)
	}
	eth0, ok := got["eth0"]
	if !ok || eth0.sent != 416745720594 || eth0.recv != 423783895174 {
		t.Fatalf("unexpected eth0 counters: %v", got)
	}
}

func TestSelectHostNetCountersFallsBackInContainers(t *testing.T) {
	counters := []psnet.IOCountersStat{
		{Name: "lo", BytesSent: 99999, BytesRecv: 99999},
		{Name: "venet0", BytesSent: 10000, BytesRecv: 20000},
		{Name: "docker0", BytesSent: 5000, BytesRecv: 5000},
		{Name: "veth1234", BytesSent: 4000, BytesRecv: 4000},
		{Name: "tun0", BytesSent: 3000, BytesRecv: 3000},
		{Name: "bp0", BytesSent: 2000, BytesRecv: 2000},
	}
	allVirtual := func(string) bool { return true }
	got := selectHostNetCounters(counters, allVirtual)
	if len(got) != 1 {
		t.Fatalf("expected fallback to select only venet0, got %v", got)
	}
	if _, ok := got["venet0"]; !ok {
		t.Fatalf("expected venet0 in fallback selection, got %v", got)
	}
}

func TestHostNetSamplerHandlesUnderflowAndRapidPolls(t *testing.T) {
	var cur []psnet.IOCountersStat
	h := &hostNetSampler{
		read:      func() ([]psnet.IOCountersStat, error) { return cur, nil },
		isVirtual: func(name string) bool { return name != "eth0" },
	}
	t0 := time.Unix(1790000000, 0)

	cur = []psnet.IOCountersStat{
		{Name: "lo", BytesSent: 1000, BytesRecv: 1000},
		{Name: "eth0", BytesSent: 10000, BytesRecv: 20000},
	}
	if up, down := h.sampleAt(t0); up != 0 || down != 0 {
		t.Fatalf("expected zero baseline rate, got up=%v down=%v", up, down)
	}

	// Normal 4s interval: lo delta must be ignored.
	cur = []psnet.IOCountersStat{
		{Name: "lo", BytesSent: 501000, BytesRecv: 501000},
		{Name: "eth0", BytesSent: 50000, BytesRecv: 100000},
	}
	up, down := h.sampleAt(t0.Add(4 * time.Second))
	if up != 10000 || down != 20000 {
		t.Fatalf("expected (10000, 20000), got (%v, %v)", up, down)
	}

	// Rapid second tab poll (100ms later) must return cached rate without resetting baseline.
	cur = []psnet.IOCountersStat{
		{Name: "lo", BytesSent: 901000, BytesRecv: 901000},
		{Name: "eth0", BytesSent: 51000, BytesRecv: 102000},
	}
	up, down = h.sampleAt(t0.Add(4100 * time.Millisecond))
	if up != 10000 || down != 20000 {
		t.Fatalf("expected cached (10000, 20000) on rapid poll, got (%v, %v)", up, down)
	}

	// Counter reset / drop must clamp to 0 instead of uint64 underflow.
	cur = []psnet.IOCountersStat{
		{Name: "eth0", BytesSent: 100, BytesRecv: 200},
	}
	up, down = h.sampleAt(t0.Add(8 * time.Second))
	if up != 0 || down != 0 {
		t.Fatalf("expected (0, 0) on counter reset, got (%v, %v)", up, down)
	}
}
