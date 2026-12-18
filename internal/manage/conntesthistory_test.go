package manage

import (
	"fmt"
	"testing"
)

func TestConnectionTestHistorySeparatesMeasurements(t *testing.T) {
	old := ConnTestHistoryRoot
	ConnTestHistoryRoot = t.TempDir()
	defer func() { ConnTestHistoryRoot = old }()
	rows := make([]ConnTestResult, 150)
	for i := range rows {
		rows[i] = ConnTestResult{Kind: "direct", Transport: fmt.Sprintf("test-%d", i), Status: ctOK, OK: 60, Tried: 60, RTTms: 42, Detail: "not for history"}
	}
	paths := []ConnTestPath{{Host: "192.0.2.1", Kharej: "198.51.100.2", Family: "IPv4", State: "done", Rows: rows}}
	for _, mode := range []string{"gaming", "latency", "bandwidth"} {
		if err := SaveConnTestHistory("turbo", mode, paths, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveConnTestHistory("turbo", "latency", paths, false); err != nil {
		t.Fatal(err)
	}
	v := ConnTestHistory()
	if len(v.Runs) != 4 || len(v.Compare) != 450 || v.Warning != "" {
		t.Fatalf("runs=%d groups=%d warning=%q", len(v.Runs), len(v.Compare), v.Warning)
	}
}
