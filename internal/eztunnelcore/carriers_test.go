package eztunnelcore

import (
	"encoding/json"
	"github.com/backpack/backpack/config"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllNativeCarriers(t *testing.T) {
	key, _ := GenerateKey()
	seen := map[string]bool{}
	for _, o := range Options() {
		if seen[o.ID] || o.ID != IDFor(o.Method) || Method(o.ID) != o.Method {
			t.Fatal("ambiguous native carrier", o)
		}
		seen[o.ID] = true
		for _, direction := range []string{"direct", "reverse"} {
			if direction == "reverse" && !o.Reverse {
				continue
			}
			for _, side := range []string{"iran", "kharej"} {
				t.Run(o.Method+"/"+direction+"/"+side, func(t *testing.T) {
					c := config.EZTunnelConfig{Side: side, Direction: direction, Method: o.Method, IranHost: "192.0.2.1", KharejHost: "192.0.2.2", Port: 28443, Token: key, Profile: "turbo", Ports: []string{"18443=19443"}, AcceptUDP: true}
					if o.Method == "tcp6" {
						c.IranHost = "2001:db8::1"
						c.KharejHost = "2001:db8::2"
					}
					if o.Method == "mirage" {
						c.Settings = config.EZTunnelSettings{MirageIran: "198.51.100.1", MirageKharej: "198.51.100.2", MirageAcknowledged: true}
					}
					if o.Method == "kcp" || o.Method == "fec-udp" || o.Method == "packet" || o.Method == "game" || o.Method == "fec-raw" || o.Method == "fec-raw-gaming" {
						c.Settings.MTU = 1000
						c.Settings.Window = 128
					}
					b, e := Build(c)
					if e != nil {
						t.Fatal(e)
					}
					var n map[string]any
					if json.Unmarshal(b, &n) != nil {
						t.Fatal("invalid native JSON")
					}
					if o.Raw && n["server_dials"] != false {
						t.Fatal("raw engine cannot reverse-dial")
					}
					if binary := os.Getenv("BP_EZTUNNEL_TEST_BINARY"); binary != "" {
						f := filepath.Join(t.TempDir(), "native.json")
						os.WriteFile(f, b, 0600)
						out, err := exec.Command(binary, "--check", "--config", f).CombinedOutput()
						if err != nil {
							t.Fatalf("native config refused: %v %s", err, out)
						}
					}
				})
			}
		}
	}
	if len(seen) != 17 {
		t.Fatal("incomplete native catalogue", len(seen))
	}
}
func TestCarrierSettingsRejectInvalidCombinations(t *testing.T) {
	key, _ := GenerateKey()
	base := config.EZTunnelConfig{Side: "iran", Direction: "direct", Method: "tcp", IranHost: "192.0.2.1", KharejHost: "192.0.2.2", Port: 28443, Token: key, Profile: "turbo", Ports: []string{"18443=19443"}}
	for _, mutate := range []func(*config.EZTunnelConfig){
		func(c *config.EZTunnelConfig) { c.Method = "mirage" },
		func(c *config.EZTunnelConfig) { c.Method = "tun"; c.Direction = "reverse" },
		func(c *config.EZTunnelConfig) { c.Method = "fec-raw"; c.Settings.RawProfile = "other" },
		func(c *config.EZTunnelConfig) { c.Settings.HTTPPath = "/hidden" },
		func(c *config.EZTunnelConfig) { c.Method = "http"; c.Settings.HTTPPath = "/x\r\nHeader:x" },
		func(c *config.EZTunnelConfig) { c.Method = "kcp"; c.Settings.Window = 10 },
		func(c *config.EZTunnelConfig) { c.Method = "tcp6" },
		func(c *config.EZTunnelConfig) { c.Method = "game"; c.Settings.GamePort = c.Port },
		func(c *config.EZTunnelConfig) { c.Method = "game"; c.Port = 65535 },
		func(c *config.EZTunnelConfig) { c.Method = "tun"; c.Settings.TunIran = "8.8.8.8" },
	} {
		c := base
		mutate(&c)
		if Validate(c) == nil {
			t.Fatalf("accepted invalid settings: %+v", c)
		}
	}
}

func TestRawPacketProfilesAndPrivateTunPair(t *testing.T) {
	key, _ := GenerateKey()
	c := config.EZTunnelConfig{Side: "iran", Direction: "direct", Method: "tun", IranHost: "192.0.2.1", KharejHost: "192.0.2.2", Port: 23443, Token: key, Profile: "turbo", Ports: []string{"12345=23456"}}
	a, b := TunAddresses(c)
	if a == b || TunName(c) == "" || len(TunName(c)) > 15 {
		t.Fatal("invalid private TUN identity")
	}
	for _, method := range []string{"tun", "fec-raw", "fec-raw-gaming"} {
		for _, profile := range []string{"tcp", "udp", "icmp", "icmpv6", "bip", "gre", "ipip", "raw", "dns"} {
			c.Method, c.Settings.RawProfile = method, profile
			body, err := Build(c)
			if err != nil {
				t.Fatal(err)
			}
			var native struct {
				Listeners []struct {
					Raw struct {
						Profile string `json:"profile"`
					} `json:"raw"`
				} `json:"listeners"`
			}
			if json.Unmarshal(body, &native) != nil || native.Listeners[0].Raw.Profile != profile {
				t.Fatal("native packet profile lost", method, profile)
			}
		}
	}
	c.Method, c.Settings.RawProfile = "tun", "tcp"
	c.Side = "kharej"
	farA, farB := TunAddresses(c)
	if farA != a || farB != b {
		t.Fatal("private addresses depend on local role")
	}
}

func TestRawFirewallScope(t *testing.T) {
	c := config.EZTunnelConfig{Side: "iran", Method: "fec-raw", IranHost: "192.0.2.1", KharejHost: "192.0.2.2", Port: 24443}
	rules := rawFirewallRules("qa", c)
	if len(rules) != 3 {
		t.Fatal("missing raw TCP protection")
	}
	for _, rule := range rules {
		joined := strings.Join(rule, " ")
		if !strings.Contains(joined, "192.0.2.2") || !strings.Contains(joined, "24443") {
			t.Fatal("firewall rule is not scoped to its peer/port")
		}
	}
	c.Side = "kharej"
	if !strings.Contains(strings.Join(rawFirewallRules("qa", c)[2], " "), "24444") {
		t.Fatal("client raw source port differs from native core")
	}
	c.Settings.RawProfile = "icmp"
	if len(rawFirewallRules("qa", c)) != 0 {
		t.Fatal("non-TCP carrier changed TCP firewall")
	}
}
