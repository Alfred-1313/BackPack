package wattunnelcore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/backpack/backpack/config"
)

func TestWatTunnelConfig(t *testing.T) {
	c := config.WatTunnelConfig{Side: "iran", Direction: "reverse", Method: "grpc", IranHost: "192.0.2.1",
		Port: 4444, Token: strings.Repeat("1", 64), Profile: "turbo", Ports: []string{"8400=8401"}}
	iran, err := Build(t.TempDir(), c, "127.0.0.1:19750")
	if err != nil || !strings.Contains(iran, "reverse: true\n") || !strings.Contains(iran, "listen: 0.0.0.0:4444\n") ||
		!strings.Contains(iran, "tls-cert: ") || !strings.Contains(iran, "  - 8400:8401/tcp\n") || strings.Contains(iran, c.Token) {
		t.Fatalf("Iran config: %v\n%s", err, iran)
	}
	c.Side = "kharej"
	peer, err := Build(t.TempDir(), c, "")
	cert, _, certErr := tlsIdentity(c.Token)
	pin := sha256.Sum256(cert)
	if err != nil || certErr != nil || !strings.Contains(peer, "peer: 192.0.2.1:4444\n") ||
		!strings.Contains(peer, "tls-pin: "+hex.EncodeToString(pin[:])) || !strings.HasSuffix(peer, "ports:\n  - 8401/tcp\n") {
		t.Fatalf("Kharej config: %v (%v)\n%s", err, certErr, peer)
	}
	c.Ports = []string{"4444=8401"}
	if err := Validate(c); err == nil {
		t.Fatal("reverse forwarding port overlaps the Iran listener")
	}
}

func TestWatTunnelNativeMetrics(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires private /run in the isolated fixture")
	}
	name := "wat-native-metrics"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"alive":true,"bytes_in_total":12345,"bytes_out_total":6789,"rtt_ms":58.4}`)
	}))
	defer server.Close()
	path := statePath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	if err := os.WriteFile(path, []byte(strings.TrimPrefix(server.URL, "http://")), 0600); err != nil {
		t.Fatal(err)
	}
	status, err := ReadStatus(name)
	if err != nil || !status.Alive || status.BytesIn != 12345 || status.BytesOut != 6789 || status.RTT != 58.4 {
		t.Fatalf("native counters or authenticated state lost: %+v %v", status, err)
	}
	if err := os.WriteFile(path, []byte("192.0.2.1:80"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStatus(name); err == nil {
		t.Fatal("accepted a metrics address outside loopback")
	}
}

func TestWatTunnelLoopback(t *testing.T) {
	binary := os.Getenv("BP_WATTUN_TEST_BINARY")
	if binary == "" {
		t.Skip("set BP_WATTUN_TEST_BINARY to a verified WatTunnel binary")
	}
	for _, method := range []string{"grpc", "h2c", "tcp", "tls", "ws", "wss", "h2", "udp"} {
		for _, direction := range []string{"direct", "reverse"} {
			t.Run(method+"/"+direction, func(t *testing.T) {
				testWatTunnelLoopback(t, binary, method, direction)
			})
		}
	}
}

func testWatTunnelLoopback(t *testing.T, binary, method, direction string) {
	listen := func() *net.TCPListener {
		t.Helper()
		l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	echo, forwarding, transport := listen(), listen(), listen()
	port := uint16(transport.Addr().(*net.TCPAddr).Port)
	mapping := fmt.Sprintf("%d=%d", forwarding.Addr().(*net.TCPAddr).Port, echo.Addr().(*net.TCPAddr).Port)
	address := forwarding.Addr().String()
	transport.Close()
	forwarding.Close()
	go func() {
		for {
			conn, err := echo.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	c := config.WatTunnelConfig{Direction: direction, Method: method, IranHost: "127.0.0.1", KharejHost: "127.0.0.1",
		Port: port, Token: strings.Repeat("1", 64), Profile: "balance", Ports: []string{mapping}}
	for _, side := range []string{"kharej", "iran"} {
		c.Side = side
		work := t.TempDir()
		body, err := Build(work, c, "")
		if err != nil {
			t.Fatal(err)
		}
		body = strings.ReplaceAll(body, "listen: 0.0.0.0:", "listen: 127.0.0.1:")
		if side == "iran" {
			body += "bind: 127.0.0.1\n"
		}
		file := filepath.Join(work, "wattunnel.yml")
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		var log bytes.Buffer
		cmd := exec.Command(binary, "-config", file)
		cmd.Dir, cmd.Stdout, cmd.Stderr = work, &log, &log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			if t.Failed() {
				t.Logf("%s output: %s", side, log.String())
			}
		})
	}
	want := bytes.Repeat([]byte("WatTunnel test payload\n"), 256)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", address, 250*time.Millisecond)
		if err == nil {
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			got := make([]byte, len(want))
			_, writeErr := conn.Write(want)
			_, readErr := io.ReadFull(conn, got)
			conn.Close()
			if writeErr == nil && readErr == nil && bytes.Equal(got, want) {
				return
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("no payload passed through the WatTunnel service on port %s", strconv.Itoa(int(port)))
}

func TestAllWatTunnelCarrierConfigs(t *testing.T) {
	if len(Options()) != 26 {
		t.Fatal("WatTunnel 4.1.1 has 26 native carriers")
	}
	reverseCount := 0
	for _, option := range Options() {
		method := strings.TrimPrefix(option.ID, Prefix)
		if option.Reverse {
			reverseCount++
		}
		for _, direction := range []string{"direct", "reverse"} {
			c := config.WatTunnelConfig{Side: "iran", Direction: direction, Method: method, IranHost: "192.0.2.1",
				KharejHost: "198.51.100.2", Token: strings.Repeat("ab", 32), Profile: "balance", Ports: []string{"8080=9090"}, AcceptUDP: true}
			if option.Port {
				c.Port = 44123
			}
			if direction == "reverse" && !option.Reverse {
				if Validate(c) == nil {
					t.Errorf("%s offered unsupported Reverse", method)
				}
				continue
			}
			for _, side := range []string{"iran", "kharej"} {
				c.Side = side
				body, err := Build(t.TempDir(), c, "")
				if err != nil {
					t.Fatalf("%s %s %s: %v", method, direction, side, err)
				}
				if strings.Contains(body, c.Token) || !strings.Contains(body, "/udp") || !strings.Contains(body, "/tcp") {
					t.Fatal("secret exposed or forward protocol lost")
				}
				if !option.Port && strings.Contains(body, "listen:") {
					t.Fatalf("raw carrier %s bound a transport port", method)
				}
			}
		}
	}
	if reverseCount != 9 {
		t.Fatalf("got %d Reverse carriers", reverseCount)
	}
}

func TestWatTunnelForwardAndCarrierBounds(t *testing.T) {
	base := config.WatTunnelConfig{Side: "iran", Direction: "reverse", Method: "udp", IranHost: "192.0.2.1",
		Port: 4444, Token: strings.Repeat("1", 64), Profile: "turbo", Ports: []string{"8080"}}
	for _, test := range []struct {
		name      string
		edit      func(*config.WatTunnelConfig)
		wantError bool
	}{
		{"explicit protocols share a number", func(c *config.WatTunnelConfig) { c.Ports = []string{"tcp:8080", "udp:8080"} }, false},
		{"UDP expansion overlaps explicit UDP", func(c *config.WatTunnelConfig) { c.AcceptUDP = true; c.Ports = []string{"8080", "udp:8080"} }, true},
		{"UDP expansion overlaps control port", func(c *config.WatTunnelConfig) { c.AcceptUDP = true; c.Ports = []string{"4444"} }, true},
		{"TCP may share UDP control number", func(c *config.WatTunnelConfig) { c.Ports = []string{"tcp:4444"} }, false},
		{"carrier name must be native", func(c *config.WatTunnelConfig) { c.Method = "wattunnel-udp" }, true},
		{"canonical duplicate", func(c *config.WatTunnelConfig) { c.Ports = []string{"08080", "8080"} }, true},
		{"raw port rejected", func(c *config.WatTunnelConfig) { c.Method = "icmp"; c.KharejHost = "198.51.100.2" }, true},
		{"raw requires discovered peer", func(c *config.WatTunnelConfig) { c.Method = "icmp"; c.Port = 0 }, true},
		{"native datagram MTU limit", func(c *config.WatTunnelConfig) { c.MTU = 1401 }, true},
		{"shape MTU limit", func(c *config.WatTunnelConfig) {
			c.Direction = "direct"
			c.Method = "dnscrypt-udp"
			c.KharejHost = "198.51.100.2"
			c.MTU = 1327
		}, true},
		{"Spray bounded range", func(c *config.WatTunnelConfig) {
			c.Direction = "direct"
			c.Method = "spray"
			c.KharejHost = "198.51.100.2"
			c.PortEnd = c.Port + 127
		}, false},
		{"Spray excessive range", func(c *config.WatTunnelConfig) {
			c.Direction = "direct"
			c.Method = "spray"
			c.KharejHost = "198.51.100.2"
			c.PortEnd = c.Port + 128
		}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := base
			test.edit(&c)
			if err := Validate(c); (err != nil) != test.wantError {
				t.Fatalf("Validate error = %v", err)
			}
		})
	}
}
