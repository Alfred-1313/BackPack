package manage

import (
	"net/netip"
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

func TestMovePeerSupportsAllExternalCores(t *testing.T) {
	newV4 := netip.MustParseAddr("198.51.100.55")
	newV6 := netip.MustParseAddr("2001:db8::55")
	cases := []struct {
		name    string
		initial string
		link    ShareLink
		addr    netip.Addr
		check   func(*testing.T, config.Config)
	}{
		{
			name:    "backhaul-tcpmux",
			initial: "[backhaul]\nrole = \"client\"\nmode = \"tcpmux\"\niran_host = \"203.0.113.1\"\nport = 8443\ntoken = \"bh-tok\"\n",
			link:    ShareLink{Kind: "reverse", From: "iran", Tr: "backhaul-tcpmux", Tok: "bh-tok", Port: "8443"},
			addr:    newV4,
			check:   func(t *testing.T, c config.Config) { if c.Backhaul.IranHost != "198.51.100.55" { t.Fatalf("got %q", c.Backhaul.IranHost) } },
		},
		{
			name:    "dagger-https",
			initial: "[dagger]\nrole = \"client\"\nflavor = \"https\"\niran_ip = \"203.0.113.1\"\nport = 443\nlicense = \"dg-tok\"\n",
			link:    ShareLink{Kind: "reverse", From: "iran", Tr: "dagger-https", Tok: "dg-tok", Port: "443"},
			addr:    newV4,
			check:   func(t *testing.T, c config.Config) { if c.Dagger.IranIP != "198.51.100.55" { t.Fatalf("got %q", c.Dagger.IranIP) } },
		},
		{
			name:    "dagger-dc6",
			initial: "[dagger]\nrole = \"client\"\nflavor = \"dc6\"\niran_ipv6 = \"2001:db8::1\"\nport = 443\nlicense = \"dg6-tok\"\n",
			link:    ShareLink{Kind: "reverse", From: "iran", Tr: "dagger-dc6", Tok: "dg6-tok", Port: "443"},
			addr:    newV6,
			check:   func(t *testing.T, c config.Config) { if c.Dagger.IranIPv6 != "2001:db8::55" { t.Fatalf("got %q", c.Dagger.IranIPv6) } },
		},
		{
			name:    "pahlavi",
			initial: "[pahlavi]\nrole = \"client\"\niran_host = \"203.0.113.1\"\nport = 9000\ntoken = \"ph-tok\"\n",
			link:    ShareLink{Kind: "reverse", From: "iran", Tr: "pahlavi-tcp", Tok: "ph-tok", Port: "9000"},
			addr:    newV4,
			check:   func(t *testing.T, c config.Config) { if c.Pahlavi.IranHost != "198.51.100.55" { t.Fatalf("got %q", c.Pahlavi.IranHost) } },
		},
		{
			name:    "paqet",
			initial: "[paqet]\nside = \"kharej\"\niran_host = \"203.0.113.1\"\nkharej_host = \"192.0.2.9\"\nport = 7000\nkey = \"pq-key\"\n",
			link:    ShareLink{Kind: "direct", From: "iran", Tr: "paqet-kcp", Tok: "pq-key", Port: "7000"},
			addr:    newV4,
			check:   func(t *testing.T, c config.Config) { if c.Paqet.IranHost != "198.51.100.55" { t.Fatalf("got %q", c.Paqet.IranHost) } },
		},
		{
			name:    "pengu",
			initial: "[pengu]\nside = \"kharej\"\nmode = \"ws\"\niran_host = \"203.0.113.1\"\nport = 8080\nkey = \"pg-key\"\n",
			link:    ShareLink{Kind: "reverse", From: "iran", Tr: "pengu-ws", Tok: "pg-key", Port: "8080"},
			addr:    newV4,
			check:   func(t *testing.T, c config.Config) { if c.Pengu.IranHost != "198.51.100.55" { t.Fatalf("got %q", c.Pengu.IranHost) } },
		},
		{
			name:    "udp2raw",
			initial: "[udp2raw]\nside = \"kharej\"\nmethod = \"faketcp\"\niran_host = \"203.0.113.1\"\nkharej_host = \"192.0.2.9\"\ntunnel_port = 4096\ntoken = \"u2r-tok\"\n",
			link:    ShareLink{Kind: "direct", From: "iran", Tr: "udp2raw-faketcp", Tok: "u2r-tok", Port: "4096"},
			addr:    newV4,
			check:   func(t *testing.T, c config.Config) { if c.UDP2Raw.IranHost != "198.51.100.55" { t.Fatalf("got %q", c.UDP2Raw.IranHost) } },
		},
		{
			name:    "ctunnel",
			initial: "[ctunnel]\nside = \"kharej\"\ndirection = \"reverse\"\nmethod = \"ws\"\niran_host = \"203.0.113.1\"\nport = 8443\ntoken = \"ct-tok\"\n",
			link:    ShareLink{Kind: "reverse", From: "iran", Tr: "ctunnel-ws", Tok: "ct-tok", Port: "8443"},
			addr:    newV4,
			check:   func(t *testing.T, c config.Config) { if c.CTunnel.IranHost != "198.51.100.55" { t.Fatalf("got %q", c.CTunnel.IranHost) } },
		},
		{
			name:    "wattunnel",
			initial: "[wattunnel]\nside = \"kharej\"\ndirection = \"reverse\"\nmethod = \"tcp\"\niran_host = \"203.0.113.1\"\nport = 8443\ntoken = \"wt-tok\"\n",
			link:    ShareLink{Kind: "reverse", From: "iran", Tr: "wattunnel-tcp", Tok: "wt-tok", Port: "8443"},
			addr:    newV4,
			check:   func(t *testing.T, c config.Config) { if c.WatTunnel.IranHost != "198.51.100.55" { t.Fatalf("got %q", c.WatTunnel.IranHost) } },
		},
		{
			name:    "eztunnel",
			initial: "[eztunnel]\nside = \"kharej\"\ndirection = \"reverse\"\nmethod = \"tcp\"\niran_host = \"203.0.113.1\"\nport = 8443\ntoken = \"ez-tok\"\n",
			link:    ShareLink{Kind: "reverse", From: "iran", Tr: "eztunnel-tcp", Tok: "ez-tok", Port: "8443"},
			addr:    newV4,
			check:   func(t *testing.T, c config.Config) { if c.EZTunnel.IranHost != "198.51.100.55" { t.Fatalf("got %q", c.EZTunnel.IranHost) } },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, matched, err := configureHelperPeerMove(tc.initial, tc.link, tc.addr)
			if err != nil || !matched {
				t.Fatalf("%s failed: matched=%v err=%v", tc.name, matched, err)
			}
			var got config.Config
			if _, err := toml.Decode(out, &got); err != nil {
				t.Fatal(err)
			}
			tc.check(t, got)
			bad := tc.link
			bad.Tok = "wrong-token"
			if _, ok, _ := configureHelperPeerMove(tc.initial, bad, tc.addr); ok {
				t.Fatalf("%s matched wrong token", tc.name)
			}
		})
	}
}

func TestMovePeerSupportsDirectL3Carriers(t *testing.T) {
	newV4 := netip.MustParseAddr("198.51.100.77")
	ww := "[l3]\nmode = \"listen\"\ncarrier = \"waterwall-packet\"\naddr = \"203.0.113.1\"\nlocal_ip = \"10.20.0.2/30\"\npeer_ip = \"10.20.0.1\"\n"
	out, ok, err := configureDirectL3PeerMove(ww, ShareLink{Kind: "direct", From: "iran", Tr: l3.CarrierWaterWall, LocalIP: "10.20.0.1/30", PeerIP: "10.20.0.2"}, newV4)
	if err != nil || !ok {
		t.Fatalf("waterwall move failed: ok=%v err=%v", ok, err)
	}
	var cfg config.Config
	if _, err := toml.Decode(out, &cfg); err != nil || cfg.L3.Addr != "198.51.100.77" {
		t.Fatalf("waterwall addr=%q err=%v", cfg.L3.Addr, err)
	}

	et := "[l3]\nmode = \"dial\"\ncarrier = \"easytier\"\neasytier_reverse = true\neasytier_network = \"mesh1\"\ntoken = \"et-tok\"\naddr = \"203.0.113.1:11010\"\nlocal_ip = \"10.21.0.2/30\"\npeer_ip = \"10.21.0.1\"\n"
	out, ok, err = configureDirectL3PeerMove(et, ShareLink{Kind: "direct", From: "iran", Tr: l3.CarrierEasyTier, EasyTierReverse: true, EasyTierNetwork: "mesh1", Tok: "et-tok", Port: "11010"}, newV4)
	if err != nil || !ok {
		t.Fatalf("easytier move failed: ok=%v err=%v", ok, err)
	}
	var etCfg config.Config
	if _, err := toml.Decode(out, &etCfg); err != nil || etCfg.L3.Addr != "198.51.100.77:11010" {
		t.Fatalf("easytier addr=%q err=%v", etCfg.L3.Addr, err)
	}

	sp := "[l3]\nmode = \"listen\"\ncarrier = \"spoof\"\naddr = \":9000\"\ntoken = \"sp-tok\"\nspoof_peer_ip = \"203.0.113.1\"\nlocal_ip = \"10.22.0.2/30\"\npeer_ip = \"10.22.0.1\"\n"
	out, ok, err = configureDirectL3PeerMove(sp, ShareLink{Kind: "direct", From: "iran", Tr: l3.CarrierSpoof, Tok: "sp-tok", Port: "9000"}, newV4)
	if err != nil || !ok {
		t.Fatalf("spoof move failed: ok=%v err=%v", ok, err)
	}
	var spCfg config.Config
	if _, err := toml.Decode(out, &spCfg); err != nil || spCfg.L3.SpoofPeerIP != "198.51.100.77" {
		t.Fatalf("spoof peer=%q err=%v", spCfg.L3.SpoofPeerIP, err)
	}
}

func TestMovePeerAvailabilityChecksDirectionAndIdentity(t *testing.T) {
	for _, test := range []struct {
		link ShareLink
		want bool
	}{
		{ShareLink{Kind: "reverse", From: "iran", Tr: "tcp", Tok: "same"}, true},
		{ShareLink{Kind: "reverse", From: "iran", Tr: "tcpmux", Tok: "same", Enc: "chameleon"}, true},
		{ShareLink{Kind: "reverse", From: "iran", Tr: "xdi", Tok: "same"}, true},
		{ShareLink{Kind: "reverse", From: "kharej", Tr: "tcp", Tok: "same"}, false},
		{ShareLink{Kind: "reverse", From: "iran", Tr: "dagger-https", Tok: "same"}, true},
		{ShareLink{Kind: "reverse", From: "iran", Tr: "backhaul-tcpmux", Tok: "same"}, true},
		{ShareLink{Kind: "direct", From: "iran", Tr: "paqet-kcp", Tok: "same"}, true},
		{ShareLink{Kind: "direct", From: "iran", Tr: "ctunnel-tcp", Tok: "same"}, true},
		{ShareLink{Kind: "direct", From: "iran", Tr: "wattunnel-tcp", Tok: "same"}, true},
		{ShareLink{Kind: "direct", From: "iran", Tr: "eztunnel-tcp", Tok: "same"}, true},
		{ShareLink{Kind: "direct", From: "iran", Tr: "udp2raw-faketcp", Tok: "same"}, true},
		{ShareLink{Kind: "direct", From: "iran", Tr: "pck", Tok: "same", Port: "9000"}, true},
		{ShareLink{Kind: "direct", From: "iran", Tr: l3.CarrierWaterWall, LocalIP: "10.10.0.1/30", PeerIP: "10.10.0.2"}, true},
		{ShareLink{Kind: "direct", From: "iran", Tr: l3.CarrierEasyTier, EasyTierNetwork: "m1", Tok: "same"}, true},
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
