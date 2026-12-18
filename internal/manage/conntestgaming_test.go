package manage

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

// A 120ms peer must carry probes paced at 20ms without falsely losing them.
func TestConnectionTestGamingPipeline(t *testing.T) {
	client, peer := net.Pipe()
	defer peer.Close()
	const count = 20
	type reply struct {
		body [32]byte
		due  time.Time
	}
	queue := make(chan reply, count)
	go func() {
		defer close(queue)
		for range count {
			var r reply
			if _, err := io.ReadFull(peer, r.body[:]); err != nil {
				return
			}
			r.due = time.Now().Add(120 * time.Millisecond)
			queue <- r
		}
	}()
	go func() {
		for r := range queue {
			time.Sleep(time.Until(r.due))
			if _, err := peer.Write(r.body[:]); err != nil {
				return
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c := &connTestCase{kind: "direct", tr: "gre", gaming: true, latencyOnly: true}
	start := time.Now()
	result := ctGamingProbe(ctx, c, client, ConnTestResult{Kind: c.kind, Transport: c.tr}, nil, count, 20*time.Millisecond)
	if result.Status != ctOK || result.OK != count || result.Tried != count || result.RTTms < 100 || result.WorstMs < 100 || time.Since(start) > 2*time.Second {
		t.Fatalf("stable high-latency path: %+v", result)
	}
}
func TestConnectionTestGamingSelection(t *testing.T) {
	o, err := ConnTestSelection("direct", "gaming", ConnTestProtocols{Direct: []string{"gre"}}, true)
	if err != nil || !o.Gaming || !o.LatencyOnly {
		t.Fatalf("gaming: %+v %v", o, err)
	}
	o, err = ConnTestSelection("spoof", "gaming", ConnTestProtocols{}, true)
	if err != nil || o.Gaming || !o.LatencyOnly {
		t.Fatalf("spoof: %+v %v", o, err)
	}
	if ctGamingScore(40, 5, 0.5) >= ctGamingScore(40, 5, 1) {
		t.Fatal("loss must increase score")
	}
}
