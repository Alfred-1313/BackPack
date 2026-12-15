package manage

import (
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/cryptotest"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/pengutunnel"
)

func TestPenguRebuildRetainsDualwaySettings(t *testing.T) {
	file, err := os.CreateTemp(app.ConfigDir, "pengu-rebuild-*.toml")
	if err != nil {
		t.Skip("configuration fixture directory is unavailable")
	}
	t.Cleanup(func() { os.Remove(file.Name()) })
	name := strings.TrimSuffix(filepath.Base(file.Name()), ".toml")
	form := PenguForm{Name: name, Transport: "tcp-dualway", Direction: "direct", Family: "ipv4",
		IranHost: "192.0.2.1", KharejHost: "192.0.2.2", Port: 23301, IranPort: 23302,
		HealthPort: 23303, IranTunnel: "10.202.12.1/30", KharejTunnel: "10.202.12.2/30",
		Preset: "aggressive", Pool: 4, MTU: 1320, Workers: 2}
	cfg, err := penguFromForm(form)
	if err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := toml.NewEncoder(file).Encode(config.Config{Pengu: cfg}); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := ReadRebuild(name)
	if err != nil {
		t.Fatal(err)
	}
	if got.Pengu == nil || got.Pengu.Secret != "" {
		t.Fatal("expected editable PenguTunnel settings with the token excluded")
	}
	edit := *got.Pengu
	edit.Name, edit.Secret = name, cfg.Key
	rebuilt, err := penguFromForm(edit)
	if err != nil || !reflect.DeepEqual(rebuilt, cfg) {
		t.Fatalf("rebuilding lost PenguTunnel settings: %v", err)
	}
}

func TestPenguCatalogCoversInstallerTransports(t *testing.T) {
	expected := []string{"tcpfwd", "tls", "ws", "wss", "xhttp", "xhttps", "tcp", "udp",
		"tcp-dualway", "udp-dualway", "dns", "ssh", "num1", "num2", "num3",
		"icmp", "ipip", "ospf", "gre", "ah", "esp"}
	var got []string
	for _, mode := range pengutunnel.Options() {
		got = append(got, mode.ID)
	}
	slices.Sort(expected)
	slices.Sort(got)
	if !slices.Equal(got, expected) {
		t.Fatalf("PenguTunnel installer modes differ: got %v, want %v", got, expected)
	}
	if count := len(ctPenguCases()); count != 34 {
		t.Fatalf("Connection Test has %d cases, want 21 Direct and 13 Reverse", count)
	}
}

func TestCTPenguDualwayPortChecksTheCarrierNetwork(t *testing.T) {
	// Replay the same candidate with UDP occupied and TCP still available.
	cryptotest.SetGlobalRandom(t, 63)
	port := ctPickPort(map[int]bool{}, true)
	if port == 0 {
		t.Fatal("no free test port")
	}
	busy, err := net.ListenPacket("udp", ":"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	for _, name := range []string{"udp-dualway", "tcp-dualway", "dns"} {
		mode, ok := pengutunnel.Find(name)
		if !ok {
			t.Fatal(name)
		}
		cryptotest.SetGlobalRandom(t, 63)
		got := ctPenguListenerPort(map[int]bool{}, mode)
		if got == 0 || (int(got) == port) != (name == "tcp-dualway") {
			t.Errorf("%s picked %d, UDP port %d is in use", name, got, port)
		}
	}
}

func TestPenguDualwayKeepsTheLocalUDPListener(t *testing.T) {
	for _, side := range []string{"iran", "kharej"} {
		cfg := config.Config{Pengu: config.PenguConfig{Mode: "udp-dualway", Direction: "direct", Side: side,
			Port: 23301, IranPort: 23302}}
		binds, err := helperBinds(cfg)
		if err != nil {
			t.Fatal(err)
		}
		want := ":23302"
		if side == "kharej" {
			want = ":23301"
		}
		if !binds[helperBind{"udp", want}] || len(binds) != 1 {
			t.Fatalf("%s listener reservations = %v", side, binds)
		}
	}
}

func TestPenguPreflightChecksTheLoopbackHealthPort(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := uint16(listener.Addr().(*net.TCPAddr).Port)
	cfg := config.Config{Pengu: config.PenguConfig{Mode: "xhttp", Direction: "direct",
		Side: "iran", HealthPort: port, Port: 2443, Ports: []string{"6869"}}}
	if err := checkHelperEditPorts(config.Config{}, cfg); err == nil || !strings.Contains(err.Error(), linkPort(port)) {
		t.Fatalf("unexpected health port check: %v", err)
	}
	if err := checkHelperEditPorts(cfg, cfg); err != nil {
		t.Fatalf("editing the existing tunnel should keep its listener: %v", err)
	}
}

func TestPenguSetupAndConnectionTestUseTheSameModes(t *testing.T) {
	for _, row := range ctPenguCases() {
		t.Run(row.tr, func(t *testing.T) {
			mode, direction, ok := ctPenguMode(row.tr)
			if !ok || row.kind != direction || !row.extra {
				t.Fatalf("invalid PenguTunnel Connection Test row: %s", row.tr)
			}
			form := PenguForm{Name: "pengu-test", Transport: mode.ID, Direction: direction, Family: "ipv4",
				IranHost: "192.0.2.1", KharejHost: "192.0.2.2", Ports: "8443=443,udp:51820",
				HealthPort: 26880, Preset: "aggressive", Workers: 4, Cipher: "chacha20-poly1305"}
			if !mode.IPX {
				form.Port = 26881
			}
			if mode.Dualway {
				form.IranPort = 26882
			}
			if mode.TUN {
				form.IranTunnel, form.KharejTunnel = "10.202.12.1/30", "10.202.12.2/30"
			}
			if mode.ID == "icmp" {
				code := 0
				form.ICMPType = &code
			}
			if mode.ID == "tcpfwd" {
				form.Header = "PGprotocol-NUM2"
				form.Window = 16
			}
			if mode.ID == "xhttp" || mode.ID == "xhttps" || mode.ID == "ws" || mode.ID == "wss" {
				form.HTTPPath = "/tunnel/forward"
			}
			if mode.ID == "tls" || mode.ID == "xhttps" || mode.ID == "wss" {
				form.TLSName = "tunnel.example.net"
			}
			iran, err := penguFromForm(form)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := penguShare(form.Name, iran).Encode()
			if err != nil {
				t.Fatal(err)
			}
			l, err := DecodeShareLink(raw)
			if err != nil {
				t.Fatal(err)
			}
			kharej := penguPeer(l, mode.ID, form.Port)
			expect := iran
			expect.Side, expect.Ports = "kharej", nil
			if !reflect.DeepEqual(expect, kharej) {
				t.Fatal("setup link dropped a PenguTunnel setting")
			}
			if strings.Contains(raw, "test-local-license") || !strings.HasPrefix(raw, "backpack://2.") {
				t.Fatal("expected a compact setup link")
			}
			for _, c := range []struct{ client, listens bool }{{false, direction == "reverse"}, {true, direction == "direct"}} {
				cfg := iran
				if c.client {
					cfg = kharej
				}
				body, err := pengutunnel.Build(form.Name, cfg, "eth0", "test-local-license")
				if err != nil {
					t.Fatal(err)
				}
				var doc map[string]map[string]any
				if _, err = toml.Decode(string(body), &doc); err != nil {
					t.Fatal(err)
				}
				tr := doc["transport"]
				if tr["type"] != mode.Carrier {
					t.Fatalf("carrier = %q, expected %q", tr["type"], mode.Carrier)
				}
				pathField := "xhttp_path"
				if mode.ID == "ws" || mode.ID == "wss" {
					pathField = "ws_path"
				}
				if form.HTTPPath != "" && tr[pathField] != form.HTTPPath {
					t.Fatalf("HTTP path = %q, expected %q", tr[pathField], form.HTTPPath)
				}
				if form.TLSName != "" && !c.listens && tr["sni"] != form.TLSName {
					t.Fatalf("TLS name = %q, expected %q", tr["sni"], form.TLSName)
				}
				if c.listens && tr["sni"] != nil {
					t.Fatal("TLS name belongs on the dialer only")
				}
				if mode.IPX {
					if _, found := tr["listen"]; found || doc["ipx"]["profile"] != mode.ID {
						t.Fatal("IPX must use the selected raw profile")
					}
				} else if mode.Dualway {
					listen, remote := form.IranPort, form.Port
					if c.client {
						listen, remote = form.Port, form.IranPort
					}
					if tr["mode"] != "dualway" || tr["listen"] != "0.0.0.0:"+strconv.Itoa(int(listen)) ||
						!strings.HasSuffix(tr["remote"].(string), ":"+strconv.Itoa(int(remote))) {
						t.Fatalf("incorrect dualway port pairing: %v", tr)
					}
				} else if c.listens {
					if tr["listen"] != "0.0.0.0:"+strconv.Itoa(int(form.Port)) {
						t.Fatal("listener is on the wrong side")
					}
				} else if tr["remote"] == nil {
					t.Fatal("missing dial target")
				}
				if _, found := doc["license"]; found != c.client {
					t.Fatal("license must be in the Kharej engine configuration only")
				}
				if _, found := doc["forward"]; found == c.client {
					t.Fatal("forwarded ports belong only to Iran")
				}
			}
		})
	}
}
