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

func TestGostListenerCannotReuseSuccessfulLocalOrOldPeerLatency(t *testing.T) {
	for _, mode := range []string{gostdirect.ModeV2, gostdirect.ModeV3} {
		c := gostdirect.StatusConfig{Role: "kharej", Endpoint: "127.0.0.1:443", Generation: "listener"}
		name := "listener-" + mode
		key := "gost-relay/" + name + "/" + c.Generation
		probeMu.Lock()
		probes[key] = &probeEntry{val: 3, at: time.Now()}
		probeMu.Unlock()
		info := TunnelInfo{Name: name, State: "running", Ping: 3, Transport: mode, Role: "kharej"}
		fillGostPeerState(&info, c)
		if info.State != "running" || info.Ping != -1 || !strings.Contains(info.StateDetail, "listening") {
			t.Fatalf("local readiness claimed remote connectivity: %+v", info)
		}
		if ms, ready := tunnelPingCachedGost(name, c); ms != -1 || ready {
			t.Fatal("listener reused a cached successful loopback probe")
		}
		probeMu.Lock()
		delete(probes, key)
		probeMu.Unlock()
	}
}

func TestGostRemoteStatusExpiresAndReflectsPeerRemoval(t *testing.T) {
	for _, tc := range []struct {
		label, state string
		value        int
		age          time.Duration
	}{
		{"reachable", "online", 25, time.Second},
		{"removed", "offline", -1, time.Second},
		{"expired-success", "checking-peer", 25, probeFresh + time.Second},
		{"expired-failure", "checking-peer", -1, probeFresh + time.Second},
	} {
		for _, mode := range []string{gostdirect.ModeV2, gostdirect.ModeV3} {
			name := tc.label + mode
			c := gostdirect.StatusConfig{Role: "iran", Endpoint: "192.0.2.1:443", Generation: "remote"}
			key := "gost-relay/" + name + "/" + c.Generation
			probeMu.Lock()
			probes[key] = &probeEntry{val: tc.value, at: time.Now().Add(-tc.age), busy: true}
			probeMu.Unlock()
			info := TunnelInfo{Name: name, State: "running", Ping: 3, Transport: mode, Role: "iran"}
			fillGostPeerState(&info, c)
			if info.State != tc.state || (tc.state != "online" && info.Ping != -1) {
				t.Fatalf("%s %s: stale or wrong peer status: %+v", mode, tc.label, info)
			}
			probeMu.Lock()
			delete(probes, key)
			probeMu.Unlock()
		}
	}
	for _, state := range []string{"stopped", "starting", "offline"} {
		info := TunnelInfo{Name: "stopped", State: state, Ping: -1}
		fillGostPeerState(&info, gostdirect.StatusConfig{Role: "kharej"})
		if info.State != state {
			t.Fatalf("overrode service state %s", state)
		}
	}
}
