package webui

import (
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/enginectl"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/metrics"
	"github.com/backpack/backpack/internal/peerprobe"
	"github.com/backpack/backpack/internal/unitmetrics"
)

func TestLatencyAcrossCatalog(t *testing.T) {
	fixtures := tcpTransportFixtures()
	for _, id := range []string{"udp", "udp2raw/udp", "udp2raw/faketcp", "udp2raw/icmp", "udp-padder"} {
		fixtures = append(fixtures, mtProxyTarget{tunnel: manage.Tunnel{Transport: id, Role: "iran"}})
	}
	t.Logf("%d transport/role entries", len(fixtures))
	for i, tc := range fixtures {
		tun := tc.tunnel
		tun.Name = fmt.Sprintf("latency-fixture-%d", i)
		t.Run(tun.Transport+"-"+tun.Role, func(t *testing.T) {
			ms := 47
			other := 2
			socket := unitmetrics.Sample{Peer: "192.0.2.9", RTT: &other}
			if tc.routed {
				// A tunnel-interface observation takes priority over TCP.
				row := TunnelInfo{State: "online", Transport: tun.Transport, Ping: ms, Interface: "bpo-fixture", TunnelPort: "4262"}
				applyUnitSample(&row, tun.Service, socket)
				if row.Ping != ms {
					t.Fatal("replaced interface RTT")
				}
				row.Ping = -1
				applyUnitSample(&row, tun.Service, socket)
				if row.Ping != -1 {
					t.Fatal("fabricated interface RTT")
				}
				return
			}
			h := manage.Health{Active: true, Connected: true, State: "online", Engine: &enginectl.Status{Connected: true, PeerRTT: &ms}}
			row := tunnelInfo(tun, h, nil, nil)
			applySocketLatency(&row, socket)
			if row.Ping != ms {
				t.Fatalf("lost engine RTT: %d", row.Ping)
			}
			h.State = "offline"
			if v := tunnelInfo(tun, h, nil, nil).Ping; v != -1 {
				t.Fatalf("offline RTT: %d", v)
			}
			h.State = "online"
			h.Engine.Connected = false
			if v := tunnelInfo(tun, h, nil, nil).Ping; v != -1 {
				t.Fatalf("disconnected engine RTT: %d", v)
			}
		})
	}
}

func TestLatencyNeverDialsPublicEndpointOrUsesUnownedSocket(t *testing.T) {
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	row := TunnelInfo{Ping: -1}
	tun := manage.Tunnel{Addr: ln.Addr().String(), Transport: "tcp"}
	h := manage.Health{Active: true, Connected: true, State: "online"}
	observeOutbound(&row, tun, h, manage.Pair{}, false, nil)
	if row.Ping != -1 || row.State != "online" {
		t.Fatal(row)
	}
	_ = ln.SetDeadline(time.Now().Add(20 * time.Millisecond))
	if c, err := ln.Accept(); err == nil {
		c.Close()
		t.Fatal("created a public TCP connection")
	}
	observeInbound(&row, tun, h, map[string][]peerConn{tunnelPortOf(tun.Addr): {{IP: "192.0.2.7", RTT: 13}}}, metrics.Snapshot{}, nil)
	if row.Ping != -1 {
		t.Fatal("used a port-only socket RTT")
	}
}

func TestLatencyAuthenticatedForwardOnlyFromIran(t *testing.T) {
	port, err := peerprobe.NewPort()
	if err != nil {
		t.Fatal(err)
	}
	stop, err := peerprobe.Serve(port, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	var a, b, c config.Config
	a.Backhaul.Role, a.Backhaul.SetupProbePort, a.Backhaul.Token = "server", port, "test-key"
	b.Dagger.Role, b.Dagger.SetupProbePort, b.Dagger.SetupProbeKey = "server", port, "test-key"
	c.Paqet.Side, c.Paqet.Options.ProbePort, c.Paqet.Key = "iran", port, "test-key"
	for i, cfg := range []config.Config{a, b, c} {
		rows := []TunnelInfo{{Name: fmt.Sprint("forward", i), State: "running", Ping: -1}}
		observeConfiguredLatency(&rows[0], cfg)
		waitForLatency(rows)
		if rows[0].Ping < 0 {
			t.Fatalf("missing authenticated latency %d", i)
		}
	}
	a.Backhaul.Role, b.Dagger.Role, c.Paqet.Side = "client", "client", "kharej"
	for _, cfg := range []config.Config{a, b, c} {
		if p, _ := latencyForward(cfg); p != 0 {
			t.Fatal("measured the local responder")
		}
	}
	a.Backhaul.Role, a.Backhaul.Token = "server", "wrong-key"
	rows := []TunnelInfo{{Name: "forward0", State: "running", Ping: -1, TunnelPort: "4262"}}
	observeConfiguredLatency(&rows[0], a)
	waitForLatency(rows)
	n := 12
	applySocketLatency(&rows[0], unitmetrics.Sample{Peer: "192.0.2.7", RTT: &n})
	if rows[0].Ping != -1 {
		t.Fatal("failed challenge inherited latency")
	}
}

func TestLatencyOnEstablishedForwardWhenRelayIsVerified(t *testing.T) {
	for _, tr := range []string{"gost-direct-v2", "gost-direct-v3", "backhaul/tcp", "tcp"} {
		row := TunnelInfo{State: "online", PeerIP: "192.0.2.7", TunnelPort: "6134", Transport: tr, Ping: -1}
		rtt := 38
		s := unitmetrics.Sample{Peer: "192.0.2.8", RTT: &rtt}
		applyUnitSample(&row, "test", s)
		if row.Ping != -1 {
			t.Fatal("used another peer's sample", tr)
		}
		s.Peer = row.PeerIP
		applyUnitSample(&row, "test", s)
		if row.Ping != rtt {
			t.Fatal("lost established socket RTT", tr)
		}
		row.Ping = 57
		applyUnitSample(&row, "test", s)
		if row.Ping != 57 {
			t.Fatal("replaced control echo", tr)
		}
	}
}
