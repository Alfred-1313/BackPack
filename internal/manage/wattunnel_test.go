package manage

import (
	"reflect"
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

func TestWatTunnelSetupLink(t *testing.T) {
	for _, direction := range []string{"direct", "reverse"} {
		for _, choice := range wattunnelcore.Options() {
			t.Run(direction+"/"+choice.ID, func(t *testing.T) {
				cfg := config.WatTunnelConfig{
					Side: "iran", Direction: direction, Method: strings.TrimPrefix(choice.ID, wattunnelcore.Prefix),
					IranHost: "192.0.2.10", KharejHost: "198.51.100.20", Port: 8123,
					Token: strings.Repeat("ab", 32), Profile: "turbo",
					Ports: []string{"5000=5001", "5002"},
				}
				want := wattunnelShare("WatTunnel", cfg)
				raw, err := want.Encode()
				if err != nil {
					t.Fatal(err)
				}
				got, err := DecodeShareLink(raw)
				want.V = got.V
				if err != nil || !reflect.DeepEqual(got, want) || !importedLink(got.Tr) {
					t.Fatalf("WatTunnel Setup link did not round trip through the imported engine path (decode error: %v)", err)
				}
				for _, c := range ctExtraCases() {
					if c.kind == direction && c.tr == choice.ID && ctTerminalCore(c.tr) == "WatTunnel" {
						return
					}
				}
				t.Fatal("WatTunnel is missing from Connection Test")
			})
		}
	}
}
