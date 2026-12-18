package metrics

import (
	"testing"
	"time"
)

func TestWebSocketDataPathTracksStallAndRecovery(t *testing.T) {
	start := time.Now()
	in, out := Traffic()
	d := &DataPathTracker{started: start, baselineIn: in, baselineOut: out}
	if issue := d.issueAt(start.Add(10 * time.Second)); issue != nil {
		t.Fatal("warned during startup")
	}
	if issue := d.issueAt(start.Add(16 * time.Second)); issue == nil {
		t.Fatal("control only was deemed healthy")
	}
	d.readyAt(start.Add(17 * time.Second))
	if issue := d.issueAt(start.Add(18 * time.Second)); issue != nil {
		t.Fatal("failed to clear initial warning")
	}
	// A single slow dial during working traffic must not mark the tunnel down.
	d.failAt(start.Add(25 * time.Second))
	if issue := d.issueAt(start.Add(26 * time.Second)); issue != nil {
		t.Fatal("single transient failure was treated as a stall")
	}
	d.failAt(start.Add(28 * time.Second))
	d.failAt(start.Add(31 * time.Second))
	if issue := d.issueAt(start.Add(32 * time.Second)); issue == nil || issue.Failures != 3 {
		t.Fatal(issue)
	}
	if d.issueAt(start.Add(2*time.Minute)) == nil {
		t.Fatal("stall cleared without positive evidence")
	}
	d.readyAt(start.Add(2*time.Minute + time.Second))
	if issue := d.issueAt(start.Add(2*time.Minute + 2*time.Second)); issue != nil {
		t.Fatal("stale warning after recovery")
	}
}

func TestWebSocketDataPathOldGenerationCannotReplaceNewReading(t *testing.T) {
	t.Cleanup(ClearPeer)
	old := &DataPathTracker{}
	old.Publish()
	next := &DataPathTracker{}
	next.Publish()
	old.Fail()
	if currentDataPath.Load() != next {
		t.Fatal("old generation overwrote new data path")
	}
	ClearPeer()
	if currentDataPath.Load() != nil {
		t.Fatal("data path survived disconnect")
	}
}

func TestWebSocketDataPathDoesNotFlagExistingFlowAsUnavailable(t *testing.T) {
	in, out := Traffic()
	t.Cleanup(func() { bytesIn.Store(in); bytesOut.Store(out) })
	start := time.Now()
	d := &DataPathTracker{started: start}
	d.readyAt(start.Add(time.Second))
	d.failAt(start.Add(20 * time.Second))
	d.failAt(start.Add(23 * time.Second))
	d.failAt(start.Add(26 * time.Second))
	AddBytes(1024, 1024)
	if issue := d.issueAt(start.Add(27 * time.Second)); issue != nil {
		t.Fatal("data was still crossing established connections")
	}
}
