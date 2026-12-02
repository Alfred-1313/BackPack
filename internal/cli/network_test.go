package cli

import (
	"strings"
	"testing"
)

func TestICMPCommandRejectsInvalidInputBeforeWriting(t *testing.T) {
	if !IsCommand("network") {
		t.Fatal("network command is unreachable")
	}
	for _, args := range [][]string{{"network"}, {"network", "other"}, {"network", "icmp", "apply"}, {"network", "icmp", "apply", "bp-icmp://1.AQI"}, {"network", "icmp", "apply", "bp-icmp://1.AQE", "extra"}} {
		r := Run(args)
		if r.Code != CodeUsage || r.Err == "" {
			t.Fatalf("bad input accepted: %v %+v", args, r)
		}
	}
	for _, enabled := range []bool{false, true} {
		r := icmpResult(enabled)
		want := "disabled"
		if enabled {
			want = "enabled"
		}
		if r.Code != 0 || !strings.Contains(r.Out, want) || !strings.Contains(r.Out, "until reboot") {
			t.Fatal("missing readable result")
		}
	}
}
