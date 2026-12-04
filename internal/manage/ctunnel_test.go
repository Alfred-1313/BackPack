package manage

import (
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
