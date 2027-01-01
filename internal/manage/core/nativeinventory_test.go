package core

import (
	"fmt"
	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"testing"
)

func TestEveryNativeTransportKeepsItsInventoryEntry(t *testing.T) {
	for _, transport := range []string{"tcp", "tcpmux", "udp", "udp-padder", "kcp", "xdi", "quic", "pck", "ws", "wss", "wsmux", "wssmux", "stealth"} {
		for _, role := range []string{"server", "client"} {
			field := "bind_addr"
			if role == "client" {
				field = "remote_addr"
			}
			var cfg config.Config
			_, err := toml.Decode(fmt.Sprintf("[%s]\n%s = \"192.0.2.1:4500\"\ntransport = \"%s\"\n", role, field, transport), &cfg)
			if err != nil {
				t.Fatal(err)
			}
			row, ok := tunnelOf("native-test", cfg)
			if !ok || row.Transport != transport || row.Role != role {
				t.Fatalf("%s %s was lost from inventory: %+v", role, transport, row)
			}
		}
	}
	for _, carrier := range []string{"gre", "ip6gre", "gretap", "l2tpv3", "easytier", "waterwall-packet", "pck", "xdi", "sni", "spoof"} {
		var cfg config.Config
		_, err := toml.Decode(fmt.Sprintf("[l3]\nmode=\"dial\"\ncarrier=\"%s\"\naddr=\"192.0.2.1:4500\"\n", carrier), &cfg)
		if err != nil {
			t.Fatal(err)
		}
		row, ok := tunnelOf("direct-test", cfg)
		if !ok || row.Transport != "l3/"+carrier {
			t.Fatalf("%s vanished from inventory: %+v", carrier, row)
		}
	}
}
