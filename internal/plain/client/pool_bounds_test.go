package client

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
)

func TestPlainPoolBoundsConcurrentHandshakes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := &clientGen{ctx: ctx}
	ready := make([]func(), 0, 64)
	for range 64 {
		done, ok := g.beginPoolDial(64)
		if !ok {
			t.Fatal("rejected permitted dial")
		}
		ready = append(ready, done)
	}
	if done, ok := g.beginPoolDial(64); ok {
		done()
		t.Fatal("exceeded handshake bound")
	}
	for _, done := range ready {
		done()
		done()
	}
	if n := atomic.LoadInt32(&g.dialingConnections); n != 0 {
		t.Fatal(n)
	}
	atomic.StoreInt32(&g.poolConnections, 64)
	if done, ok := g.beginPoolDial(64); ok {
		done()
		t.Fatal("oversized pool")
	}
	atomic.StoreInt32(&g.poolConnections, 0)
	cancel()
	if done, ok := g.beginPoolDial(64); ok {
		done()
		t.Fatal("dial after cancellation")
	}
}

func TestPlainPoolRefillsAfterFailedInitialDial(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := &clientGen{ctx: ctx, controlFlow: make(chan struct{}, 100)}
	var attempts atomic.Int32
	refilled := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		maintainPool(g, 1, 4, false, logrus.New(), func() {
			ready, ok := g.beginPoolDial(4)
			if !ok {
				return
			}
			defer ready()
			if attempts.Add(1) == 1 {
				return
			}
			atomic.AddInt32(&g.poolConnections, 1)
			select {
			case refilled <- struct{}{}:
			default:
			}
		})
	}()
	select {
	case <-refilled:
	case <-time.After(4 * time.Second):
		t.Fatal("initial failure left the pool empty")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("pool loop did not stop")
	}
}
