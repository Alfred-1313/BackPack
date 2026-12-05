package pengutunnel

import (
	"encoding/base64"
	"slices"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
)

func TestTUNForwardsUseTheConfiguredExitAddress(t *testing.T) {
	for _, mode := range Options() {
		if !mode.TUN {
			continue
		}
		t.Run(mode.ID, func(t *testing.T) {
			c := config.PenguConfig{Mode: mode.ID, Direction: "direct", Side: "iran",
				Family: "ipv4", IranHost: "192.0.2.1", KharejHost: "198.51.100.2",
				Port: 4096, IranTunnel: "198.19.135.253/30", KharejTunnel: "198.19.135.254/30",
				Key: base64.StdEncoding.EncodeToString(make([]byte, 32)), HealthPort: 8090,
				Pool: 1, MTU: 1320, Preset: "turbo", Cipher: "aes-256-gcm",
				Ports: []string{"8080=45999", "8443", "udp/1000-1002=2000-2002"}}
			if mode.IPX {
				c.Port = 0
			}
			if mode.Dualway {
				c.IranPort = 4097
			}
			before := slices.Clone(c.Ports)
			body, err := Build("forward-test", c, "eth0", "")
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Forward struct{ Ports []string }
			}
			if _, err := toml.Decode(string(body), &doc); err != nil {
				t.Fatal(err)
			}
			want := []string{"8080=198.19.135.254:45999", "8443=198.19.135.254:8443", "udp/1000-1002=198.19.135.254:2000-2002"}
			if !slices.Equal(doc.Forward.Ports, want) || !slices.Equal(c.Ports, before) {
				t.Fatalf("incorrect TUN forwarding or mutated saved settings: %v; saved %v", doc.Forward.Ports, c.Ports)
			}
		})
	}
}
