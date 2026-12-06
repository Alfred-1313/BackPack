package manage

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

func TestWatTunnelSetupLink(t *testing.T) {
	for _, direction := range []string{"direct", "reverse"} {
		for _, choice := range wattunnelcore.Options() {
			if direction == "reverse" && !choice.Reverse {
				continue
			}
			t.Run(direction+"/"+choice.ID, func(t *testing.T) {
				cfg := config.WatTunnelConfig{
					Side: "iran", Direction: direction, Method: strings.TrimPrefix(choice.ID, wattunnelcore.Prefix),
					IranHost: "192.0.2.10", KharejHost: "198.51.100.20", Port: 8123,
					Token: strings.Repeat("ab", 32), Profile: "turbo",
					Ports: []string{"5000=5001", "5002"},
				}
				if !choice.Port {
					cfg.Port = 0
				}
				cfg.AcceptUDP = true
				cfg.MTU = 1000
				if cfg.Method == "spray" {
					cfg.PortEnd = cfg.Port + 3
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

func TestWatTunnelSharedEditsPreserveIdentity(t *testing.T) {
	for _, option := range wattunnelcore.Options() {
		for _, direction := range []string{"direct", "reverse"} {
			if direction == "reverse" && !option.Reverse {
				continue
			}
			t.Run(direction+"/"+option.ID, func(t *testing.T) {
				port := 0
				if option.Port {
					port = 48123
				}
				raw := fmt.Sprintf("[wattunnel]\nside = 'iran'\ndirection = '%s'\nmethod = '%s'\niran_host = '192.0.2.10'\nkharej_host = '198.51.100.20'\nport = %d\ntoken = '%s'\nprofile = 'aggressive'\nmtu = 1000\nports = ['48080=48081']\n",
					direction, strings.TrimPrefix(option.ID, wattunnelcore.Prefix), port, strings.Repeat("ab", 32))
				patch := map[string]json.RawMessage{"profile": json.RawMessage(`"balance"`), "mtu": json.RawMessage(`960`), "accept_udp": json.RawMessage(`true`)}
				patch["ports"] = json.RawMessage(`"48080=48082"`)
				if option.ID == "wattunnel-spray" {
					patch["port_end"] = json.RawMessage(`48126`)
				}
				_, before, after, shared, err := prepareHelperEdit("wat-edit", raw, patch, false)
				if err != nil {
					t.Fatal(err)
				}
				if after.WatTunnel.Token != before.WatTunnel.Token || after.WatTunnel.MTU != 960 || after.WatTunnel.Profile != "balance" || !after.WatTunnel.AcceptUDP {
					t.Fatal("native edits changed identity or lost performance/UDP settings")
				}
				peer := strings.Replace(raw, "side = 'iran'", "side = 'kharej'", 1)
				_, _, far, _, err := prepareHelperEdit("wat-peer", peer, shared, true)
				if err != nil || far.WatTunnel.MTU != 960 || far.WatTunnel.Profile != "balance" || !far.WatTunnel.AcceptUDP || far.WatTunnel.Token != before.WatTunnel.Token || !reflect.DeepEqual(far.WatTunnel.Ports, after.WatTunnel.Ports) {
					t.Fatalf("remote shared settings did not match: %v", err)
				}
			})
		}
	}
}
