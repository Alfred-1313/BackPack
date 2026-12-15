package manage

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/cptunnelcore"
)

func TestCPTunnelShareMoveAndSwitch(t *testing.T) {
	oldTok := strings.Repeat("a", 64)
	iranCfg := config.CPTunnelConfig{
		Side:           "iran",
		Method:         "xhttp",
		IranHost:       "198.51.100.10",
		KharejHost:     "203.0.113.20",
		Port:           9443,
		DownloadPort:   9444,
		Token:          oldTok,
		Profile:        "turbo",
		SNI:            "cdn.example.org",
		MaxStreams:     500,
		BackhaulMaxAge: 120,
		AcceptUDP:      true,
		Ports:          []string{"443=443"},
	}
	if err := cptunnelcore.Validate(iranCfg); err != nil {
		t.Fatalf("iran Validate: %v", err)
	}
	link := cpTunnelShare("cp-demo", iranCfg)
	if !supportsPeerMove(link) {
		t.Fatal("expected supportsPeerMove(cpTunnelShare) == true")
	}
	encoded, err := link.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	decoded, err := DecodeShareLink(encoded)
	if err != nil {
		t.Fatalf("DecodeShareLink: %v", err)
	}
	if decoded.Tr != "cptunnel-xhttp" || decoded.Port != "9443" || decoded.PortEnd != 9444 ||
		decoded.Tok != oldTok || decoded.SNI != "cdn.example.org" || decoded.TunnelLanes != 500 ||
		decoded.TunnelTimeout != 120 || !decoded.AcceptUDP {
		t.Fatalf("decoded ShareLink mismatch: %+v", decoded)
	}

	// Move On Iran: retarget Kharej from old Iran 198.51.100.10 to new Iran 198.51.100.99.
	kharejRaw := `[cptunnel]
side = "kharej"
method = "xhttp"
iran_host = "198.51.100.10"
kharej_host = "203.0.113.20"
port = 9443
download_port = 9444
token = "` + oldTok + `"
profile = "turbo"
sni = "cdn.example.org"
accept_udp = true
`
	updated, matched, err := configureHelperPeerMove(kharejRaw, decoded, netip.MustParseAddr("198.51.100.99"))
	if err != nil || !matched {
		t.Fatalf("configureHelperPeerMove: matched=%v err=%v", matched, err)
	}
	var moved config.Config
	if _, err := toml.Decode(updated, &moved); err != nil {
		t.Fatal(err)
	}
	if moved.CPTunnel.IranHost != "198.51.100.99" {
		t.Fatalf("Move On Iran iran_host = %q, want 198.51.100.99", moved.CPTunnel.IranHost)
	}

	// Move On Kharej: rotate token + update kharej_host on Iran.
	iranRaw := `[cptunnel]
side = "iran"
method = "xhttp"
iran_host = "198.51.100.10"
kharej_host = "203.0.113.20"
port = 9443
download_port = 9444
token = "` + oldTok + `"
profile = "turbo"
sni = "cdn.example.org"
accept_udp = true
ports = ["443=443"]
`
	var parsed config.Config
	if _, err := toml.Decode(iranRaw, &parsed); err != nil {
		t.Fatal(err)
	}
	if kharejSwitchTable(parsed) != "cptunnel" {
		t.Fatalf("kharejSwitchTable = %q, want cptunnel", kharejSwitchTable(parsed))
	}
	switchedRaw, err := kharejSwitchConfig([]byte(iranRaw), parsed, "203.0.113.77")
	if err != nil {
		t.Fatalf("kharejSwitchConfig: %v", err)
	}
	var switched config.Config
	if _, err := toml.Decode(switchedRaw, &switched); err != nil {
		t.Fatal(err)
	}
	if switched.CPTunnel.KharejHost != "203.0.113.77" || switched.CPTunnel.Token == oldTok {
		t.Fatalf("Move On Kharej failed: host=%q tokenRotated=%v", switched.CPTunnel.KharejHost, switched.CPTunnel.Token != oldTok)
	}

	// MTProxy forward addition on Iran.
	mtBody, err := mtProxyForwardBody([]byte(iranRaw), Tunnel{Name: "cp-demo", Role: "server", Transport: "cptunnel/xhttp"}, "2083=2503", false)
	if err != nil {
		t.Fatalf("mtProxyForwardBody: %v", err)
	}
	if !strings.Contains(mtBody, "2083=2503") {
		t.Fatalf("MTProxy forward missing from rendered config: %s", mtBody)
	}
}
