package wattunnelcore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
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
		!strings.Contains(iran, "tls-cert: ") || !strings.Contains(iran, "  - 8400:8401\n") || strings.Contains(iran, c.Token) {
		t.Fatalf("Iran config: %v\n%s", err, iran)
	}
	c.Side = "kharej"
	peer, err := Build(t.TempDir(), c, "")
	cert, _, certErr := tlsIdentity(c.Token)
	pin := sha256.Sum256(cert)
	if err != nil || certErr != nil || !strings.Contains(peer, "peer: 192.0.2.1:4444\n") ||
		!strings.Contains(peer, "tls-pin: "+hex.EncodeToString(pin[:])) || !strings.HasSuffix(peer, "ports:\n  - 8401\n") {
		t.Fatalf("Kharej config: %v (%v)\n%s", err, certErr, peer)
	}
	c.Ports = []string{"4444=8401"}
	if err := Validate(c); err == nil {
		t.Fatal("reverse forwarding port overlaps the Iran listener")
	}
}

func TestWatTunnelLoopback(t *testing.T) {
	binary := os.Getenv("BP_WATTUN_TEST_BINARY")
	if binary == "" {
		t.Skip("set BP_WATTUN_TEST_BINARY to a verified WatTunnel binary")
	}
	for _, method := range []string{"grpc", "h2c"} {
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
