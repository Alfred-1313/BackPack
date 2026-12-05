package backhaulpremium

import (
	"crypto/tls"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
)

func TestAnyTLSDefaultSNIReachesTheTLSClientHello(t *testing.T) {
	for _, host := range []string{"192.0.2.1", "2001:db8::1", "tunnel.example.net"} {
		t.Run(host, func(t *testing.T) {
			c := config.BackhaulConfig{Role: "client", Mode: "anytls", Token: "test-token", Port: 443, IranHost: host}
			body, err := Build("test", c, "")
			if err != nil {
				t.Fatal(err)
			}
			var doc struct{ TLS struct{ SNI string } }
			if _, err := toml.Decode(string(body), &doc); err != nil {
				t.Fatal(err)
			}
			a, b := net.Pipe()
			defer a.Close()
			defer b.Close()
			a.SetDeadline(time.Now().Add(2 * time.Second))
			b.SetDeadline(time.Now().Add(2 * time.Second))
			names := make(chan string, 1)
			go func() {
				server := tls.Server(b, &tls.Config{GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
					names <- hello.ServerName
					return nil, errors.New("test stops after reading ClientHello")
				}})
				_ = server.Handshake()
			}()
			_ = tls.Client(a, &tls.Config{ServerName: doc.TLS.SNI}).Handshake()
			select {
			case name := <-names:
				if name == "" || name != doc.TLS.SNI {
					t.Fatalf("AnyTLS receives SNI %q instead of %q", name, doc.TLS.SNI)
				}
			case <-time.After(time.Second):
				t.Fatal("no TLS ClientHello received")
			}
		})
	}
}

func TestAnyTLSRejectsAnExplicitIPServerName(t *testing.T) {
	for _, sni := range []string{"192.0.2.1", "2001:db8::1"} {
		c := config.BackhaulConfig{Role: "client", Mode: "anytls", Token: "test-token", Port: 443, IranHost: "192.0.2.1", TLSSNI: sni}
		if _, err := Build("test", c, ""); err == nil {
			t.Fatalf("accepted an SNI that TLS omits: %q", sni)
		}
	}
}
