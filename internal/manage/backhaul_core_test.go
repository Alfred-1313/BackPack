package manage

import (
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/backhaulpremium"
)

func TestBackhaulSetupUsesExternalCore(t *testing.T) {
	for _, mode := range []string{"tcp", "tcpmux", "xtcpmux", "ws", "wss", "wsmux", "wssmux", "xwsmux", "anytls", "tun-tcp"} {
		t.Run(mode, func(t *testing.T) {
			form := BackhaulForm{
				Name: "fixture", Mode: mode, IranHost: "192.0.2.21", Port: 25000,
				SetupFamily: "ipv4", Ports: "2083=2087",
				Tuning: SetupTuning{Preset: PresetTurbo},
			}
			if mode == "tun-tcp" {
				form.IranTunnel, form.KharejTunnel = "10.200.1.1/30", "10.200.1.2/30"
			} else if mode == "xtcpmux" || mode == "xwsmux" {
				form.Mux = &BackhaulMuxForm{HeartbeatSeconds: 12, TimeoutSeconds: 30, ProxyProtocol: true}
			}
			if backhaulpremium.UsesTLS(mode) {
				form.CertFile, form.KeyFile = "/local/tunnel.pem", "/local/tunnel.key"
			}
			if mode == "anytls" {
				form.TLSSNI = "backhaul.example.net"
			}
			if backhaulpremium.UsesWebSocket(mode) {
				form.Edge = "edge.example.net"
			}
			cfg, err := backhaulReverseConfig(form)
			if err != nil {
				t.Fatal(err)
			}
			link := backhaulShare(form.Name, cfg)
			if cfg.Native || link.Tr != "backhaul-"+mode || link.Kind != "reverse" {
				t.Fatalf("%s resolved to %s", mode, link.Tr)
			}
			raw, err := link.Encode()
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := DecodeShareLink(raw)
			if err != nil || decoded.HelperSNI != form.TLSSNI || decoded.Edge != form.Edge || decoded.Ports != "" {
				t.Fatalf("the Setup link lost peer settings: %v", err)
			}
			server, err := backhaulpremium.Build(form.Name, cfg, "")
			if err != nil {
				t.Fatal(err)
			}
			if mode == "tun-tcp" {
				if cfg.HealthPort == 0 || cfg.HealthPort == cfg.Port ||
					!strings.Contains(string(server), "channel_size = 64") ||
					!strings.Contains(string(server), "encapsulation = \"tcp\"") {
					t.Fatal("TUN settings were not applied to the external core")
				}
				return
			}
			if form.Mux != nil && (!strings.Contains(string(server), "proxy_protocol = true") ||
				!strings.Contains(string(server), "heartbeat_interval = 12") ||
				!strings.Contains(string(server), "heartbeat_timeout = 30")) {
				t.Fatal("server mux settings were not applied to the external core")
			}
			cfg.Role, cfg.Ports = "client", nil
			cfg.CertFile, cfg.KeyFile = "", ""
			client, err := backhaulpremium.Build(form.Name, cfg, "")
			if err != nil || !strings.Contains(string(client), "connection_pool = 4") {
				t.Fatal("client pool preset was not applied to the external core")
			}
		})
	}
}

func TestBackhaulCatalogueMatchesConnectionTestEngine(t *testing.T) {
	for _, item := range BackhaulOptions() {
		if !strings.HasPrefix(item.ID, backhaulpremium.Prefix) {
			t.Errorf("%s must use the Backhaul core prefix", item.ID)
		}
		mode, native, ok := ctBackhaulMode(item.ID)
		if !ok || native || mode.Value != item.Value {
			t.Errorf("%s uses a different engine in Connection Test", item.ID)
		}
	}
}

func TestBackhaulSetupRejectsNativeDaggerModes(t *testing.T) {
	for _, mode := range []string{"dagger-http", "dagger-https", "dagger-xhttp"} {
		_, err := backhaulReverseConfig(BackhaulForm{
			Name: "fixture", Mode: mode, IranHost: "192.0.2.21", Port: 25000,
			SetupFamily: "ipv4", Ports: "2083=2087",
			Tuning: SetupTuning{Preset: PresetTurbo},
		})
		if err == nil {
			t.Errorf("%s must not build a native BackPack tunnel through Backhaul setup", mode)
		}
	}
}
