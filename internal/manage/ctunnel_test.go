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
			raw, err := ctunnelShare("sample", cfg).Encode()
			if err != nil {
				t.Fatal(err)
			}
			link, err := DecodeShareLink(raw)
			if err != nil || link.Kind != direction || link.Tr != item.ID || link.Profile != cfg.Profile ||
				link.Tok != cfg.Token || link.PeerHost != cfg.KharejHost || link.Port != "22113" {
				t.Fatalf("C-Tunnel setup lost engine settings: %v", err)
			}
			if !importedLink(link.Tr) || ctCoreID(item.ID) != "ctunnel" ||
				!slices.ContainsFunc(ConnTestTransportOptions(direction), func(o ConnTestTransport) bool { return o.ID == item.ID && o.Name == item.Label }) {
				t.Fatalf("%s unavailable in %s setup or Connection Test", item.ID, direction)
			}
		}
	}
}
