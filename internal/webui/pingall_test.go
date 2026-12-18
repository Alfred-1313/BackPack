package webui

import (
	"testing"
	"time"
)

func TestPanelPingAllUsesOnlyTunnelReadings(t *testing.T) {
	var p pingAllRunner
	done := make(chan struct{})
	defer close(done)
	if !p.start(func() []TunnelInfo {
		<-done
		return []TunnelInfo{{Name: "carrier", State: "online", Ping: 23}, {Name: "public", State: "online", Ping: 8, LatencySource: "Peer TCP port"}, {Name: "offline", State: "offline", Ping: 42}}
	}) {
		t.Fatal("start refused")
	}
	if p.start(func() []TunnelInfo { return nil }) {
		t.Fatal("parallel start accepted")
	}
	// Release the callback without deferring a second close.
	done <- struct{}{}
	deadline := time.Now().Add(time.Second)
	for v := p.view(); time.Now().Before(deadline); v = p.view() {
		if v.Done {
			if len(v.Rows) != 3 || v.Rows[0].RTT != 23 || v.Rows[1].RTT != -1 || v.Rows[2].RTT != -1 {
				t.Fatalf("readings: %+v", v.Rows)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no poll result")
}
