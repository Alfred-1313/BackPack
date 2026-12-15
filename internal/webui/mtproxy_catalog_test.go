package webui

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/mtproxy"
	"github.com/backpack/backpack/internal/omni"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

func tcpTransportFixtures() []mtProxyTarget {
	var targets []mtProxyTarget
	add := func(role, transport, exit string) {
		targets = append(targets, mtProxyTarget{tunnel: manage.Tunnel{Transport: transport, Role: role}, exit: exit})
	}
	const lo = "127.0.0.1"
	const peer = "10.12.0.2"
	for _, id := range []string{"tcp", "tcpmux", "sudoku", "ledger", "tide", "chameleon", "ws", "wss", "wsmux", "wssmux", "pck", "xdi", "quic", "kcp", "gost", "anytls", "stealth", "naive", "xhttp", "reality", "native/xtcpmux", "native/xwsmux", "native/dagger-http", "native/dagger-https", "native/dagger-xhttp", "paqet/kcp", "pahlavi/tcp"} {
		add("server", id, lo)
	}
	for _, o := range backhaulpremium.Options() {
		add("server", "backhaul/"+o.Value, lo)
	}
	for _, o := range daggerconnect.Options() {
		add("server", "dagger/"+o.Value, lo)
	}
	for _, o := range pengutunnel.Options() {
		exit := lo
		if o.TUN {
			exit = peer
		}
		add("server", "pengu/"+o.ID, exit)
	}
	for _, o := range ctunnelcore.Options() {
		add("server", "ctunnel/"+strings.TrimPrefix(o.ID, ctunnelcore.Prefix), lo)
	}
	for _, o := range wattunnelcore.Options() {
		add("server", "wattunnel/"+strings.TrimPrefix(o.ID, wattunnelcore.Prefix), lo)
	}
	for _, o := range eztunnelcore.Options() {
		add("server", "eztunnel/"+o.Method, lo)
	}
	for _, id := range l3.Carriers() {
		exit := peer
		if id == l3.CarrierPck {
			exit = lo
		}
		add("iran", "l3/"+id, exit)
	}
	for _, o := range omni.Options() {
		exit := lo
		if omni.UsesNATForward(o["value"]) {
			exit = peer
		}
		add("iran", "omni-"+o["value"], exit)
		targets[len(targets)-1].routed = true
	}
	for _, role := range []string{"main", "node"} {
		add(role, "matrix", peer)
		m := &targets[len(targets)-1].tunnel
		m.MatrixDirection = "direct"
		if role == "main" {
			m.MatrixDirection = "reverse"
		}
		m.PeerAddr = "192.0.2.1"
	}
	for _, version := range []string{"v2", "v3"} {
		add("iran", "gost-direct-"+version, lo)
		g := &targets[len(targets)-1]
		g.routed = true
		g.gost = true
		g.tunnel.Service = "bp-gost-direct-" + version + ".service"
	}
	return targets
}

// Exercise both proxy modes for each transport from the actual engine catalogs.
func TestMTProxyCatalog(t *testing.T) {
	const lo = "127.0.0.1"
	targets := tcpTransportFixtures()
	t.Logf("%d transport/role entries", len(targets))
	for _, target := range targets {
		t.Run(target.tunnel.Transport+"-"+target.tunnel.Role, func(t *testing.T) {
			if !target.routed && !mtProxyEligible(target.tunnel) {
				t.Fatal("MTProxy not offered")
			}
			other := target.tunnel
			other.Role = "client"
			if mtProxyEligible(other) {
				t.Fatal("shown on Kharej")
			}
			if os.Getenv("BACKPACK_ISOLATED_VM") == "1" {
				testMTProxyRoundTrip(t, target)
			}
			target.tunnel.Ports = []string{"udp:10000=10001", "udp/10002=10003", "tcp:8443=8443", "443=443", "127.0.0.1:45000=45001"}
			for _, mode := range []string{mtproxy.ModeNative, mtproxy.ModeWeb} {
				public, bind, dest := 8443, target.exit, 8443
				if mode == mtproxy.ModeWeb {
					bind = lo
					dest = 45001
					public = 45000
					if target.webOnKharej() {
						public = 443
					}
				}
				options := target.ports(mode)
				for _, p := range options {
					if p.Public == 10000 || p.Public == 10002 {
						t.Fatal("used UDP as TCP")
					}
				}
				port, err := chooseMTProxyPort(options, public)
				if err != nil {
					t.Fatal(mode, err)
				}
				setup, err := mtproxy.NewProxy(mode, dest, bind, "proxy.example.com", "203.0.113.1", "")
				if err != nil {
					t.Fatal(err)
				}
				draft := mtProxyDraft{Host: "proxy.example.com", Public: public, Setup: setup}
				if mode == mtproxy.ModeWeb && target.webOnKharej() {
					draft.TLSBind = target.exit
					draft.TLSPort = 443
				}
				info := draft.display(port)
				if !draft.matches(port) || info["link"] == "" || info["command"] == "" {
					t.Fatal("invalid setup", mode)
				}
				if mode == mtproxy.ModeWeb && (info["frontend"] == nil || info["frontend"] == "" || setup.BindIP() != lo) {
					t.Fatal("insecure WEB setup")
				}
			}
		})
	}
}

func TestCPTunnelNotMTProxyEligible(t *testing.T) {
	for _, role := range []string{"server", "client"} {
		if mtProxyEligible(manage.Tunnel{Transport: "cptunnel/xhttp", Role: role}) {
			t.Fatalf("cptunnel/xhttp (%s) must not be MTProxy-eligible", role)
		}
	}
}

func TestGOSTMTProxyUsesOnlyAuthorizedRelayTarget(t *testing.T) {
	for _, raw := range []string{
		`{"ServeNodes":["tcp://0.0.0.0:443/127.0.0.1:9443"],"ChainNodes":["relay+tls://192.0.2.1:9000"]}`,
		`{"services":[{"addr":"0.0.0.0:443","listener":{"type":"tcp"},"handler":{"type":"tcp","chain":"kharej"},"forwarder":{"nodes":[{"addr":"127.0.0.1:9443"}]}}],"chains":[{"name":"kharej"}]}`,
	} {
		if got, ok := gostMTProxyMapping([]byte(raw)); !ok || got != "443=9443" {
			t.Fatal("lost GOST mapping")
		}
		if _, ok := gostMTProxyMapping([]byte(strings.Replace(raw, "127.0.0.1", "203.0.113.1", 1))); ok {
			t.Fatal("non-local target")
		}
	}
}

// testMTProxyRoundTrip uses disk-backed inventory and HTTP handlers in a
// disposable Linux VM. It never starts a third-party engine or contacts Telegram.
func testMTProxyRoundTrip(t *testing.T, target mtProxyTarget) {
	t.Helper()
	const name = "proxy-roundtrip"
	if err := os.MkdirAll(app.ConfigDir, 0700); err != nil {
		t.Fatal(err)
	}
	id, transport := name, target.tunnel.Transport
	engine, method, _ := strings.Cut(transport, "/")
	file := app.ConfigPath(name)
	fixture := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove(path) })
	}
	var config string
	switch {
	case target.gost:
		id = "routed:bp-gost-direct-" + name
		file = filepath.Join(app.ConfigDir, "gost-direct", name, "gost.json")
		config = `{"ServeNodes":["tcp://0.0.0.0:443/127.0.0.1:9443"],"ChainNodes":["relay+tls://192.0.2.1:9000"]}`
		if strings.HasSuffix(transport, "v3") {
			config = `{"services":[{"addr":"0.0.0.0:443","listener":{"type":"tcp"},"handler":{"type":"tcp","chain":"kharej"},"forwarder":{"nodes":[{"addr":"127.0.0.1:9443"}]}}],"chains":[{"name":"kharej"}]}`
		}
	case target.routed:
		id = "routed:backpack-omni-" + name
		dir := filepath.Join(app.ConfigDir, "omnitunnel", "inst", name)
		fixture(filepath.Join(dir, "instance.conf"), "ROLE=client\nTYPE="+strings.TrimPrefix(transport, "omni-")+"\nPEER_IP=192.0.2.3\nPEER_ADDR=10.12.0.2\n")
		file = filepath.Join(dir, "pf.conf")
		config = "tcp:2083:2083\n"
		if transport == "omni-reverse-mux" {
			file = filepath.Join(dir, "mux.conf")
			config = "443:127.0.0.1:9443\n"
		}
	case engine == "l3":
		config = fmt.Sprintf("[l3]\ncarrier=%q\nmode='dial'\npeer_ip='10.12.0.2'\nports=['2083']\n", method)
	case engine == "backhaul" || engine == "native":
		config = fmt.Sprintf("[backhaul]\nrole='server'\nmode=%q\nnative=%t\nports=['2083']\n", method, engine == "native")
	case engine == "dagger":
		config = fmt.Sprintf("[dagger]\nrole='server'\nflavor=%q\nports='2083,udp:2083'\n", method)
	case engine == "pengu":
		o, _ := pengutunnel.Find(method)
		port, second := 9001, 0
		if o.IPX {
			port = 0
		}
		if o.Dualway {
			second = 9002
		}
		config = fmt.Sprintf(`[pengu]
mode=%q
side="iran"
direction="direct"
family="ipv4"
iran_host="192.0.2.1"
kharej_host="192.0.2.2"
iran_tunnel="10.12.0.1/30"
kharej_tunnel="10.12.0.2/30"
port=%d
iran_port=%d
health_port=9111
key="AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
mtu=1300
cipher="aes-256-gcm"
pool=1
preset="turbo"
ports=["2083"]
`, method, port, second)
	case engine == "ctunnel":
		config = fmt.Sprintf("[ctunnel]\nside='iran'\ndirection='direct'\nprofile='turbo'\niran_host='192.0.2.1'\nkharej_host='192.0.2.2'\nmethod=%q\nport=9001\ntoken=%q\nports=['2083']\n", method, strings.Repeat("a", 64))
	case engine == "wattunnel" || engine == "eztunnel":
		ports := "'tcp:443=9443'"
		if engine == "eztunnel" {
			ports += ",'127.0.0.1:45000=45001'"
		}
		config = fmt.Sprintf("[%s]\nside='iran'\nmethod=%q\nports=[%s]\n", engine, method, ports)
	case engine == "pahlavi":
		config = "[pahlavi]\nrole='server'\nports=['2083']\n"
	case engine == "paqet":
		config = "[paqet]\nside='iran'\nports=['2083']\n"
	case engine == "matrix":
		config = fmt.Sprintf("[matrix]\ndirection=%q\nports=['2083']\n[matrix.local]\nname=%q\nip='10.12.0.1'\n[[matrix.peers]]\naddress='192.0.2.3'\nip='10.12.0.2'\n", target.tunnel.MatrixDirection, target.tunnel.Role)
	default:
		config = fmt.Sprintf("[server]\ntransport=%q\nbind_addr=':9401'\nports=['2083']\n", transport)
	}
	fixture(file, config)
	srv := &server{}
	for _, mode := range []string{mtproxy.ModeNative, mtproxy.ModeWeb} {
		call := func(body string) []byte {
			t.Helper()
			verb := "GET"
			if body != "" {
				verb = "POST"
			}
			req := httptest.NewRequest(verb, "/api/mtproxy?name="+id+"&mode="+mode, strings.NewReader(body))
			res := httptest.NewRecorder()
			srv.handleMTProxy(res, req)
			if res.Code != 200 {
				t.Fatalf("%s %s: %s", mode, verb, res.Body.String())
			}
			return res.Body.Bytes()
		}
		var view struct {
			Note                      string
			WebOnKharej, ExistingOnly bool
			Proxy                     *struct{ ID, Command, Link, Frontend string }
		}
		if err := json.Unmarshal(call(""), &view); err != nil || view.Note != "" || view.Proxy != nil || view.WebOnKharej != (mode == "web" && target.webOnKharej()) {
			t.Fatalf("wrong %s availability, %s, %v", mode, view.Note, err)
		}
		public, dest := 41001, 41002
		if engine == "pahlavi" {
			dest = public
		}
		if view.ExistingOnly {
			public, dest = 443, 9443
			if mode == "web" && !view.WebOnKharej {
				public, dest = 45000, 45001
			}
		}
		if view.WebOnKharej {
			public, dest = 443, 41003
		}
		call(fmt.Sprintf(`{"action":"create","host":"proxy.example.com","webIp":"203.0.113.10","domain":"www.example.com","port":%d,"destination":%d}`, public, dest))
		if err := json.Unmarshal(call(""), &view); err != nil || view.Note != "" || view.Proxy == nil || view.Proxy.Command == "" || view.Proxy.Link == "" || (mode == "web" && view.Proxy.Frontend == "") {
			t.Fatalf("could not recover %s proxy, %s", mode, view.Note)
		}
		call(fmt.Sprintf(`{"action":"clear","id":%q,"confirmed":true}`, view.Proxy.ID))
		if view.ExistingOnly {
			data, err := os.ReadFile(file)
			if err != nil || string(data) != config {
				t.Fatal("overwrote authorized mapping")
			}
		} else {
			mapped, err := loadMTProxyTarget(id)
			if err != nil || len(mapped.tunnel.Ports) == 0 || !strings.Contains(mapped.tunnel.Ports[0], "2083") {
				t.Fatal("original mapping lost", err)
			}
			if _, err := chooseMTProxyPort(mapped.ports(mode), public); err == nil {
				t.Fatal("MTProxy mapping left behind")
			}
		}
	}
}
