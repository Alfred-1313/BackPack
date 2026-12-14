package webui

import (
	"testing"
	"time"

	"github.com/backpack/backpack/internal/enginectl"
)

func TestTerminalGOSTObservationUsesMatchingGenerationAndFreshness(t *testing.T) {
	dir := enginectl.Dir
	enginectl.Dir = t.TempDir()
	t.Cleanup(func() { enginectl.Dir = dir })
	now := time.Now()

	saveGostPeer("edge", "one", gostPeerObservation{lastSuccess: now, ping: 8, attempted: true})
	for _, tc := range []struct {
		generation string
		at         time.Time
		state      string
	}{
		{"one", now, "online"},
		{"one", now.Add(time.Minute), "offline"},
		{"two", now, "listening"},
	} {
		row := TunnelInfo{State: "running", Ping: -1}
		applyGostPeerState(&row, "kharej", loadGostPeer("edge", tc.generation), tc.at)
		if row.State != tc.state || (tc.state == "online" && row.Ping != 8) {
			t.Errorf("%s at %s: got state %s, latency %d", tc.generation, tc.at, row.State, row.Ping)
		}
	}
}
