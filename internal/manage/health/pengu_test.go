package health

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/backpack/backpack/internal/manage/core"
)

func TestPenguHealthTransitionsWithAuthenticatedPeers(t *testing.T) {
	var connected atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if connected.Load() {
			_, _ = w.Write([]byte(`{"alive":true,"peers":1,"transport":"xhttp"}`))
		} else {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"alive":false,"peers":0,"transport":"xhttp"}`))
		}
	}))
	defer server.Close()
	port := uint16(server.Listener.Addr().(*net.TCPAddr).Port)
	tunnel := core.Tunnel{Name: "example", Transport: "pengu/xhttp", PenguHealthPort: port}
	for _, tc := range []struct {
		peer bool
		want string
	}{{false, "offline"}, {true, "online"}, {false, "offline"}} {
		connected.Store(tc.peer)
		h := Health{Active: true}
		readPenguHealth(tunnel, &h)
		if h.Connected != tc.peer || h.State != tc.want || h.Detail == "" {
			t.Fatalf("unexpected health after peer state %v: %+v", tc.peer, h)
		}
	}
	server.Close()
	h := Health{Active: true}
	readPenguHealth(tunnel, &h)
	if h.Connected || h.State != "running" {
		t.Fatalf("a missing endpoint is service state only: %+v", h)
	}
}
