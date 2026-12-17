package optimize

import (
	"slices"
	"testing"
)

func TestTCPPolicyKeepsExplicitSettingsDuringOptimize(t *testing.T) {
	normal, managed := tuningRows(false), tuningRows(true)
	if len(normal)-len(managed) != 2 {
		t.Fatal("expected exactly two managed settings")
	}
	for _, row := range normal {
		excluded := row[0] == "net.ipv4.tcp_congestion_control" || row[0] == "net.core.default_qdisc"
		if slices.Contains(managed, row) == excluded {
			t.Error(row[0])
		}
	}
}
