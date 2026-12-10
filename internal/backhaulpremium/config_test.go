package backhaulpremium

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
)

func TestBackhaulRendersTheNativeListenerAndDialer(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	for _, mode := range []string{"tcp", "tcpmux", "xtcpmux", "ws", "wss", "wsmux", "wssmux", "xwsmux", "anytls", "tun-tcp", "tun-ipx"} {
		t.Run(mode, func(t *testing.T) {
			c := config.BackhaulConfig{Mode: mode, Token: key, Port: 29001,
				IranHost: "192.0.2.10", KharejIP: "198.51.100.2",
				IranTunnel: "10.145.19.1/30", KharejTunnel: "10.145.19.2/30",
				IPXProfile: "icmp", HealthPort: 28000}
			for _, role := range []string{"server", "client"} {
				c.Role = role
				c.AcceptUDP = mode == "tcp" && role == "server"
				c.CertFile, c.KeyFile = "", ""
				if UsesTLS(mode) && role == "server" {
					c.CertFile, c.KeyFile = "/local/backhaul.pem", "/local/backhaul.key"
				}
				if UsesWebSocket(mode) {
					c.Edge = "edge.example.net"
				}
				if mode == "anytls" {
					c.TLSSNI = "tunnel.example.net"
				}
				rendered, err := Build("integration-test", c, "eth0")
				if err != nil {
					t.Fatal(err)
				}
				var doc map[string]map[string]any
				if _, err := toml.Decode(string(rendered), &doc); err != nil {
					t.Fatal(err)
				}
				if !IsTUN(mode) {
					if doc["transport"]["type"] != mode || (doc["mux"] != nil) != strings.HasSuffix(mode, "mux") {
						t.Fatalf("unexpected transport config: %s", rendered)
					}
				} else {
					addr := c.IranTunnel
					if role == "client" {
						addr = c.KharejTunnel
					}
					if doc["transport"]["type"] != "tun" || doc["tun"]["local_addr"] != addr {
						t.Fatalf("incorrect TUN endpoint: %s", rendered)
					}
				}
				if mode == "tun-ipx" {
					if doc["ipx"]["mode"] != role || doc["ipx"]["profile"] != "icmp" ||
						doc["security"]["psk"] != key || doc["tuning"]["batch_size"] != int64(32) ||
						doc["listener"] != nil || doc["dialer"] != nil {
						t.Fatalf("unexpected IPX config: %s", rendered)
					}
				} else if (doc["listener"] != nil) != (role == "server") ||
					(doc["dialer"] != nil) != (role == "client") {
					t.Fatalf("wrong transport direction: %s", rendered)
				}
				if c.CertFile != "" && (doc["tls"]["tls_cert"] != c.CertFile || doc["tls"]["tls_key"] != c.KeyFile) ||
					role == "client" && doc["tls"]["tls_key"] != nil ||
					c.TLSSNI != "" && doc["tls"]["sni"] != c.TLSSNI ||
					role == "client" && c.Edge != "" && doc["dialer"]["edge_ip"] != c.Edge ||
					c.AcceptUDP && (doc["transport"]["accept_udp"] != true || doc["accept_udp"]["frame_size"] != int64(2048)) {
					t.Fatalf("missing transport-specific setup: %s", rendered)
				}
			}
		})
	}
}

func TestBackhaulAcceptsThePrivateConnectionTestForward(t *testing.T) {
	c := config.BackhaulConfig{Role: "server", Mode: "xtcpmux", IranHost: "192.0.2.1", Port: 8443,
		Token: "test-token", Ports: []string{"127.0.0.1:22345=127.0.0.1:22346"}, SetupProbePort: 54594}
	rendered, err := Build("test", c, "")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct{ Ports struct{ Mapping []string } }
	if _, err := toml.Decode(string(rendered), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Ports.Mapping) != 2 || doc.Ports.Mapping[0] != c.Ports[0] ||
		doc.Ports.Mapping[1] != "127.0.0.1:54594=127.0.0.1:54594" {
		t.Fatal("the health probe must stay private and leave the existing forward in place")
	}
	c.Role = "client"
	if _, err := Build("test", c, ""); err == nil {
		t.Fatal("the peer must not install Iran's forwarded ports")
	}
}
