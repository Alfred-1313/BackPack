package webui

import (
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/unitmetrics"
	"testing"
)

func TestHelperObservations(t *testing.T) {
	rtt := 17
	sample := unitmetrics.Sample{Peer: "203.0.113.7", Source: "Service IP", In: 100, Out: 50, RTT: &rtt}
	for _, tr := range []string{"backhaul/tcp", "pengu/xhttp", "ctunnel/tcp", "wattunnel/tcp", "eztunnel/tcp", "matrix", "pahlavi/tcp", "paqet/kcp", "dagger/tun", "udp2raw/udp", "gost-direct", "omni-hysteria"} {
		t.Run(tr, func(t *testing.T) {
			row := TunnelInfo{Transport: tr, TunnelPort: "443", PeerIP: sample.Peer, State: "running", Ping: -1}
			applyUnitSample(&row, tr, sample)
			if row.State != "running" || row.TotalBytes != 150 || row.Ping != 17 || row.LatencySource != "TCP" {
				t.Fatal(row)
			}
			row = TunnelInfo{Transport: tr, TunnelPort: "443", PeerIP: sample.Peer, State: "online", HasInterfaceTraffic: true, InBytes: 10, Ping: 8}
			applyUnitSample(&row, tr, sample)
			if row.InBytes != 10 || row.Ping != 8 || row.TrafficSource != "" {
				t.Fatal(row)
			}
			row = TunnelInfo{Transport: tr, TunnelPort: "443", PeerIP: sample.Peer, State: "offline", Ping: -1}
			applyUnitSample(&row, tr, sample)
			if row.Ping != -1 || row.State != "offline" {
				t.Fatal(row)
			}
		})
	}
}

func TestHelperDirection(t *testing.T) {
	for _, tc := range []struct {
		transport, role string
		dial            bool
	}{
		{"backhaul/tcp", "server", false}, {"backhaul/tcp", "client", true},
		{"udp2raw/udp", "server", true}, {"udp2raw/udp", "client", false},
	} {
		if helperDials(manage.Tunnel{Transport: tc.transport, Role: tc.role}) != tc.dial {
			t.Fatal(tc)
		}
	}
}
