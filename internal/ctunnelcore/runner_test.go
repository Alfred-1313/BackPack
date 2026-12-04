package ctunnelcore

import (
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
)

func TestCTunnelEnv(t *testing.T) {
	for _, option := range Options() {
		method := strings.TrimPrefix(option.ID, Prefix)
		for _, direction := range []string{"direct", "reverse"} {
			c := config.CTunnelConfig{Side: "iran", Direction: direction, Method: method,
				IranHost: "192.0.2.10", KharejHost: "198.51.100.20", Port: 25000,
				Token: strings.Repeat("a", 64), Profile: "hyper", Ports: []string{"443=8443"}}
			if strings.HasPrefix(method, "ws") {
				c.SNI = "tunnel.example"
			}
			body, err := Build("demo", c)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(body, `SNI="`+c.SNI+`"`) {
				t.Fatalf("%s/%s lost SNI", method, direction)
			}
			for _, line := range []string{`KIND="` + method + `"`, `ROLE="iran"`, `REMOTE_IP="198.51.100.20"`,
				`PROFILE="hyper"`, `FORWARDS="443=8443"`, `DIRECT_L4="` + map[string]string{"direct": "true", "reverse": "false"}[direction] + `"`} {
				if !strings.Contains(body, line+"\n") {
					t.Fatalf("%s/%s missing %s", method, direction, line)
				}
			}
			c.Side, c.Ports = "kharej", nil
			body, err = Build("demo-kharej", c)
			if err != nil || !strings.Contains(body, `FORWARDS=""`) || !strings.Contains(body, `REMOTE_IP="192.0.2.10"`) {
				t.Fatalf("%s/%s invalid peer configuration: %v", method, direction, err)
			}
		}
	}
}

func TestCTunnelRejectsInvalidForward(t *testing.T) {
	c := config.CTunnelConfig{Side: "iran", Direction: "reverse", Method: "udpmux",
		IranHost: "192.0.2.10", Port: 25000, Token: strings.Repeat("a", 64), Profile: "eco"}
	for _, forwards := range [][]string{{"25000"}, {"443", "443=8443"}, {"443=127.0.0.1:8443"}, {"443=65536"}} {
		c.Ports = forwards
		if Validate(c) == nil {
			t.Fatalf("accepted invalid forwarding rules %v", forwards)
		}
	}
}
