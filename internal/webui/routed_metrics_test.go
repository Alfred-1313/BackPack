package webui

import (
	"github.com/backpack/backpack/internal/tunhist"
	"testing"
	"time"
)

func TestRoutedCountersKeepTotalsAndRatesAcrossInterfaceRestart(t *testing.T) {
	var s routedCounters
	start := time.Unix(1800000000, 0)
	s.sample("boot/10", 1000, 2000, start)
	s.sample("boot/10", 1100, 2400, start.Add(10*time.Second))
	if s.In != 1100 || s.Out != 2400 || len(s.Rates) != 1 || s.Rates[0].In != 10 || s.Rates[0].Out != 40 {
		t.Fatalf("incorrect real counter deltas: %+v", s)
	}
	s.sample("boot/11", 30, 20, start.Add(20*time.Second))
	if s.In != 1130 || s.Out != 2420 || s.Rates[1].In != 3 || s.Rates[1].Out != 2 {
		t.Fatalf("interface recreation reset lifetime traffic: %+v", s)
	}
	dir := t.TempDir()
	if err := saveRoutedCounters(dir, s); err != nil {
		t.Fatal(err)
	}
	restored, err := loadRoutedCounters(dir)
	if err != nil {
		t.Fatal(err)
	}
	restored.sample("boot/11", 50, 50, start.Add(30*time.Second))
	if restored.In != 1150 || restored.Out != 2450 || len(restored.Rates) != 3 {
		t.Fatalf("panel restart lost data: %+v", restored)
	}
	if len(restored.History.Recent) != 1 {
		t.Fatal("long-term history must be bounded to five-minute samples")
	}
	restored.sample("new-boot/11", 10, 10, start.Add(tunhist.SampleEvery))
	if restored.In != 1160 || restored.Out != 2460 || len(restored.History.Recent) != 2 {
		t.Fatal("reboot accounting failed")
	}
}

func TestTunnelListKeepsEveryCardWhileHealthChecksAreBlocked(t *testing.T) {
	var list tunnelList
	rows := []TunnelInfo{{Name: "native", Transport: "tcp"}, {Name: "native", Transport: "omni-gre", RoutedID: "routed:backpack-omni-native"},
		{Name: "gost", Transport: "gost-direct-v2", RoutedID: "routed:bp-gost-direct-gost"}}
	gate := make(chan struct{})
	done := make(chan struct{})
	start := time.Now()
	got := list.poll(rows, func() []TunnelInfo { <-gate; close(done); return rows })
	if len(got) != len(rows) || time.Since(start) > time.Second {
		t.Fatal("health checks hid or blocked configured cards")
	}
	got = list.poll(rows[:1], func() []TunnelInfo { t.Error("overlapping health checks"); return nil })
	if len(got) != 1 {
		t.Fatal("deleted cards must not wait for health checks")
	}
	close(gate)
	<-done
}

func TestTunnelListShowsEditedPortsWithoutWaitingForTelemetry(t *testing.T) {
	row := TunnelInfo{Name: "gre", RoutedID: "routed:backpack-omni-gre", Transport: "omni-gre", Role: "iran", Ports: "8080", Ping: 37}
	list := &tunnelList{rows: map[string]TunnelInfo{row.RoutedID: row}, at: time.Now()}
	row.Ports = "2083"
	got := list.poll([]TunnelInfo{row}, func() []TunnelInfo { return nil })[0]
	if got.Ports != "2083" || got.Ping != 37 {
		t.Fatalf("saved configuration did not show beside the retained metrics: %+v", got)
	}
}
