package manage

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

	// MTProxy is intentionally unsupported on CP-Tunnel (split-path XHTTP).
	if _, err := mtProxyForwardBody([]byte(iranRaw), Tunnel{Name: "cp-demo", Role: "server", Transport: "cptunnel/xhttp"}, "2083=2503", false); err == nil {
		t.Fatal("expected mtProxyForwardBody to reject CP-Tunnel")
	}
}

func TestCPTunnelSpeedUploadOnly(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var sawDownload, sawUpload atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				hdr := make([]byte, len(ctSpeedMagic)+1)
				if _, err := conn.Read(hdr); err != nil {
					return
				}
				if string(hdr[:len(ctSpeedMagic)]) == ctSpeedMagic {
					switch hdr[len(ctSpeedMagic)] {
					case 'D':
						sawDownload.Add(1)
					case 'U':
						sawUpload.Add(1)
					}
				}
				ctServeSpeedOrEcho(&prefixConn{Conn: conn, buf: bytes.NewReader(hdr)})
			}(c)
		}
	}()

	origStages := ctSpeedStages
	ctSpeedStages = []int{2}
	defer func() { ctSpeedStages = origStages }()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := ctSpeedUpload(ctx, func() (net.Conn, error) {
		return net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	})
	if err != nil {
		t.Fatalf("ctSpeedUpload: %v", err)
	}
	if sawDownload.Load() != 0 {
		t.Fatalf("expected 0 download speed streams, saw %d", sawDownload.Load())
	}
	if sawUpload.Load() == 0 {
		t.Fatal("expected upload speed streams to run")
	}
	if res.download != 0 || res.downloadPeak != 0 {
		t.Fatalf("expected zero download rate, got down=%.2f peak=%.2f", res.download, res.downloadPeak)
	}
	if res.upload <= 0 || res.uploadStreams != 2 {
		t.Fatalf("expected positive upload rate with 2 streams, got %+v", res)
	}

	row := ConnTestResult{
		Kind: "direct", Transport: "cptunnel-xhttp", Status: ctOK,
		OK: 60, Tried: 60, Total: 60, RTTms: 48,
	}
	ctPutSpeed(&row, res)
	if row.Mbps != 0 || row.UploadMbps <= 0 || row.SpeedStreams != 2 {
		t.Fatalf("unexpected row after ctPutSpeed: %+v", row)
	}
	tbl := ConnTestTable([]ConnTestResult{row})
	if !strings.Contains(tbl, "upload only") {
		t.Fatalf("ConnTestTable missing upload-only label:\n%s", tbl)
	}
	termRow := ctTerminalColumns(&row, 120)
	if !strings.Contains(termRow, "- / ") {
		t.Fatalf("ctTerminalColumns missing '- / <up>' formatting: %q", termRow)
	}
	best := ctComputeBest([]ConnTestResult{row}, []*connTestCase{{kind: "direct", tr: "cptunnel-xhttp", rtts: []time.Duration{48 * time.Millisecond}}}, 1500, t.TempDir())
	if best.Transport != "direct cptunnel-xhttp" || best.Mbps != 0 || best.UploadMbps <= 0 || best.BDPKB <= 0 {
		t.Fatalf("unexpected upload-only best: %+v", best)
	}
	bestTbl := ConnTestBestTable(best)
	if !strings.Contains(bestTbl, "upload only") || strings.Contains(bestTbl, "Download ") {
		t.Fatalf("ConnTestBestTable should show upload-only without Download row:\n%s", bestTbl)
	}
}

type prefixConn struct {
	net.Conn
	buf *bytes.Reader
}

func (p *prefixConn) Read(b []byte) (int, error) {
	if p.buf.Len() > 0 {
		return p.buf.Read(b)
	}
	return p.Conn.Read(b)
}
