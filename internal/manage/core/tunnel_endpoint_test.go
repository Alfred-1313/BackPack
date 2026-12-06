package core

import (
	"testing"

	"github.com/backpack/backpack/config"
)

func TestTunnelSummarySeparatesRemotePeerFromLocalBind(t *testing.T) {
	tests := []struct {
		name             string
		cfg              config.Config
		bindOrDial, peer string
	}{
		{"TCP listener binds its own public IP", config.Config{Server: config.ServerConfig{BindAddr: "192.0.2.9:4190"}}, "192.0.2.9:4190", ""},
		{"TCP dialler targets Iran", config.Config{Client: config.ClientConfig{RemoteAddr: "[2001:db8::9]:4190"}}, "[2001:db8::9]:4190", "[2001:db8::9]:4190"},
		{"GRE listener knows the far address", config.Config{L3: config.L3Config{Mode: "listen", Addr: "192.0.2.9", Carrier: "gre"}}, "192.0.2.9", "192.0.2.9"},
		{"L2TPv3 dialler knows the far address", config.Config{L3: config.L3Config{Mode: "dial", Addr: "198.51.100.9", Carrier: "l2tpv3"}}, "198.51.100.9", "198.51.100.9"},
		{"Pengu shows Iran on Kharej", config.Config{Pengu: config.PenguConfig{Mode: "tls", Side: "kharej", Port: 6134, IranHost: "192.0.2.9", KharejHost: "198.51.100.9"}}, "192.0.2.9:6134", "192.0.2.9:6134"},
		{"Pengu shows Kharej on Iran", config.Config{Pengu: config.PenguConfig{Mode: "tls", Side: "iran", Port: 6134, IranHost: "192.0.2.9", KharejHost: "198.51.100.9"}}, "198.51.100.9:6134", "198.51.100.9:6134"},
		{"Dagger TUN uses its UDP port", config.Config{Dagger: config.DaggerConfig{Role: "server", Flavor: "tun", TUNProfile: "udp", TUNPort: 7723, Port: 443, KharejIP: "198.51.100.9"}}, "0.0.0.0:7723", "198.51.100.9"},
		{"Dagger raw TUN uses no port", config.Config{Dagger: config.DaggerConfig{Role: "client", Flavor: "tun", TUNProfile: "gre", Port: 443, IranIP: "192.0.2.9"}}, "192.0.2.9", "192.0.2.9"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tunnel, ok := tunnelOf("test", tc.cfg)
			if !ok || tunnel.Addr != tc.bindOrDial || tunnel.PeerAddr != tc.peer {
				t.Fatalf("addr=%q peer=%q listed=%v, want addr=%q peer=%q", tunnel.Addr, tunnel.PeerAddr, ok, tc.bindOrDial, tc.peer)
			}
		})
	}
}
