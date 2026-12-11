package manage

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/enginectl"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/matrix"
)

func TestKharejSwitchRetainsRoutedSettings(t *testing.T) {
	const raw = "[l3]\nmode='dial'\ncarrier='gre'\naddr='192.0.2.1'\ngre_key=1234\nlocal_ip='10.10.0.1/30'\npeer_ip='10.10.0.2'\nmtu=1350\nports=['443=8443']\naccept_udp=true\n# operator comment\n"
	var cfg config.Config
	if _, err := toml.Decode(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	out, err := kharejSwitchConfig([]byte(raw), cfg, "192.0.2.2")
	if err != nil {
		t.Fatal(err)
	}
	var next config.Config
	if _, err := toml.Decode(out, &next); err != nil {
		t.Fatal(err)
	}
	if next.L3.Addr != "192.0.2.2" || next.L3.GREKey != cfg.L3.GREKey ||
		next.L3.PeerIP != cfg.L3.PeerIP || next.L3.MTU != 1350 ||
		len(next.L3.Ports) != 1 || next.L3.Ports[0] != "443=8443" ||
		!next.L3.AcceptUDP || !strings.Contains(out, "# operator comment") {
		t.Fatalf("the switch changed tunnel settings: %s", out)
	}
	if _, err := kharejSwitchConfig([]byte(raw), cfg, "2001:db8::2"); err == nil {
		t.Fatal("wanted a refusal for the wrong endpoint family")
	}
	status := enginectl.Status{Connected: true, Transport: "l3-gre", Peer: "192.0.2.1"}
	if verifiedKharej(status, next, next.L3.Addr) {
		t.Fatal("the old endpoint satisfied verification")
	}
	status.Peer = next.L3.Addr
	if !verifiedKharej(status, next, next.L3.Addr) {
		t.Fatal("the new, connected endpoint did not verify")
	}
	status.Connected = false
	if verifiedKharej(status, next, next.L3.Addr) {
		t.Fatal("a configured destination without a live connection verified")
	}
}

func TestKharejSwitchRotatesReverseCredentials(t *testing.T) {
	const raw = "[server]\ntransport='tcp'\nbind_addr='127.0.0.1:9988'\ntoken='old tunnel token'\nports=['443=8443']\n[server.gost]\nlisten=':443'\nusername='user'\npassword='old helper password'\n"
	var cfg config.Config
	if _, err := toml.Decode(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	out, err := kharejSwitchConfig([]byte(raw), cfg, "192.0.2.2")
	if err != nil {
		t.Fatal(err)
	}
	var next config.Config
	if _, err := toml.Decode(out, &next); err != nil {
		t.Fatal(err)
	}
	if next.Server.Token == cfg.Server.Token || len(next.Server.Token) != 64 ||
		next.Server.Gost.Password == cfg.Server.Gost.Password || len(next.Server.Gost.Password) != 64 ||
		next.Server.Gost.Username != "user" || next.Server.Gost.Listen != ":443" ||
		next.Server.BindAddr != cfg.Server.BindAddr || strings.Join(next.Server.Ports, "") != "443=8443" {
		t.Fatal("reverse credential rotation changed other settings")
	}
}

func TestKharejSwitchDoesNotActivateEmptyHelperTables(t *testing.T) {
	old := config.Config{Server: config.ServerConfig{BindAddr: ":45001", Transport: config.TCP,
		Token: strings.Repeat("a", 64), Ports: []string{"443=8443"}}}
	var raw bytes.Buffer
	if err := toml.NewEncoder(&raw).Encode(old); err != nil {
		t.Fatal(err)
	}
	body, err := kharejSwitchConfig(raw.Bytes(), old, "192.0.2.3")
	if err != nil {
		t.Fatal(err)
	}
	var next config.Config
	if _, err := toml.Decode(body, &next); err != nil {
		t.Fatal(err)
	}
	if next.Server.HasManagedHelper() || next.Server.Token == old.Server.Token {
		t.Fatal("an unused helper table became active while replacing a TCP peer")
	}
	rawLink, err := shareLinkOf("tcp-qa", "192.0.2.1", next)
	if err != nil {
		t.Fatal(err)
	}
	link, err := DecodeShareLink(rawLink)
	if err != nil || link.Tr != "tcp" {
		t.Fatal("a TCP Setup changed to a managed HTTPS helper")
	}
}

func TestKharejSetupDoesNotPrepareWithUnrelatedConfirmation(t *testing.T) {
	setup, err := (ShareLink{
		From: "iran", Kind: "direct", Tr: "gre", Name: "qa-move", Host: "192.0.2.1",
		LocalIP: "10.10.0.1/30", PeerIP: "10.10.0.2", GREKey: 1234,
	}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	result := peerJoinResult{Driver: kharejPeerDriver, Token: setup, setupHost: "192.0.2.1", Confirmation: "invalid"}
	if _, err := applyPeerJoinResult(result, LinkApplyOptions{}); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("an invalid confirmation was not refused: %v", err)
	}
}

func TestKharejSwitchValidatesHelperSettings(t *testing.T) {
	oldHex := strings.Repeat("a", 64)
	oldEZ, err := eztunnelcore.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range []struct {
		table, method, key string
	}{
		{"ctunnel", "udpmux", oldHex},
		{"wattunnel", "tcp", oldHex},
		{"eztunnel", "tcp", oldEZ},
	} {
		for _, direction := range []string{"direct", "reverse"} {
			t.Run(spec.table+"/"+direction, func(t *testing.T) {
				raw := fmt.Sprintf("[%s]\nside='iran'\ndirection=%q\nmethod=%q\niran_host='192.0.2.1'\nkharej_host='192.0.2.2'\nport=45001\ntoken=%q\nports=['443=8443']\nprofile='turbo'\n", spec.table, direction, spec.method, spec.key)
				var cfg config.Config
				if _, err := toml.Decode(raw, &cfg); err != nil {
					t.Fatal(err)
				}
				updated, err := kharejSwitchConfig([]byte(raw), cfg, "192.0.2.3")
				if err != nil {
					t.Fatal(err)
				}
				var next config.Config
				if _, err := toml.Decode(updated, &next); err != nil {
					t.Fatal(err)
				}
				link, err := shareLinkOf("kharej-test", "192.0.2.1", next)
				if err != nil {
					t.Fatal(err)
				}
				setup, err := DecodeShareLink(link)
				if err != nil {
					t.Fatal(err)
				}
				if setup.Tok == spec.key || setup.PeerHost != "192.0.2.3" ||
					setup.Port != "45001" || setup.Host != "192.0.2.1" ||
					setup.Kind != direction || next.KharejSetupPeer != setup.PeerHost {
					t.Fatal("the helper's Setup command did not carry the new peer and credential")
				}
			})
		}
	}
}

// An imported tunnel can predate keyed GRE. Setup must configure the same
// private link on Kharej and must leave the old unkeyed traffic behind.
func TestKharejSwitchUpgradesUnkeyedGRE(t *testing.T) {
	const raw = "[l3]\nmode='dial'\ncarrier='gre'\naddr='192.0.2.1'\nlocal_ip='10.10.0.1/30'\npeer_ip='10.10.0.2'\n"
	var old, next config.Config
	if _, err := toml.Decode(raw, &old); err != nil {
		t.Fatal(err)
	}
	out, err := kharejSwitchConfig([]byte(raw), old, "192.0.2.2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := toml.Decode(out, &next); err != nil {
		t.Fatal(err)
	}
	setup, err := shareLinkOf("kharej-test", "192.0.2.3", next)
	if err != nil {
		t.Fatal(err)
	}
	link, err := DecodeShareLink(setup)
	if err != nil {
		t.Fatal(err)
	}
	if next.L3.GREKey == 0 || link.GREKey != next.L3.GREKey ||
		link.LocalIP != old.L3.LocalIP || link.PeerIP != old.L3.PeerIP {
		t.Fatal("Setup must send the new key and keep the existing private link addresses")
	}
}

func TestKharejMatrixSetupSelectsOneNode(t *testing.T) {
	first := config.MatrixHost{Name: "node-a", Address: "192.0.2.2", IP: "10.0.0.2"}
	second := config.MatrixHost{Name: "node-b", Address: first.Address, IP: "10.0.0.3"}
	peers := []config.MatrixHost{first, second}
	if _, _, err := findMatrixKharej(peers, ""); err == nil {
		t.Fatal("selecting a node is required when more than one is present")
	}
	if p, i, err := findMatrixKharej(peers, second.Name); err != nil || i != 1 || p != second {
		t.Fatal("an address shared by two nodes must not determine which node is replaced")
	}
	if _, _, err := findMatrixKharej(peers, "missing"); err == nil {
		t.Fatal("Setup must refuse a request to replace a node that is absent")
	}
}

func TestKharejMatrixRepeatCanOnlyReplaceItsMatchingNode(t *testing.T) {
	for _, direction := range []string{matrix.Direct, matrix.Reverse} {
		local := "node_1"
		if direction == matrix.Direct {
			local = matrix.Main
		}
		old := config.MatrixConfig{Direction: direction, Subnet: "10.230.41.0/24",
			Local: config.MatrixHost{Name: local, Address: "192.0.2.3", IP: "10.230.41.2", Port: 45001, Key: "previous"},
			Peers: []config.MatrixHost{{Name: "iran", Address: "192.0.2.1", Key: "iran-key"}}}
		next := old
		next.Local.Key = "new-key"
		next.PrivateKey = "new-private"
		if !sameMatrixKharejIdentity(old, next) {
			t.Fatal("the same node must accept its new authenticated key")
		}
		changed := next
		changed.Local.Name = "unrelated"
		if sameMatrixKharejIdentity(old, changed) {
			t.Fatal("a different node was accepted")
		}
		changed = next
		changed.Peers = []config.MatrixHost{{Name: "iran", Address: "192.0.2.8", Key: "other-key"}}
		if sameMatrixKharejIdentity(old, changed) {
			t.Fatal("a different Iran identity was accepted")
		}
		changed = old
		changed.Ports = []string{"443"}
		if sameMatrixKharejIdentity(changed, next) {
			t.Fatal("a local forwarding configuration would be overwritten")
		}
	}
}

func TestKharejSetupCarriesTheStreamHealthPort(t *testing.T) {
	for _, raw := range []string{
		"[dagger]\nrole='server'\nflavor='tcp'\nfree=true\niran_ip='192.0.2.1'\nport=45001\nlicense='previous key'\nports='443=8443'\n",
		"[backhaul]\nrole='server'\nmode='tcp'\niran_host='192.0.2.1'\nport=45001\ntoken='previous key'\nports=['443=8443']\n",
	} {
		var old, next config.Config
		if _, err := toml.Decode(raw, &old); err != nil {
			t.Fatal(err)
		}
		updated, err := kharejSwitchConfig([]byte(raw), old, "192.0.2.3")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := toml.Decode(updated, &next); err != nil {
			t.Fatal(err)
		}
		encoded, err := shareLinkOf("kharej-test", "192.0.2.1", next)
		if err != nil {
			t.Fatal(err)
		}
		link, err := DecodeShareLink(encoded)
		if err != nil {
			t.Fatal(err)
		}
		if link.SetupProbePort == 0 || link.HealthPort != 0 || link.Tok == "previous key" ||
			link.Port != "45001" || next.KharejSetupPeer != "192.0.2.3" {
			t.Fatal("the compact Setup link must preserve the separate private probe port and new key")
		}
	}
}

func TestKharejLicensedDaggerKeepsLicenseAndReplacesPeer(t *testing.T) {
	for _, transport := range daggerconnect.Options() {
		if transport.Value == "tun" {
			continue
		}
		t.Run(transport.Value, func(t *testing.T) {
			old := config.Config{Dagger: config.DaggerConfig{
				Role: "server", Flavor: transport.Value, IranIP: "192.0.2.1",
				IranIPv6: "2001:db8::1", Port: 45001, License: "issued-license",
				Ports: "443=8443", HTTPHost: "example.com", HTTPPath: "/tunnel",
				CertFile: "/local/cert.pem", KeyFile: "/local/key.pem",
				ConnectionPool: 6,
			}}
			var raw bytes.Buffer
			if err := toml.NewEncoder(&raw).Encode(old); err != nil {
				t.Fatal(err)
			}
			addr := "192.0.2.3"
			if transport.Value == "dc6" {
				addr = "2001:db8::3"
			}
			body, err := kharejSwitchConfig(raw.Bytes(), old, addr)
			if err != nil {
				t.Fatal(err)
			}
			var next config.Config
			if _, err := toml.Decode(body, &next); err != nil {
				t.Fatal(err)
			}
			link, err := shareLinkOf("kharej-test", old.Dagger.IranIP, next)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := DecodeShareLink(link)
			if err != nil {
				t.Fatal(err)
			}
			if next.Dagger.License != old.Dagger.License || next.Dagger.KharejIP != addr ||
				next.Dagger.SetupProbePort == 0 || len(next.Dagger.SetupProbeKey) != 64 ||
				decoded.SetupProbeKey != next.Dagger.SetupProbeKey ||
				decoded.SetupProbePort != uint32(next.Dagger.SetupProbePort) ||
				next.Dagger.Ports != old.Dagger.Ports || next.Dagger.HTTPPath != old.Dagger.HTTPPath {
				t.Fatal("Dagger Setup lost the license, new peer, health identity or forwarding options")
			}
		})
	}
}

func TestKharejSpoofReplacesRouteAndRevokesTheOldKey(t *testing.T) {
	const raw = "[l3]\nmode='dial'\ncarrier='spoof'\naddr='192.0.2.2:45001'\ntoken='oldkey-012345678901234567890123456789'\nlocal_ip='10.230.0.1/30'\npeer_ip='10.230.0.2'\nmtu=1300\nspoof_profile='udp'\nspoof_peer_ip='192.0.2.2'\nspoof_src_ip='198.51.100.71'\nspoof_peer_src_ip='198.51.100.72'\nports=['443=8443']\naccept_udp=true\n"
	var old, next config.Config
	if _, err := toml.Decode(raw, &old); err != nil {
		t.Fatal(err)
	}
	body, err := kharejSwitchConfig([]byte(raw), old, "192.0.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := toml.Decode(body, &next); err != nil {
		t.Fatal(err)
	}
	if next.L3.Addr != "192.0.2.3:45001" || next.L3.SpoofPeerIP != "192.0.2.3" ||
		next.L3.Token == old.L3.Token || next.L3.MTU != old.L3.MTU || !next.L3.AcceptUDP ||
		next.L3.SpoofSrcIP != old.L3.SpoofSrcIP || next.L3.SpoofPeerSrcIP != old.L3.SpoofPeerSrcIP {
		t.Fatal("Spoof Setup must replace its real route and key and preserve its configured wire settings")
	}
	link, err := shareLinkOf("kharej-test", "192.0.2.1", next)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeShareLink(link)
	if err != nil {
		t.Fatal(err)
	}
	form := MirrorForPeer(decoded)
	if form.SpoofPeerIP != "192.0.2.1" || form.Spoof == nil ||
		form.Spoof.SrcIPs != "198.51.100.72" || form.Spoof.PeerSrcIP != "198.51.100.71" {
		t.Fatal("the new Kharej must receive both paired source settings")
	}
}
