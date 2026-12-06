package webui

import (
	"github.com/backpack/backpack/internal/gostdirect"
	"strings"
	"testing"
	"time"
)

func TestGostCountersOnlyMatchTheirOwnRelay(t *testing.T) {
	c := gostdirect.StatusConfig{Role: "iran", Endpoint: "192.0.2.3:4096", Generation: "abc"}
	rules := strings.Join(gostCounterRules("test", c), "")
	for _, want := range []string{"ip saddr 192.0.2.3 tcp sport 4096", "ip daddr 192.0.2.3 tcp dport 4096", "rx_test_abc", "tx_test_abc"} {
		if !strings.Contains(rules, want) {
			t.Fatalf("missing %s in %s", want, rules)
		}
	}
	if strings.Contains(rules, " drop") || strings.Contains(rules, " accept") {
		t.Fatal("accounting must not change filtering")
	}
	c.Role = "kharej"
	c.ListenerPort = "5000"
	rules = strings.Join(gostCounterRules("test", c), "")
	if !strings.Contains(rules, "tcp dport 5000") || !strings.Contains(rules, "tcp sport 5000") {
		t.Fatal(rules)
	}
}

func TestGostPeerStatusHoldsThroughMissedChecksThenExpires(t *testing.T) {
	now := time.Unix(1800000000, 0)
	for _, mode := range []string{gostdirect.ModeV2, gostdirect.ModeV3} {
		for _, role := range []string{"iran", "kharej"} {
			for _, tc := range []struct {
				label, want string
				reading     gostPeerObservation
			}{
				{"fresh", "online", gostPeerObservation{lastSuccess: now.Add(-time.Second), ping: 38}},
				{"missed checks", "online", gostPeerObservation{lastSuccess: now.Add(-25 * time.Second), ping: 38, attempted: true}},
				{"expired", "offline", gostPeerObservation{lastSuccess: now.Add(-36 * time.Second), ping: 38, attempted: true}},
			} {
				info := TunnelInfo{State: "running", Transport: mode, Role: role}
				applyGostPeerState(&info, role, tc.reading, now)
				wantPing := -1
				if tc.want == "online" {
					wantPing = 38
				}
				if info.State != tc.want || info.Ping != wantPing {
					t.Fatalf("%s %s %s: got %s, %d ms", mode, role, tc.label, info.State, info.Ping)
				}
			}
		}
	}
}

func TestGostActiveListenerWithoutProofStaysNeutral(t *testing.T) {
	info := TunnelInfo{State: "running", Role: "kharej", Ping: 3}
	fillGostPeerState(&info, gostdirect.StatusConfig{Role: "kharej", Endpoint: "127.0.0.1:443"})
	if info.State != "listening" || info.Ping != -1 {
		t.Fatalf("local readiness claimed an attached peer: %+v", info)
	}
	info.State = "stopped"
	applyGostPeerState(&info, "kharej", gostPeerObservation{lastSuccess: time.Now(), ping: 40}, time.Now())
	if info.State != "stopped" {
		t.Fatal("a recent heartbeat resurrected a stopped service")
	}
}
