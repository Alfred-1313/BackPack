package health

import (
	"testing"
	"time"

	"github.com/backpack/backpack/internal/metrics"
)

func TestDataPathHealthOnlyShowsFreshEngineEvidence(t *testing.T) {
	connected := true
	stamp := time.Now()
	state := metrics.Snapshot{Taken: stamp, Connected: &connected, DataPath: &metrics.DataPathIssue{Since: stamp, Failures: 7}}
	if dataPathDown(state) == "" {
		t.Fatal("missing data path issue")
	}
	state.Taken = stamp.Add(-3 * time.Minute)
	if dataPathDown(state) != "" {
		t.Fatal("stale data path issue")
	}
	state.Taken = stamp
	connected = false
	if dataPathDown(state) != "" {
		t.Fatal("disconnected control mislabelled")
	}
	connected = true
	state.DataPath = nil
	if dataPathDown(state) != "" {
		t.Fatal("old or healthy snapshot marked as stalled")
	}
}
