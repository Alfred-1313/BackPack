package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWSDataPathSurvivesUnavailableEndpoint(t *testing.T) {
	for _, transport := range []string{"ws", "wsmux"} {
		for _, blocked := range []string{"/tunnel", "/data"} {
			t.Run(transport+blocked, func(t *testing.T) {
				backend := startEchoBackend(t)
				tunnelPort, entryPort := freePort(t), freePort(t)
				target, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", tunnelPort))
				proxy := httputil.NewSingleHostReverseProxy(target)
				var denied, forwarded atomic.Int32
				front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasPrefix(r.URL.Path, blocked) {
						denied.Add(1)
						http.Error(w, "unavailable", http.StatusServiceUnavailable)
						return
					}
					if r.URL.Path != "/channel" {
						forwarded.Add(1)
					}
					proxy.ServeHTTP(w, r)
				}))
				defer front.Close()
				token := "ws-path-test-token-0123456789"
				srv := baseServerConfig(transport, tunnelPort, entryPort, backend.addr, token)
				cli := baseClientConfig(transport, strings.TrimPrefix(front.URL, "http://"), token, nil)
				pair := runPair(t, srv, cli, entryPort, tunnelPort)
				if err := pair.waitReady(tunnelReadyTimeout); err != nil {
					t.Fatal(err)
				}
				if err := pair.roundTrip(randomPayload(t, 64*1024)); err != nil {
					t.Fatal(err)
				}
				pair.Stop()
				if forwarded.Load() == 0 {
					t.Fatal("no data endpoint was exercised")
				}
				if blocked == "/data" && denied.Load() == 0 {
					t.Fatal("fallback was not exercised")
				}
			})
		}
	}
}
