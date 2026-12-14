package webui

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

func TestEZTunnelMTProxyUsesOnlyAuthorizedTCPDestinations(t *testing.T) {
	for _, option := range eztunnelcore.Options() {
		tunnel := manage.Tunnel{Role: "server", Transport: "eztunnel/" + option.Method, Ports: []string{"udp:2083=2503", "tcp:2084=2504"}}
		if !mtProxyEligible(tunnel) {
			t.Fatal("TCP forwarding has no MTProxy action", option.ID)
		}
		ports := mtProxyPorts(tunnel, "127.0.0.1", "native")
		if len(ports) != 1 || ports[0].Public != 2084 {
			t.Fatal("UDP-only mapping offered to MTProxy")
		}
		if _, rule, err := planMTProxyForward(tunnel, ports, 2084, 2504, "127.0.0.1", "native", false, ""); err != nil || rule != "" {
			t.Fatal("existing TCP mapping not reused", err)
		}
		if _, _, err := planMTProxyForward(tunnel, ports, 2085, 2505, "127.0.0.1", "native", false, ""); err == nil {
			t.Fatal("accepted unshared destination")
		}
		tunnel.Ports = []string{"127.0.0.1:2084=2504"}
		web := mtProxyPorts(tunnel, "127.0.0.1", "web")
		if len(web) != 1 || web[0].Destination != 2504 {
			t.Fatal("existing loopback mapping is unavailable for WEB")
		}
	}
}

func TestMTProxyUsesOnlyExistingLoopbackMappings(t *testing.T) {
	tunnel := manage.Tunnel{Role: "server", Transport: "wss", Ports: []string{
		"443=8443", "8080", "127.0.0.1:443=9999", "8444=192.0.2.4:8443",
		"6000=6001|6002", "2000-5000", "9000=127.0.0.1:2020",
	}}
	if !mtProxyEligible(tunnel) {
		t.Fatal("reverse WSS tunnel did not offer MTProxy")
	}
	ports := mtProxyPorts(tunnel, "127.0.0.1", "native")
	port, err := chooseMTProxyPort(ports, 443)
	if err != nil || len(ports) != 3 || port.Destination != 8443 || port.listen != "127.0.0.1:443" {
		t.Fatalf("unexpected MTProxy routes: %+v, %v", ports, err)
	}
	if _, err := chooseMTProxyPort(ports, 8444); err == nil {
		t.Fatal("accepted a mapping to an external host")
	}
	web := mtProxyPorts(tunnel, "127.0.0.1", "web")
	if len(web) != 1 || web[0].Destination != 9999 {
		t.Fatalf("WEB must use only the loopback listener: %+v", web)
	}
	tunnel.Transport = "native/dagger-https"
	if !mtProxyEligible(tunnel) {
		t.Fatal("native Dagger HTTPS did not offer MTProxy")
	}
	tunnel.Transport = "udp"
	if mtProxyEligible(tunnel) {
		t.Fatal("accepted a datagram-only tunnel")
	}
}

func TestWatTunnelMTProxyUsesAnExistingTCPForward(t *testing.T) {
	for _, option := range wattunnelcore.Options() {
		tunnel := manage.Tunnel{Role: "server", Transport: "wattunnel/" + strings.TrimPrefix(option.ID, wattunnelcore.Prefix), Ports: []string{"2083=2503"}}
		if !mtProxyEligible(tunnel) {
			t.Fatalf("%s has TCP forwarding but no MTProxy", option.ID)
		}
		ports := mtProxyPorts(tunnel, "127.0.0.1", "native")
		if p, rule, err := planMTProxyForward(tunnel, ports, 2083, 2503, "127.0.0.1", "native", false, ""); err != nil || p.Destination != 2503 || rule != "" {
			t.Fatalf("existing TCP forward was lost: %v", err)
		}
		if _, _, err := planMTProxyForward(tunnel, ports, 2084, 2504, "127.0.0.1", "native", false, ""); err == nil || !strings.Contains(err.Error(), "Kharej first") {
			t.Fatal("new native allow-list destination must be configured on both sides first")
		}
		tunnel.Ports = []string{"udp:2083=2503", "tcp:2084=2504"}
		ports = mtProxyPorts(tunnel, "127.0.0.1", "native")
		if len(ports) != 1 || ports[0].Public != 2084 {
			t.Fatal("MTProxy must select only native TCP forwards")
		}
		tunnel.Role = "client"
		if mtProxyEligible(tunnel) {
			t.Fatal("Kharej offered Iran-only MTProxy setup")
		}
	}
}

func TestPahlaviMTProxyReusesOnlySamePortForward(t *testing.T) {
	tunnel := manage.Tunnel{Role: "server", Transport: mtProxyPahlaviCarrier, Ports: []string{"2083"}}
	if !mtProxyEligible(tunnel) {
		t.Fatal("Pahlavi tunnel did not offer MTProxy")
	}
	ports := mtProxyPorts(tunnel, "127.0.0.1", "native")
	if port, added, err := planMTProxyForward(tunnel, ports, 2083, 2083, "127.0.0.1", "native", false, ""); err != nil || port.Destination != 2083 || added != "" {
		t.Fatalf("expected the existing Pahlavi forward: %+v %q %v", port, added, err)
	}
	if _, _, err := planMTProxyForward(tunnel, ports, 2083, 2084, "127.0.0.1", "native", false, ""); err == nil || !strings.Contains(err.Error(), "same MTProxy port") {
		t.Fatalf("different ports: %v", err)
	}
	if ports := mtProxyPorts(tunnel, "127.0.0.1", "web"); len(ports) != 0 {
		t.Fatalf("Pahlavi has no loopback-only listeners: %+v", ports)
	}
}

func TestMTProxyPortPlanKeepsExistingServicesAndAcceptsIndependentPorts(t *testing.T) {
	tunnel := manage.Tunnel{Role: "server", Transport: "native/dagger-https", Ports: []string{"2083", "2087"}}
	ports := mtProxyPorts(tunnel, "127.0.0.1", "native")
	if _, _, err := planMTProxyForward(tunnel, ports, 2083, 45100, "127.0.0.1", "native", false, ""); err == nil {
		t.Fatal("replaced a forward that belongs to another service")
	}
	if p, added, err := planMTProxyForward(tunnel, ports, 2083, 2083, "127.0.0.1", "native", false, ""); err != nil || added != "" || p.Destination != 2083 {
		t.Fatalf("existing mapping: %+v %q %v", p, added, err)
	}
	listen, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	public := listen.Addr().(*net.TCPAddr).Port
	if _, _, err := planMTProxyForward(tunnel, ports, public, 45100, "127.0.0.1", "native", false, ""); err == nil || !strings.Contains(err.Error(), "in use on this server") {
		t.Fatalf("busy local listener: %v", err)
	}
	listen.Close()
	p, rule, err := planMTProxyForward(tunnel, ports, public, 45100, "127.0.0.1", "native", false, "")
	if err != nil || !strings.HasSuffix(rule, "=127.0.0.1:45100") || p.Public != public || p.Destination != 45100 {
		t.Fatalf("independent forward: %+v %q %v", p, rule, err)
	}
}

func TestCTunnelMTProxyForwardUsesEnginePortPairs(t *testing.T) {
	for _, direction := range []string{"direct", "reverse"} {
		tunnel := manage.Tunnel{Role: "server", Transport: "ctunnel/tcp", CTunnelDirection: direction, Ports: []string{"2083=2503"}}
		if !mtProxyEligible(tunnel) {
			t.Fatalf("C-Tunnel %s did not offer MTProxy", direction)
		}
		ports := mtProxyPorts(tunnel, "127.0.0.1", "native")
		if port, added, err := planMTProxyForward(tunnel, ports, 2083, 2503, "127.0.0.1", "native", true, ""); err != nil || port.Destination != 2503 || added != "" {
			t.Fatalf("existing forward: %+v %q %v", port, added, err)
		}
		if ports := mtProxyPorts(tunnel, "127.0.0.1", "web"); len(ports) != 0 {
			t.Fatalf("C-Tunnel has no loopback-only forwards: %+v", ports)
		}
	}
}

func TestOmniMTProxyPanelOwnsOnlyItsTCPForward(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires the isolated Linux fixture")
	}
	name := "mtp-omni-gre-regression"
	dir := filepath.Join(app.ConfigDir, "omnitunnel", "inst", name)
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	const config = "TYPE=gre\nROLE=client\nLOCAL_IP=192.0.2.12\nPEER_IP=198.51.100.4\nPORT=4512\nTUN_ADDR=10.10.7.1\nPEER_ADDR=10.10.7.2\nDEV=bpo-mtp\n"
	const original = "tcp:49001:49002\nudp:49003:49004\n"
	for file, data := range map[string]string{"instance.conf": config, "pf.conf": original} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	target, err := loadMTProxyTarget("routed:backpack-omni-" + name)
	if err != nil {
		t.Fatal(err)
	}
	path := mtProxyStatePath(target, "native")
	t.Cleanup(func() { _ = os.Remove(path) })
	srv := &server{}
	key := "routed:backpack-omni-" + name
	request := func(method, id, mode, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, "/api/mtproxy?name="+id+"&mode="+mode, strings.NewReader(body))
		res := httptest.NewRecorder()
		srv.handleMTProxy(res, request)
		if res.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, mode, res.Code, want, res.Body.String())
		}
		return res
	}
	res := request(http.MethodGet, key, "native", "", http.StatusOK)
	var state struct {
		Ports      []mtProxyPort
		NativeOnly bool
		Bind       string
	}
	if err := json.Unmarshal(res.Body.Bytes(), &state); err != nil || state.NativeOnly ||
		state.Bind != "10.10.7.2" || len(state.Ports) != 1 || state.Ports[0].Destination != 49002 {
		t.Fatalf("wrong MTProxy ports: %+v %v", state, err)
	}
	const create = `{"action":"create","host":"proxy.example.com","domain":"www.example.com","port":49003,"destination":49004}`
	request(http.MethodPost, key, "web", create, http.StatusConflict)
	request(http.MethodPost, key, "native", strings.Replace(create, "49003", "49001", 1), http.StatusConflict)
	res = request(http.MethodPost, key, "native", create, http.StatusOK)
	var proxy struct {
		ID, Command, Link, Bind string
		OwnsForward             bool
	}
	if err := json.Unmarshal(res.Body.Bytes(), &proxy); err != nil || !proxy.OwnsForward ||
		proxy.Bind != "10.10.7.2" || !strings.HasPrefix(proxy.Link, "https://t.me/proxy?") ||
		!strings.HasSuffix(proxy.Command, " | sudo backpack mtproxy join") {
		t.Fatalf("incorrect setup fields: bind %q, owns forward %v, decode %v", proxy.Bind, proxy.OwnsForward, err)
	}
	inspect := func(want string) {
		t.Helper()
		pf, err := os.ReadFile(filepath.Join(dir, "pf.conf"))
		if err != nil || string(pf) != want {
			t.Fatalf("forwards: %q, %v", pf, err)
		}
	}
	inspect(original + "tcp:49003:49004\n")
	request(http.MethodPost, key, "native", create, http.StatusConflict)
	bindings, _, err := mtProxyTrafficBindings()
	if err != nil || len(bindings) != 1 || bindings[0].name != key ||
		bindings[0].listen != "10.10.7.2:49004" || bindings[0].port != 49003 {
		t.Fatalf("expected one routed accounting binding: %+v, %v", bindings, err)
	}
	request(http.MethodPost, key, "native", `{"action":"clear","id":"stale","confirmed":true}`, http.StatusConflict)
	request(http.MethodPost, key, "native", `{"action":"clear","id":"`+proxy.ID+`","confirmed":true}`, http.StatusOK)
	inspect(original)
	webPath := mtProxyStatePath(target, "web")
	t.Cleanup(func() { _ = os.Remove(webPath) })
	res = request(http.MethodPost, key, "web", `{"action":"create","host":"proxy.example.com","webIp":"203.0.113.20","port":443,"destination":49005}`, http.StatusOK)
	var web struct {
		ID, Frontend, Bind, Link string
		RemoteTLS                bool
	}
	if err := json.Unmarshal(res.Body.Bytes(), &web); err != nil || !web.RemoteTLS || web.Bind != "127.0.0.1" ||
		!strings.Contains(web.Frontend, "bind 10.10.7.2") || !strings.Contains(web.Frontend, "reverse_proxy 127.0.0.1:49005") || !strings.HasPrefix(web.Link, "tg://webproxy?") {
		t.Fatal("WEB must forward HTTPS to a private frontend with a loopback backend", err)
	}
	inspect(original + "tcp:443:443\n")
	bindings, _, err = mtProxyTrafficBindings()
	if err != nil || len(bindings) != 1 || !bindings[0].webTLS || bindings[0].listen != "10.10.7.2:443" {
		t.Fatal("missing WEB usage binding", err)
	}
	request(http.MethodPost, key, "native", `{"action":"create","host":"proxy.example.com","domain":"www.example.com","port":443,"destination":443}`, http.StatusConflict)
	request(http.MethodPost, key, "web", `{"action":"clear","id":"`+web.ID+`","confirmed":true}`, http.StatusOK)
	inspect(original)
	request(http.MethodGet, name, "native", "", http.StatusBadRequest)
}
