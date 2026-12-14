package menu

import (
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/webui"
)

func TestTerminalTunnelDistinguishesMissingTelemetryFromZero(t *testing.T) {
	row := webui.TunnelInfo{Name: "edge", Carrier: "GOST", Role: "iran", State: "online", Ping: -1}
	if got := terminalTunnel(row, true, 12); !strings.Contains(got, "No counters available") ||
		!strings.Contains(got, "12 ms (ICMP)") || strings.Contains(got, "Receive") {
		t.Fatalf("missing telemetry displayed incorrectly: %s", got)
	}
	row.Ping, row.HasInterfaceTraffic = 0, true
	row.Rates = []webui.RatePoint{{In: 0, Out: 2048}, {In: 1024, Out: 0}}
	got := terminalTunnel(row, true, 12)
	for _, want := range []string{"0 ms", "\u2193 0 B", "\u2581\u2588", "\u2588\u2581"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "ICMP") {
		t.Errorf("secondary ping displaced a measured tunnel RTT: %s", got)
	}
}
