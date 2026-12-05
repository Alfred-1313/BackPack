package webui

import (
	"context"
	"encoding/json"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/enginectl"
	"github.com/backpack/backpack/internal/manage"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestPendingSetupCardReplacedByConfiguredTunnel(t *testing.T) {
	pending := []manage.PendingPeerSetup{{Name: "fresh-gre", Direction: "direct", Transport: "l3/gre", Ports: "1212"}}
	rows := includePendingPeerCards(nil, pending)
	if len(rows) != 1 || rows[0].State != "waiting-peer" || rows[0].Ports != "1212" {
		t.Fatalf("closing the Setup dialog loses its card: %+v", rows)
	}
	completed := TunnelInfo{Name: "fresh-gre", Transport: "l3/gre", State: "online", Ping: 26}
	rows = includePendingPeerCards([]TunnelInfo{completed}, pending)
	if len(rows) != 1 || rows[0].State != "online" || rows[0].Ping != 26 {
		t.Fatalf("configured tunnel did not take over: %+v", rows)
	}
}

func TestLiveGRECardHasInTunnelRTTBeforeDiskMetrics(t *testing.T) {
	ping := 41
	tun := manage.Tunnel{Name: "test-live-gre", Role: "iran", Transport: "l3/gre"}
	status := &enginectl.Status{Name: tun.Name, Transport: "l3-gre", Connected: true, PeerRTT: &ping, Traffic: &enginectl.TrafficTotals{In: 1111, Out: 2222}}
	row := tunnelInfo(tun, manage.Health{Active: true, Connected: true, State: "online", Engine: status}, nil, nil)
	if row.State != "online" || row.Ping != 41 || row.TotalBytes != 3333 {
		t.Fatalf("live GRE readings dropped while waiting for a snapshot: %+v", row)
	}
	row = tunnelInfo(tun, manage.Health{Active: true, State: "unknown"}, nil, nil)
	if row.State != "checking-peer" || row.Ping != -1 {
		t.Fatalf("an unconfirmed peer was not shown as checking: %+v", row)
	}
}

// Exercise the list endpoint with a real engine control socket and no snapshot.
// The isolated VM supplies a systemctl stub for this one fixture unit.
func TestTunnelAPIReadsLiveGREStatusBeforeFirstSnapshot(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" || os.Getenv("BP_TEST_GRE_SYSTEMCTL") != "1" {
		t.Skip("requires the isolated Linux fixture")
	}
	name := "qa-gre-live-panel"
	conf := app.ConfigPath(name)
	if _, err := os.Stat(conf); !os.IsNotExist(err) {
		t.Fatal("fixture name already exists")
	}
	if err := os.MkdirAll(app.ServiceDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf, []byte(`[l3]
mode = "dial"
carrier = "gre"
addr = "192.0.2.18"
iface = "bp0"
local_ip = "10.10.7.1/30"
peer_ip = "10.10.7.2"
gre_key = 18
`), 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(conf)
	unit := app.ServiceDir + "/" + app.ServiceName(name)
	if err := os.WriteFile(unit, []byte("[Service]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(unit)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rtt := 23
	done := make(chan error, 1)
	go func() {
		done <- enginectl.Serve(ctx, name, liveGREFixture{enginectl.Status{Name: name, Transport: "l3-gre", Connected: true, Peer: "192.0.2.18", PeerRTT: &rtt, Traffic: &enginectl.TrafficTotals{In: 512, Out: 1024}}})
	}()
	srv := &server{}
	deadline := time.Now().Add(5 * time.Second)
	var rows []TunnelInfo
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("engine control socket: %v", err)
		default:
		}
		w := httptest.NewRecorder()
		srv.handleTunnels(w, httptest.NewRequest("GET", "/api/tunnels", nil))
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil {
			t.Fatalf("list endpoint: %d", w.Code)
		}
		for _, row := range rows {
			if row.Name == name && row.State == "online" && row.Ping == 23 && row.TotalBytes == 1536 {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("configured GRE did not report the live peer and RTT: %+v", rows)
}

type liveGREFixture struct{ status enginectl.Status }

func (f liveGREFixture) Status() enginectl.Status { return f.status }
func (liveGREFixture) RestartTransport() error    { return nil }
