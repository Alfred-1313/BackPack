package manage

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/eztunnelcore"
)

func TestEZTunnelOptionsAndForwardEditsReachBothEnds(t *testing.T) {
	key, _ := eztunnelcore.GenerateKey()
	c := config.EZTunnelConfig{Side: "iran", Direction: "reverse", Method: "xhttps",
		IranHost: "192.0.2.1", KharejHost: "192.0.2.2", Port: 8443, Token: key,
		Profile: "turbo", Ports: []string{"5000=6000"}, AcceptUDP: true,
		Settings: config.EZTunnelSettings{HTTPPath: "/custom", HTTPHost: "qa.example", XHTTPMode: "packet-up"}}
	raw, err := eztunnelShare("ez", c).Encode()
	if err != nil {
		t.Fatal(err)
	}
	link, err := DecodeShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := decodeEZTunnelSettings(link.EZTunnelOptions)
	if err != nil || settings != c.Settings || link.Tr != "eztunnel-xhttps" {
		t.Fatal("native settings lost in Setup", err)
	}
	var body strings.Builder
	if err := toml.NewEncoder(&body).Encode(struct {
		EZTunnel config.EZTunnelConfig `toml:"eztunnel"`
	}{c}); err != nil {
		t.Fatal(err)
	}
	changes := map[string]json.RawMessage{"ports": json.RawMessage(`"5000=6000,5001=6001"`), "settings.http_path": json.RawMessage(`"/changed"`), "settings.xhttp_mode": json.RawMessage(`""`)}
	_, _, near, shared, err := prepareHelperEdit("ez", body.String(), changes, false)
	if err != nil {
		t.Fatal(err)
	}
	c.Side = "kharej"
	body.Reset()
	if err := toml.NewEncoder(&body).Encode(struct {
		EZTunnel config.EZTunnelConfig `toml:"eztunnel"`
	}{c}); err != nil {
		t.Fatal(err)
	}
	_, _, far, _, err := prepareHelperEdit("ez", body.String(), shared, true)
	if err != nil || !reflect.DeepEqual(near.EZTunnel.Ports, far.EZTunnel.Ports) || far.EZTunnel.Settings.HTTPPath != "/changed" || far.EZTunnel.Settings.XHTTPMode != "" || far.EZTunnel.Token != key {
		t.Fatal("peer edit lost destinations, path or key", err)
	}
	for _, invalid := range []string{`{"unknown":true}`, `{} {}`, strings.Repeat(" ", 2049)} {
		if _, err := decodeEZTunnelSettings(invalid); err == nil {
			t.Fatal("accepted invalid Setup settings")
		}
	}
}

func TestEZTunnelShareCarriesParallaxSettings(t *testing.T) {
	key, err := eztunnelcore.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	c := config.EZTunnelConfig{Side: "iran", Direction: "direct", Method: "packet",
		IranHost: "192.0.2.1", KharejHost: "192.0.2.2", Port: 8443, Token: key,
		Profile: "aggressive", Lanes: 4, Ports: []string{"443=6443", "udp:4400=6400"}, AcceptUDP: true}
	raw, err := eztunnelShare("parallax", c).Encode()
	if err != nil {
		t.Fatal(err)
	}
	link, err := DecodeShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !importedLink(link.Tr) || link.Tr != "eztunnel-parallax-packet" || link.Host != c.IranHost ||
		link.PeerHost != c.KharejHost || link.TunnelLanes != c.Lanes || link.Tok != c.Token ||
		link.Profile != c.Profile || !link.AcceptUDP || !slices.Equal(parsePorts(link.Ports), c.Ports) {
		t.Fatal("the setup link did not retain the EZTunnel peer settings")
	}
}

func TestEZTunnelConnectionTestCases(t *testing.T) {
	got := make(map[string]int)
	for _, c := range ctExtraCases() {
		if ezTunnelMode(c.tr) {
			got[c.kind+"/"+c.tr]++
		}
	}
	for _, direction := range []string{"direct", "reverse"} {
		for _, opt := range eztunnelcore.Options() {
			if direction == "reverse" && !opt.Reverse {
				continue
			}
			if got[direction+"/"+opt.ID] != 1 || ctCoreID(opt.ID) != "eztunnel" {
				t.Errorf("%s %s is missing its EZTunnel test", direction, opt.Label)
			}
		}
	}
}
