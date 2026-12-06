package manage

import (
	"context"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/pengutunnel"
)

func penguPendingFixture(mode pengutunnel.Mode, family string) PenguForm {
	f := PenguForm{Name: "pengu-auto-" + mode.ID, Transport: mode.ID, Direction: "direct", Family: family,
		IranHost: "192.0.2.41", Ports: "8443=443,udp:51820", HealthPort: 26880,
		Preset: "aggressive", Workers: 2, Cipher: "chacha20-poly1305"}
	if family == "ipv6" {
		f.IranHost = "2001:db8::41"
	}
	if !mode.IPX {
		f.Port = 26881
	}
	if mode.Dualway {
		f.IranPort = 26882
	}
	if mode.TUN {
		f.IranTunnel, f.KharejTunnel, f.MTU = "10.202.31.1/30", "10.202.31.2/30", 1320
	}
	if mode.ID == "tcpfwd" {
		f.Header, f.Window = "PGprotocol-NUM2", 16
	}
	if mode.ID == "xhttp" || mode.ID == "xhttps" || mode.ID == "ws" || mode.ID == "wss" {
		f.HTTPPath = "/setup/auto"
	}
	if mode.ID == "tls" || mode.ID == "xhttps" || mode.ID == "wss" {
		f.TLSName = "tunnel.example.net"
	}
	return f
}

func TestPenguAutomaticPeerPreservesEveryModeAndSharedSetting(t *testing.T) {
	for _, mode := range pengutunnel.Options() {
		for _, family := range []string{"ipv4", "ipv6"} {
			t.Run(mode.ID+"/"+family, func(t *testing.T) {
				f := penguPendingFixture(mode, family)
				pending, err := penguSetupConfig(f)
				if mode.IPX && family == "ipv6" {
					if err == nil {
						t.Fatal("an IPv6-only IPX setup must be rejected before issuing a command")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if pending.KharejHost != "" {
					t.Fatal("a preview address escaped into the pending settings")
				}
				peer := "198.51.100.42"
				if family == "ipv6" {
					peer = "2001:db8::42"
				}
				paired, err := pairPenguSetup(pending, peer)
				if err != nil {
					t.Fatal(err)
				}
				want := pending
				want.KharejHost = peer
				if !reflect.DeepEqual(paired, want) {
					t.Fatal("learning the peer changed another saved setting")
				}
				link, err := penguShare(f.Name, paired).Encode()
				if err != nil {
					t.Fatal(err)
				}
				decoded, err := DecodeShareLink(link)
				if err != nil {
					t.Fatal(err)
				}
				kharej := penguPeer(decoded, mode.ID, f.Port)
				want.Side, want.Ports = "kharej", nil
				if !reflect.DeepEqual(kharej, want) {
					t.Fatal("the generated peer link lost a shared setting or public address")
				}
				for _, c := range []config.PenguConfig{paired, kharej} {
					if _, err := pengutunnel.Build(f.Name, c, "eth0", "test-local-license"); err != nil {
						t.Fatalf("%s engine configuration: %v", c.Side, err)
					}
				}
			})
		}
	}
}

func TestPenguPendingSetupLearnsTheAuthenticatedSourceForEveryMode(t *testing.T) {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	var host string
	for _, value := range addresses {
		address, err := netip.ParsePrefix(value.String())
		if err == nil && address.Addr().Is4() && address.Addr().IsGlobalUnicast() {
			host = address.Addr().String()
			break
		}
	}
	if host == "" {
		t.Skip("requires a local unicast IPv4 address accepted by PenguTunnel")
	}
	for _, mode := range pengutunnel.Options() {
		t.Run(mode.ID, func(t *testing.T) {
			f := penguPendingFixture(mode, "ipv4")
			pending, err := penguSetupConfig(f)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan struct{})
			var calls atomic.Int32
			info, err := startPeerJoin(describePeerSetup(ctx, pengutunnel.Prefix+mode.ID, f.Ports, pending.Preset),
				host, f.Name, "direct", func(_ context.Context, _, peer string) (peerJoinResult, error) {
					calls.Add(1)
					paired, err := pairPenguSetup(pending, peer)
					if err != nil {
						return peerJoinResult{}, err
					}
					link, err := penguShare(f.Name, paired).Encode()
					return peerJoinResult{Link: link}, err
				}, func() { close(done) })
			if err != nil {
				t.Fatal(err)
			}
			rows := PendingPeerSetups()
			if len(rows) != 1 || rows[0].Name != f.Name || rows[0].Transport != pengutunnel.Prefix+mode.ID ||
				rows[0].Ports != f.Ports || !info.Pending {
				t.Fatalf("the pending tunnel card is incomplete: %+v", rows)
			}
			command := FindSetupLink(info.Apply)
			first, err := fetchPeerJoin(command)
			if err != nil {
				t.Fatal(err)
			}
			link, err := DecodeShareLink(first.Link)
			if err != nil || link.PeerHost != host || link.Host != f.IranHost {
				t.Fatal("Setup did not bind the observed peer to the intended Iran server")
			}
			retry, err := fetchPeerJoin(command)
			if err != nil || retry.Link != first.Link || calls.Load() != 1 {
				t.Fatal("retrying a lost response must reuse the prepared settings")
			}
			if len(PendingPeerSetups()) != 0 {
				t.Fatal("completed setup left a duplicate waiting card")
			}
			cancel()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("the pending listener survived cancellation")
			}
			if _, err := fetchPeerJoin(command); err == nil {
				t.Fatal("the cancelled command still accepted a connection")
			}
		})
	}
}

func TestPenguAutomaticPeerRejectsUnusableOrWrongFamilySources(t *testing.T) {
	mode, _ := pengutunnel.Find("tcpfwd")
	c, err := penguSetupConfig(penguPendingFixture(mode, "ipv4"))
	if err != nil {
		t.Fatal(err)
	}
	for _, peer := range []string{"", "kharej.example.net", "0.0.0.0", "224.0.0.1", "169.254.1.1", "2001:db8::2", "fe80::1%eth0"} {
		if _, err := pairPenguSetup(c, peer); err == nil {
			t.Errorf("accepted %q for the IPv4 Setup", peer)
		}
	}
	f := penguPendingFixture(mode, "ipv6")
	v6, err := penguSetupConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pairPenguSetup(v6, "198.51.100.42"); err == nil {
		t.Fatal("accepted an IPv4 source for the IPv6 Setup")
	}
}

func TestPenguPendingValidationKeepsEngineErrorsAndExplicitOverrides(t *testing.T) {
	mode, _ := pengutunnel.Find("tcpfwd")
	f := penguPendingFixture(mode, "ipv4")
	for _, change := range []func(*PenguForm){
		func(f *PenguForm) { f.Transport = "unknown" },
		func(f *PenguForm) { f.Port = 0 },
		func(f *PenguForm) { f.Secret = "invalid-key" },
		func(f *PenguForm) { f.Workers = -1 },
		func(f *PenguForm) { f.KharejHost = "not an address" },
	} {
		invalid := f
		change(&invalid)
		if _, err := penguSetupConfig(invalid); err == nil {
			t.Fatal("pending Setup concealed an invalid engine setting")
		}
	}
	f.KharejHost = "198.51.100.87"
	c, err := penguSetupConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	paired, err := pairPenguSetup(c, "198.51.100.42")
	if err != nil || paired.KharejHost != f.KharejHost {
		t.Fatal("an explicit advanced endpoint override was not preserved")
	}
	for _, mode := range pengutunnel.Options() {
		if mode.IPX || mode.Dualway {
			continue
		}
		reverse := penguPendingFixture(mode, "ipv4")
		reverse.Direction = "reverse"
		c, err := penguSetupConfig(reverse)
		if err != nil || c.KharejHost != "" || !strings.EqualFold(c.Direction, "reverse") {
			t.Fatalf("Reverse %s acquired a new address requirement: %v", mode.ID, err)
		}
	}
}
