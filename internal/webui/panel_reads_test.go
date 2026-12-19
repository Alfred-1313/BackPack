package webui

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPanelSharedRead(t *testing.T) {
	var read panelRead[int]
	unblock := make(chan struct{})
	first := read.join(func() int { <-unblock; return 42 })
	next := read.join(func() int { return -1 })
	if next != first {
		t.Fatal("duplicate probe")
	}
	req := httptest.NewRequest("GET", "/", nil)
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	if _, ok := next.wait(httptest.NewRecorder(), req.WithContext(ctx), time.Second); ok {
		t.Fatal("cancelled caller waited")
	}
	w := httptest.NewRecorder()
	if _, ok := next.wait(w, req, time.Millisecond); ok || w.Code != 503 {
		t.Fatal("slow probe looked successful")
	}
	close(unblock)
	if v, ok := first.wait(httptest.NewRecorder(), req, time.Second); !ok || v != 42 {
		t.Fatal("cancelled waiter broke other caller")
	}
	if v, ok := read.join(func() int { return 43 }).wait(httptest.NewRecorder(), req, time.Second); !ok || v != 43 {
		t.Fatal("read returned stale data")
	}
}
