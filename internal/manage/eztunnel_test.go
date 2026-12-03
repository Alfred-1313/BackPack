package manage

import (
	"slices"
	"testing"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/eztunnelcore"
)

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
			if got[direction+"/"+opt.ID] != 1 || ctCoreID(opt.ID) != "eztunnel" {
				t.Errorf("%s %s is missing its EZTunnel test", direction, opt.Label)
			}
		}
	}
}
