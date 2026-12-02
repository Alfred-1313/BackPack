package manage

import (
	"testing"

	"github.com/backpack/backpack/config"
)

func TestRestoredCoreRequirements(t *testing.T) {
	for _, tc := range []struct{ transport, want string }{
		{"pengu/tcpfwd", "PenguTunnel"}, {"pengu/gre", "PenguTunnel"},
		{"native/xtcpmux", ""}, {"native/dagger-https", ""}, {"backhaul/tun-ipx", "Backhaul"},
		{"dagger/tun", "DaggerConnect"}, {"matrix", "Matrix (Tinc)"},
		{"l3/easytier", "Easy-Mesh v2"}, {"l3/waterwall-packet", "WaterWall"},
		{"l3/gre", ""}, {"udp-padder", "UDP Padder"},
		{"gost-direct-v2", "GOST 2"}, {"omni-routed-udp", "OmniTunnel"},
		{"pahlavi/tcp", "Pahlavi"}, {"paqet/kcp", "Paqet"},
	} {
		if name, _ := restoredCore(Tunnel{Transport: tc.transport}, config.Config{}); name != tc.want {
			t.Errorf("%s requires %q, want %q", tc.transport, name, tc.want)
		}
	}
	var cfg config.Config
	cfg.Server.Naive.Binary = "/opt/sing-box"
	cfg.Client.Naive.Binary = "/opt/naive"
	if name, binary := restoredCore(Tunnel{Role: "server", Transport: "tcp"}, cfg); name != "sing-box" || binary != "/opt/sing-box" {
		t.Fatalf("Naive server requires %q at %q", name, binary)
	}
	if name, binary := restoredCore(Tunnel{Role: "client", Transport: "tcp"}, cfg); name != "NaiveProxy" || binary != "/opt/naive" {
		t.Fatalf("Naive client requires %q at %q", name, binary)
	}
	cfg.Client.Naive.Mode = "anytls"
	if name, _ := restoredCore(Tunnel{Role: "client", Transport: "anytls"}, cfg); name != "sing-box" {
		t.Fatalf("AnyTLS client requires %q", name)
	}
}
