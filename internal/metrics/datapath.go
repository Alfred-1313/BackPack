package metrics

import (
	"sync"
	"sync/atomic"
	"time"
)

// A control channel may be healthy while the peer cannot open data channels.
// Keep this separate from Connected, which the watchdog uses for recovery.
type DataPathIssue struct {
	Since    time.Time `json:"since"`
	Failures int       `json:"failures"`
}

const dataPathGrace = 15 * time.Second
const dataPathFailureWindow = 5 * time.Second
const dataPathRecent = 45 * time.Second

// One tracker belongs to one generation of a pooled WebSocket connection.
// Late failures from an abandoned generation cannot replace the new reading.
type DataPathTracker struct {
	mu                        sync.Mutex
	started                   time.Time
	ready                     time.Time
	firstFailure, lastFailure time.Time
	failures                  int
	stalled                   bool
	baselineIn, baselineOut   uint64
}

var currentDataPath atomic.Pointer[DataPathTracker]

// Publish makes this generation the one read by the panel.
func (d *DataPathTracker) Publish() {
	d.mu.Lock()
	d.started = time.Now()
	d.ready = time.Time{}
	d.firstFailure = time.Time{}
	d.lastFailure = time.Time{}
	d.failures = 0
	d.stalled = false
	d.baselineIn, d.baselineOut = Traffic()
	d.mu.Unlock()
	currentDataPath.Store(d)
}

func (d *DataPathTracker) Ready() { d.readyAt(time.Now()) }

func (d *DataPathTracker) readyAt(now time.Time) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ready = now
	d.baselineIn, d.baselineOut = Traffic()
	d.firstFailure = time.Time{}
	d.lastFailure = time.Time{}
	d.failures = 0
	d.stalled = false
}

func (d *DataPathTracker) Fail() { d.failAt(time.Now()) }

func (d *DataPathTracker) failAt(now time.Time) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.firstFailure.IsZero() || (!d.stalled && now.Sub(d.lastFailure) > dataPathRecent) {
		d.firstFailure = now
		d.baselineIn, d.baselineOut = Traffic()
		d.failures = 0
	}
	d.lastFailure = now
	d.failures++
	if d.failures >= 3 && d.lastFailure.Sub(d.firstFailure) >= dataPathFailureWindow {
		d.stalled = true
	}
}

func (d *DataPathTracker) issueAt(now time.Time) *DataPathIssue {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.started.IsZero() || now.Sub(d.started) < dataPathGrace {
		return nil
	}
	// Traffic can still be crossing already-open data connections while new
	// handshakes fail. A working relay must not be described as unavailable.
	in, out := Traffic()
	if (d.ready.IsZero() || d.failures > 0) && (in != d.baselineIn || out != d.baselineOut) {
		d.ready = now
		d.baselineIn, d.baselineOut = in, out
		d.firstFailure = time.Time{}
		d.lastFailure = time.Time{}
		d.failures = 0
		d.stalled = false
		return nil
	}
	if d.ready.IsZero() {
		return &DataPathIssue{Since: d.started, Failures: d.failures}
	}
	if d.stalled {
		return &DataPathIssue{Since: d.firstFailure, Failures: d.failures}
	}
	return nil
}

func snapshotDataPath() *DataPathIssue {
	return currentDataPath.Load().issueAt(time.Now())
}
