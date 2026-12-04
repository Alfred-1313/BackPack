package manage

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/ctunnelcore"
)

func TestCTunnelSetupCarriesTheOriginalEngineSettings(t *testing.T) {
	for _, item := range ctunnelcore.Options() {
		for _, direction := range []string{"direct", "reverse"} {
			cfg := config.CTunnelConfig{Side: "iran", Direction: direction, Method: strings.TrimPrefix(item.ID, ctunnelcore.Prefix),
				IranHost: "192.0.2.1", KharejHost: "198.51.100.1", Port: 22113, Profile: "hyper", Token: strings.Repeat("d", 64),
				Ports: []string{"443=8443"}}
			if strings.HasPrefix(cfg.Method, "ws") {
				cfg.SNI = "tunnel.example"
			}
			raw, err := ctunnelShare("sample", cfg).Encode()
			if err != nil {
				t.Fatal(err)
			}
			link, err := DecodeShareLink(raw)
			if err != nil || link.Kind != direction || link.Tr != item.ID || link.Profile != cfg.Profile ||
				link.Tok != cfg.Token || link.SNI != cfg.SNI || link.PeerHost != cfg.KharejHost || link.Port != "22113" {
				t.Fatalf("C-Tunnel setup lost engine settings: %v", err)
			}
			if !importedLink(link.Tr) || ctCoreID(item.ID) != "ctunnel" ||
				!slices.ContainsFunc(ConnTestTransportOptions(direction), func(o ConnTestTransport) bool { return o.ID == item.ID && o.Name == item.Label }) {
				t.Fatalf("%s unavailable in %s setup or Connection Test", item.ID, direction)
			}
		}
	}
}

func TestCTunnelMTProxyForwardPreservesEngineConfig(t *testing.T) {
	original := "[ctunnel]\nside=\"iran\"\ndirection=\"reverse\"\nmethod=\"tcp\"\niran_host=\"192.0.2.1\"\nport=22000\nprofile=\"turbo\"\ntoken=\"" + strings.Repeat("a", 64) + "\"\nports=[\"22001=22002\"]\n"
	tunnel := Tunnel{Role: "server"}
	added, err := mtProxyForwardBody([]byte(original), tunnel, "22003=22004", false)
	if err != nil || !strings.Contains(added, "22003=22004") || !strings.Contains(added, "22001=22002") {
		t.Fatalf("add C-Tunnel forward: %v", err)
	}
	removed, err := mtProxyForwardBody([]byte(added), tunnel, "22003=22004", true)
	if err != nil || strings.Contains(removed, "22003=22004") || !strings.Contains(removed, "22001=22002") {
		t.Fatalf("remove C-Tunnel forward: %v", err)
	}
}

func TestCTunnelProfileEditPreservesTheRunningTunnel(t *testing.T) {
	for _, direction := range []string{"direct", "reverse"} {
		t.Run(direction, func(t *testing.T) {
			base := "[ctunnel]\ndirection=\"" + direction + "\"\nmethod=\"wss\"\nport=22000\n" +
				"iran_host=\"192.0.2.1\"\nkharej_host=\"198.51.100.1\"\nprofile=\"turbo\"\nsni=\"tunnel.example\"\n" +
				"token=\"" + strings.Repeat("a", 64) + "\"\n"
			patch := map[string]json.RawMessage{"profile": json.RawMessage(`"hyper"`)}
			_, before, after, shared, err := prepareHelperEdit("ct-profile", base+"side=\"iran\"\nports=[\"22001=22002\"]\n", patch, false)
			if err != nil {
				t.Fatal(err)
			}
			want := before.CTunnel
			want.Profile = "hyper"
			if !reflect.DeepEqual(after.CTunnel, want) || !reflect.DeepEqual(shared, patch) {
				t.Fatal("the edit must only change and share the profile")
			}
			_, peerBefore, peerAfter, _, err := prepareHelperEdit("ct-peer", base+"side=\"kharej\"\n", shared, true)
			if err != nil {
				t.Fatal(err)
			}
			want = peerBefore.CTunnel
			want.Profile = "hyper"
			if !reflect.DeepEqual(peerAfter.CTunnel, want) {
				t.Fatal("the peer edit must preserve the existing peer configuration")
			}
			for _, current := range []config.Config{after, peerAfter} {
				body, err := ctunnelcore.Build("ct-profile", current.CTunnel)
				if err != nil || !strings.Contains(body, `PROFILE="hyper"`) {
					t.Fatalf("the core configuration lacks the new profile: %v", err)
				}
			}
		})
	}
}
