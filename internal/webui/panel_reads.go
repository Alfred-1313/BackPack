package webui

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/manage"
)

// Share only work in progress. Never serve a cached result after an install,
// and keep the result independent of each caller's session and permissions.
type panelRead[T any] struct {
	mu     sync.Mutex
	active *readResult[T]
}
type readResult[T any] struct {
	done  chan struct{}
	value T
}

func (p *panelRead[T]) join(read func() T) *readResult[T] {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active != nil {
		return p.active
	}
	r := &readResult[T]{done: make(chan struct{})}
	p.active = r
	go func() {
		r.value = read()
		p.mu.Lock()
		p.active = nil
		close(r.done)
		p.mu.Unlock()
	}()
	return r
}

// A disconnected browser releases its waiter, not the shared probe. Even
// if a local filesystem stalls, further polls join the same bounded work.
func (r *readResult[T]) wait(w http.ResponseWriter, req *http.Request, timeout time.Duration) (T, bool) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-r.done:
		return r.value, true
	case <-req.Context().Done():
	case <-timer.C:
		http.Error(w, "Server check timed out. Try again.", http.StatusServiceUnavailable)
	}
	var zero T
	return zero, false
}

func (s *server) readEngines(w http.ResponseWriter, req *http.Request) ([]manage.EngineCheck, bool) {
	return s.inventory.join(func() []manage.EngineCheck {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		return manage.EngineChecks(ctx)
	}).wait(w, req, 12*time.Second)
}
