package naive

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"os"
	"testing"

	"github.com/backpack/backpack/config"
)

func TestXrayReverseFinalRulesPermitOnlyTheConfiguredListener(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"127.0.0.1", "::1"} {
		c := config.ServerConfig{Transport: config.TCP, BindAddr: net.JoinHostPort(host, "3456"), Xray: config.XrayServerConfig{
			Binary: binary, Mode: "reality", Listen: "0.0.0.0:443", UUID: "00112233-4455-6677-8899-aabbccddeeff",
			ServerName: "www.example.com", Target: "www.example.com:443", PrivateKey: base64.RawURLEncoding.EncodeToString(make([]byte, 32)), ShortID: "0123456789abcdef",
		}}
		body, err := XrayServerJSON(&c)
		if err != nil {
			t.Fatal(err)
		}
		var parsed struct {
			Outbounds []struct {
				Protocol string
				Settings struct {
					Redirect   string
					FinalRules []struct {
						Action, Network, Port string
						IP                    []string
					}
				}
			}
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			t.Fatal(err)
		}
		out := parsed.Outbounds[1]
		if out.Protocol != "freedom" || out.Settings.Redirect != c.BindAddr || len(out.Settings.FinalRules) != 1 {
			t.Fatalf("unexpected destination policy: %s", body)
		}
		rule := out.Settings.FinalRules[0]
		cidr := host + "/32"
		if host == "::1" {
			cidr = host + "/128"
		}
		if rule.Action != "allow" || rule.Network != "tcp" || rule.Port != "3456" || len(rule.IP) != 1 || rule.IP[0] != cidr {
			t.Fatalf("broadened reverse target: %+v", rule)
		}
	}
}
