package manage

import (
	"reflect"
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/udp2rawcore"
)

func TestUDP2RawSetupLinks(t *testing.T) {
	for _, mode := range udp2rawcore.Options() {
		t.Run(mode.ID, func(t *testing.T) {
			l, r, err := udp2rawEndpoints("udp:0.0.0.0:5222=5555")
			if err != nil || l != "0.0.0.0:5222" || r != "127.0.0.1:5555" {
				t.Fatalf("incorrect forwarding mapping %q %q %v", l, r, err)
			}
			cfg := config.UDP2RawConfig{Side: "iran", Method: strings.TrimPrefix(mode.ID, udp2rawcore.Prefix),
				IranHost: "192.0.2.1", KharejHost: "198.51.100.1", TunnelPort: 32000, Token: strings.Repeat("ab", 32),
				Listen: l, Target: r}
			udp2rawSettings{Cipher: "aes128cfb", BufferKiB: 2048, MTUWarning: 1250, HeartbeatBytes: 24, FixGRO: true}.apply(&cfg)
			raw, err := udp2rawShare("udp2raw-test", cfg)
			if err != nil {
				t.Fatal(err)
			}
			link, err := DecodeShareLink(raw)
			if err != nil || !importedLink(link.Tr) {
				t.Fatal("helper link cannot be decoded", err)
			}
			peer, err := udp2rawPeer(link, cfg.TunnelPort)
			cfg.Side = "kharej"
			if err != nil || !reflect.DeepEqual(peer, cfg) {
				t.Fatal("Setup link lost udp2raw configuration", err)
			}
			for _, c := range ctExtraCases() {
				if c.kind == "direct" && c.udp && c.tr == mode.ID && ctCoreID(c.tr) == "udp2raw" {
					return
				}
			}
			t.Fatal("udp2raw mode is missing from Connection Test")
		})
	}
	for _, invalid := range []string{"53,54", "53=53|54", "53-54", "53="} {
		if _, _, err := udp2rawEndpoints(invalid); err == nil {
			t.Fatalf("accepted invalid forward %q", invalid)
		}
	}
}
