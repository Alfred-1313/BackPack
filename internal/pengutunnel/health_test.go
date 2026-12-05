package pengutunnel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestPenguHealthOnlyReportsLivePeersForTheMatchingTransport(t *testing.T) {
	for _, tc := range []struct {
		name, body       string
		status           int
		connected, valid bool
	}{
		{"connected", `{"alive":true,"peers":2,"transport":"xhttp"}`, 200, true, true},
		{"waiting", `{"alive":false,"peers":0,"role":"server","transport":"xhttp","uptime_s":2}`, 503, false, true},
		{"process only", `{"alive":true,"peers":0,"transport":"xhttp"}`, 200, false, true},
		{"wrong carrier", `{"alive":true,"peers":2,"transport":"wss"}`, 200, false, false},
		{"unrelated 503", `{"error":"busy"}`, 503, false, false},
		{"503 with conflicting peer state", `{"alive":true,"peers":2,"transport":"xhttp"}`, 503, false, false},
		{"not a health response", `{"ok":true,"peers":2,"transport":"xhttp"}`, 200, false, false},
		{"too much data", strings.Repeat(" ", 16384), 200, false, false},
		{"redirect", "", 302, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/health" || r.Method != http.MethodGet {
					t.Errorf("unexpected health request %s %s", r.Method, r.URL.Path)
				}
				if tc.status == http.StatusFound {
					w.Header().Set("Location", "/health")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			addr, err := netip.ParseAddrPort(server.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			h, err := ReadHealth(context.Background(), addr.Port(), "xhttp")
			if (err == nil) != tc.valid || h.Connected() != tc.connected {
				t.Fatalf("health = %+v, err = %v", h, err)
			}
		})
	}
}
