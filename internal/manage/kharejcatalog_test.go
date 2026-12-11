package manage

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/nativebackhaul"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/udp2rawcore"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

// Every catalog mode goes through the same encoder, validation and Setup
// round trip used by the panel. This catches modes lost by a hand-written list.
func TestKharejSwitchExternalCatalogs(t *testing.T) {
	check := func(id string, c config.Config) {
		t.Helper()
		t.Run(id, func(t *testing.T) {
			table := kharejSwitchTable(c)
			if table == "" {
				t.Fatal("catalog mode has no Kharej Setup adapter")
			}
			var raw bytes.Buffer
			if err := toml.NewEncoder(&raw).Encode(c); err != nil {
				t.Fatal(err)
			}
			host, peer := "192.0.2.1", "192.0.2.3"
			if c.EZTunnel.Method == "tcp6" {
				host, peer = "2001:db8::1", "2001:db8::3"
			}
			body, err := kharejSwitchConfig(raw.Bytes(), c, peer)
			if err != nil {
				t.Fatal(err)
			}
			var next config.Config
			if _, err := toml.Decode(body, &next); err != nil {
				t.Fatal(err)
			}
			link, err := shareLinkOf("kharej-qa", host, next)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := DecodeShareLink(link)
			if err != nil {
				t.Fatal(err)
			}
			if next.KharejSetupPeer != peer || decoded.Host != host {
				t.Fatal("Setup lost an authenticated endpoint")
			}
			if strings.Contains(link, "old-secret") {
				t.Fatal("Setup exposed the previous secret")
			}
		})
	}
	for _, o := range ctunnelcore.Options() {
		for _, d := range []string{"direct", "reverse"} {
			c := config.CTunnelConfig{Side: "iran", Direction: d, Method: strings.TrimPrefix(o.ID, ctunnelcore.Prefix),
				IranHost: "192.0.2.1", KharejHost: "192.0.2.2", Port: 45001, Profile: "hyper",
				Token: strings.Repeat("a", 64), Ports: []string{"443=8443"}}
			if strings.HasPrefix(c.Method, "ws") {
				c.SNI = "tunnel.example"
			}
			check(d+"/"+o.ID, config.Config{CTunnel: c})
		}
	}
	for _, o := range wattunnelcore.Options() {
		for _, d := range []string{"direct", "reverse"} {
			if d == "reverse" && !o.Reverse {
				continue
			}
			c := config.WatTunnelConfig{Side: "iran", Direction: d, Method: strings.TrimPrefix(o.ID, wattunnelcore.Prefix),
				IranHost: "192.0.2.1", KharejHost: "192.0.2.2", Port: 45001, Profile: "turbo",
				Token: strings.Repeat("a", 64), Ports: []string{"443=8443"}, AcceptUDP: true, MTU: 1000}
			if !o.Port {
				c.Port = 0
			}
			if c.Method == "spray" {
				c.PortEnd = c.Port + 3
			}
			check(d+"/"+o.ID, config.Config{WatTunnel: c})
		}
	}
	ezkey, _ := eztunnelcore.GenerateKey()
	for _, o := range eztunnelcore.Options() {
		for _, d := range []string{"direct", "reverse"} {
			if d == "reverse" && !o.Reverse {
				continue
			}
			c := config.EZTunnelConfig{Side: "iran", Direction: d, Method: o.Method, IranHost: "192.0.2.1",
				KharejHost: "192.0.2.2", Port: 45001, Token: ezkey, Profile: "turbo", Ports: []string{"443=8443"}}
			if o.Method == "tcp6" {
				c.IranHost, c.KharejHost = "2001:db8::1", "2001:db8::2"
			}
			if o.Method == "mirage" {
				c.Settings = config.EZTunnelSettings{MirageIran: "198.51.100.1", MirageKharej: "198.51.100.2", MirageAcknowledged: true}
			}
			check(d+"/"+o.ID, config.Config{EZTunnel: c})
		}
	}
	for _, row := range ctPenguCases() {
		m, d, ok := ctPenguMode(row.tr)
		if !ok {
			t.Fatal("invalid Pengu catalog mode")
		}
		form := PenguForm{Name: "qa", Transport: m.ID, Direction: d, Family: "ipv4", IranHost: "192.0.2.1", KharejHost: "192.0.2.2",
			Ports: "443=8443", HealthPort: 45003, Preset: "turbo", Cipher: "chacha20-poly1305", Workers: 2}
		if !m.IPX {
			form.Port = 45001
		}
		if m.Dualway {
			form.IranPort = 45002
		}
		if m.TUN {
			form.IranTunnel, form.KharejTunnel = "10.202.12.1/30", "10.202.12.2/30"
		}
		if m.ID == "tcpfwd" {
			form.Header = "PGprotocol-NUM2"
			form.Window = 16
		}
		if m.ID == "icmp" {
			v := 0
			form.ICMPType = &v
		}
		if m.ID == "ws" || m.ID == "wss" || m.ID == "xhttp" || m.ID == "xhttps" {
			form.HTTPPath = "/tunnel/forward"
		}
		if m.ID == "tls" || m.ID == "wss" || m.ID == "xhttps" {
			form.TLSName = "tunnel.example.net"
		}
		c, err := penguFromForm(form)
		if err != nil {
			t.Fatal(row.tr, err)
		}
		check(d+"/"+pengutunnel.Prefix+m.ID, config.Config{Pengu: c})
	}
	for _, o := range udp2rawcore.Options() {
		c := config.UDP2RawConfig{Side: "iran", Method: strings.TrimPrefix(o.ID, udp2rawcore.Prefix),
			IranHost: "192.0.2.1", KharejHost: "192.0.2.2", TunnelPort: 45001, Token: strings.Repeat("a", 64),
			Listen: "0.0.0.0:45002", Target: "127.0.0.1:45003"}
		udp2rawSettings{}.apply(&c)
		check(o.ID, config.Config{UDP2Raw: c})
	}
	for _, native := range []bool{false, true} {
		options := backhaulpremium.Options()
		if native {
			options = nativebackhaul.Options()
		}
		for _, o := range options {
			c := config.BackhaulConfig{Native: native, Role: "server", Mode: o.Value, IranHost: "192.0.2.1", KharejIP: "192.0.2.2",
				Port: 45001, Token: strings.Repeat("a", 64), Ports: []string{"443=8443"}}
			if native {
				c.Token = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
			}
			if backhaulpremium.IsTUN(o.Value) {
				c.IranTunnel, c.KharejTunnel, c.HealthPort = "10.230.0.1/30", "10.230.0.2/30", 45003
			}
			if o.Value == "tun-ipx" {
				c.Port, c.IPXProfile, c.Token = 0, "icmp", "YWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWE="
			}
			if !native && backhaulpremium.UsesTLS(o.Value) {
				c.CertFile, c.KeyFile = "/local/cert.pem", "/local/key.pem"
			}
			if o.Value == "dagger-http" || o.Value == "dagger-https" || o.Value == "dagger-xhttp" {
				c.HTTPPath = "/tunnel"
				if o.Value != "dagger-xhttp" {
					c.HTTPHost = "example.com"
				}
			}
			check(fmt.Sprintf("backhaul/%t/%s", native, o.Value), config.Config{Backhaul: c})
		}
	}
}
