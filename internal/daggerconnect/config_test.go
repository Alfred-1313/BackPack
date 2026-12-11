package daggerconnect

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
)

func TestDaggerFreeBuildUsesAnIndependentTunnelKey(t *testing.T) {
	key, err := NewFreeKey()
	if err != nil || len(key) != 64 {
		t.Fatalf("cannot generate a Free shared key: %v", err)
	}
	cfg := config.DaggerConfig{
		Role: "server", Flavor: "xhttp", Free: true, IranIP: "192.0.2.3", Port: 28755,
		HTTPPath: "/exchange", License: key, SetupProbePort: 54594, SetupProbeKey: strings.Repeat("a", 64), Ports: "45001=443",
	}
	body, err := Build("test-dagger-free", cfg)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Listeners []struct{ Maps []portMap }
		PSK       string `json:"psk"`
		Tuner     struct {
			Mode string `json:"mode"`
		} `json:"tuner"`
	}
	if err := json.Unmarshal(body, &doc); err != nil || doc.PSK != key || doc.Tuner.Mode != "off" {
		t.Fatal("Free configuration lost its shared key or started host tuning")
	}
	if len(doc.Listeners) != 1 || len(doc.Listeners[0].Maps) != 2 ||
		doc.Listeners[0].Maps[0].Bind != "0.0.0.0:45001" ||
		doc.Listeners[0].Maps[1] != (portMap{"tcp", "127.0.0.1:54594", "127.0.0.1:54594"}) {
		t.Fatal("Setup's loopback health forward replaced or exposed a user forward")
	}
}

func TestDaggerOfficialConfigShapes(t *testing.T) {
	for _, option := range Options() {
		for _, role := range []string{"server", "client"} {
			t.Run(option.Value+"/"+role, func(t *testing.T) {
				form := config.DaggerConfig{
					Role: role, Flavor: option.Value, IranIP: "192.0.2.3", KharejIP: "198.51.100.7",
					IranIPv6: "2001:db8::3", Port: 28755, License: "fixture-psk",
					Ports: "4400, udp:5553=53", HTTPHost: "tunnel.example", HTTPPath: "/exchange",
					CertFile: "/etc/certs/server.crt", KeyFile: "/etc/certs/server.key",
					TUNProfile: "tcp", TUNPort: 443, IranTunnelIP: "10.201.8.1", KharejTunnelIP: "10.201.8.2",
				}
				if option.Value == "tun" {
					form.HeartbeatSeconds = 30
				} else {
					form.ConnectionPool = 12
				}
				if option.Value == "xhttps" {
					form.UploadMode = "packet-up"
				}
				result, err := Build("test-dagger", form)
				if err != nil {
					t.Fatal(err)
				}
				var body struct {
					Mode      string
					Transport string
					Listeners []struct {
						Addr string
						Maps []portMap
						Cert string `json:"cert_file"`
						Key  string `json:"key_file"`
					}
					Paths []struct {
						Addr string
						IPv6 string `json:"ipv6_addr"`
						Pool int    `json:"connection_pool"`
					}
					TUN      map[string]any
					IPX      map[string]any
					Quantum  map[string]any
					XHTTP    map[string]any
					WS       map[string]any `json:"ws_settings"`
					HTTP     map[string]any `json:"http_settings"`
					CertFile string         `json:"cert_file"`
				}
				if err := json.Unmarshal(result, &body); err != nil || body.Mode != role {
					t.Fatal("wrong endpoint configuration")
				}
				if role == "server" {
					if len(body.Listeners) != 1 || len(body.Listeners[0].Maps) != 2 || len(body.Paths) != 0 {
						t.Fatal("server should own the bindings")
					}
				} else if len(body.Paths) != 1 || body.Paths[0].Addr != "192.0.2.3:28755" || len(body.Listeners) != 0 {
					t.Fatal("client should dial Iran")
				}
				if role == "client" && option.Value != "tun" && body.Paths[0].Pool != 12 {
					t.Fatalf("dialing side lost its configured connection pool: %v", body.Paths)
				}
				switch option.Value {
				case "ws", "wss":
					if body.WS["path"] != form.HTTPPath {
						t.Fatal("both WebSocket endpoints need the same path")
					}
				case "http", "https":
					if body.HTTP["fake_domain"] != form.HTTPHost || body.HTTP["path"] != form.HTTPPath {
						t.Fatal("both HTTP endpoints need the same hostname and path")
					}
				case "xhttps":
					if role == "server" && (body.CertFile != form.CertFile || body.XHTTP["mode"] != "auto") ||
						role == "client" && (body.CertFile != "" || body.XHTTP["mode"] != "packet-up") {
						t.Fatal("XHTTPS lost its TLS or upload settings")
					}
				case "quantum-gaming":
					if body.Transport != "quantum" || body.Quantum["profile"] != "gaming" {
						t.Fatal("gaming is a Quantum profile")
					}
				case "tun":
					if body.TUN["name"] != TUNInterface("test-dagger") {
						t.Fatal("the configured TUN name must match the device cleanup owns")
					}
					inner, outer := form.IranTunnelIP, form.IranIP
					if role == "client" {
						inner, outer = form.KharejTunnelIP, form.KharejIP
					}
					if body.TUN["local_addr"] != inner || body.IPX["listen_ip"] != outer ||
						body.TUN["heartbeat_sec"] != float64(30) || body.TUN["idle_timeout_sec"] != float64(90) {
						t.Fatal("addresses must belong to the local side")
					}
				case "dc6":
					if role == "server" && body.Listeners[0].Addr != "[2001:db8::3]:28755" ||
						role == "client" && body.Paths[0].IPv6 != "[2001:db8::3]:28755" {
						t.Fatal("DC6 traffic must use the IPv6 endpoint")
					}
				}
				if role == "server" && (option.Value == "wss" || option.Value == "https") {
					listener := body.Listeners[0]
					if listener.Cert != form.CertFile || listener.Key != form.KeyFile || body.CertFile != "" {
						t.Fatal("TLS files belong to the WSS or HTTPS listener")
					}
				}
			})
		}
	}
}
