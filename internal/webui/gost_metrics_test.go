package webui

import (
	"github.com/backpack/backpack/internal/gostdirect"
	"strings"
	"testing"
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
