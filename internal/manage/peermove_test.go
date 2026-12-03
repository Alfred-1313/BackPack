package manage

import (
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/tunnel/l3"
)

func TestMovePeerRetargetsOnlyTheMatchingClient(t *testing.T) {
	initial := `[client]
remote_addr = "203.0.113.1:8443"
transport = "ws"
token = "shared-key"
fallback_addrs = ["203.0.113.2:8443"]
edge_ip = "203.0.113.3"
proxy = "socks5://203.0.113.4:1080"
health_failover = true
load_balance = true
connection_pool = 15
custom_option = "keep"
`
	link := ShareLink{Kind: "reverse", From: "iran", Tr: "ws", Tok: "shared-key", Port: "8443"}
	updated, matched, err := configureReversePeerMove(initial, link, "198.51.100.20")
	if err != nil || !matched {
		t.Fatalf("matching client refused: %v", err)
	}
	var result config.Config
	if _, err := toml.Decode(updated, &result); err != nil {
		t.Fatal(err)
	}
	c := result.Client
	if c.RemoteAddr != "198.51.100.20:8443" || len(c.FallbackAddrs) != 0 ||
		c.EdgeIP != "" || c.Proxy != "" || c.HealthFailover || c.LoadBalance ||
		c.ConnectionPool != 15 || !strings.Contains(updated, "custom_option") {
		t.Fatal("transfer did not isolate the new destination or keep other settings")
	}
	for _, bad := range []ShareLink{
		{Tr: "tcp", Tok: link.Tok, Port: link.Port},
		{Tr: link.Tr, Tok: "wrong-key", Port: link.Port},
		{Tr: link.Tr, Tok: link.Tok, Port: "443"},
	} {
		if _, matched, _ := configureReversePeerMove(initial, bad, "198.51.100.20"); matched {
			t.Fatal("different tunnel matched the transfer link")
		}
	}
	again, matched, err := configureReversePeerMove(updated, link, "198.51.100.20")
	if !matched || err != nil || again != updated {
		t.Fatal("repeating the same transfer changed the file")
	}
}

func TestMovePeerKeepsNativeBackhaulTuning(t *testing.T) {
	initial := `[backhaul]
native = true
role = "client"
mode = "xtcpmux"
iran_host = "203.0.113.1"
port = 8443
token = "shared-key"
[backhaul.mux]
backups = ["203.0.113.2:8443"]
heartbeat_seconds = 12
`
	link := ShareLink{Kind: "reverse", From: "iran", Tr: "native-xtcpmux", Tok: "shared-key", Port: "8443"}
	out, matched, err := configureReversePeerMove(initial, link, "198.51.100.20")
	if !matched || err != nil {
		t.Fatalf("matching client refused: %v", err)
	}
	var result config.Config
	if _, err := toml.Decode(out, &result); err != nil {
		t.Fatal(err)
	}
	if c := result.Backhaul; c.IranHost != "198.51.100.20" || c.Mux == nil || len(c.Mux.Backups) != 0 || c.Mux.HeartbeatSeconds != 12 {
		t.Fatal("transfer kept old destinations or dropped performance settings")
	}
}

func TestMovePeerAvailabilityChecksDirectionAndIdentity(t *testing.T) {
	for _, test := range []struct {
		link ShareLink
		want bool
	}{
		{ShareLink{Kind: "reverse", From: "iran", Tr: "tcp", Tok: "same"}, true},
		{ShareLink{Kind: "reverse", From: "kharej", Tr: "tcp", Tok: "same"}, false},
		{ShareLink{Kind: "reverse", From: "iran", Tr: "dagger-https", Tok: "same"}, false},
		{ShareLink{Kind: "direct", From: "iran", Tr: "pck", Tok: "same"}, false},
		{ShareLink{Kind: "direct", From: "iran", Tr: l3.CarrierGRE, GREKey: 10}, true},
		{ShareLink{Kind: "direct", From: "iran", Tr: l3.CarrierGRE}, false},
		{ShareLink{Kind: "direct", From: "iran", Tr: l3.CarrierL2TPv3, L2TPTunnelID: 8, L2TPPeerTunnelID: 6, L2TPSessionID: 5, L2TPPeerSessionID: 7}, true},
		{ShareLink{Kind: "direct", From: "iran", Tr: l3.CarrierL2TPv3, L2TPTunnelID: 8, L2TPPeerTunnelID: 6}, false},
	} {
		if got := supportsPeerMove(test.link); got != test.want {
			t.Errorf("%s from %s: availability %t, want %t", test.link.Tr, test.link.From, got, test.want)
		}
	}
}

func TestMovePeerCommandOverridesTheOldLinkAddress(t *testing.T) {
	command := movePeerCommand("backpack://2.example", "203.0.113.10", "198.51.100.15")
	if command != "sudo backpack link apply --move-peer --host 198.51.100.15 'backpack://2.example'" {
		t.Fatal("the transfer used the address that could have been restored from a different server")
	}
}
