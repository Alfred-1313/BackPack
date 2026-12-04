package webui

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpdateCacheSharesCheckAndRetriesAfterFailure(t *testing.T) {
	started := make(chan struct{})
	finish := make(chan struct{})
	var calls atomic.Int32
	cache := updateCache{check: func(ctx context.Context) (string, bool, string, error) {
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-finish:
				return "v2.0.11", false, "", errors.New("checksums unavailable")
			case <-ctx.Done():
				return "", false, "", ctx.Err()
			}
		}
		return "v2.0.11", true, "A refreshed build is available.", nil
	}}

	check := make(chan map[string]any, 1)
	go func() { check <- cache.get(t.Context(), false) }()
	<-started
	waitCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if got := cache.get(waitCtx, true); got["error"] != true || calls.Load() != 1 {
		t.Fatalf("waiting request started another check or did not cancel: %v, calls %d", got, calls.Load())
	}
	close(finish)
	if got := <-check; got["error"] != true || got["tag"] != "v2.0.11" {
		t.Fatalf("failed verification should keep the discovered tag: %v", got)
	}
	if got := cache.get(t.Context(), false); got["error"] != true || calls.Load() != 1 {
		t.Fatalf("opening the panel again should reuse the recent result: %v, calls %d", got, calls.Load())
	}
	if got := cache.get(t.Context(), true); got["available"] != true || calls.Load() != 2 {
		t.Fatalf("Check again should make a new check: %v, calls %d", got, calls.Load())
	}
}
