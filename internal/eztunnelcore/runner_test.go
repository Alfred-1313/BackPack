package eztunnelcore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/backpack/backpack/config"
)

func TestParallaxConfig(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	c := config.EZTunnelConfig{Side: "iran", Direction: "reverse", Method: "packet",
		IranHost: "2001:db8::1", Port: 8443, Token: key, Profile: "turbo", Lanes: 5,
		Ports: []string{"5001=6001", "udp:[::1]:5002=[::1]:6002"}}
	build := func() nativeConfig {
		t.Helper()
		raw, err := Build(c)
		if err != nil {
			t.Fatal(err)
		}
		var cfg nativeConfig
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	server := build()
	if len(server.Listeners) != 1 || len(server.Listeners[0].Maps) != 2 ||
		server.ServerDials || server.TunnelKey != key || server.Listeners[0].Address != "[::]:8443" {
		t.Fatalf("incorrect Iran listener for reverse tunnel")
	}
	if got := server.Listeners[0].Maps[0]; got != (Forward{"tcp", "0.0.0.0:5001", "127.0.0.1:6001"}) {
		t.Fatalf("incorrect default forwarding: %+v", got)
	}
	c.Side = "kharej"
	peer := build()
	if peer.Mode != "client" || len(peer.Paths) != 1 || peer.Paths[0].Address != "[2001:db8::1]:8443" ||
		peer.Paths[0].Pool != 3 || peer.Paths[0].Parallax.Lanes != 5 ||
		len(peer.Targets) != 2 || peer.Targets[1] != "[::1]:6002" || len(peer.Paths[0].Maps) != 0 {
		t.Fatal("incorrect Kharej dialer or target restrictions")
	}
	c.Ports = []string{"8443=6001"}
	if err := Validate(c); err == nil {
		t.Fatal("accepted a forward overlapping the tunnel listener")
	}
}

func TestParallaxTraffic(t *testing.T) {
	binary := os.Getenv("BP_EZTUNNEL_TEST_BINARY")
	if binary == "" {
		t.Skip("set BP_EZTUNNEL_TEST_BINARY to the verified EZTunnel executable")
	}
	for _, method := range []string{"stream", "packet"} {
		for _, direction := range []string{"direct", "reverse"} {
			t.Run(method+"/"+direction, func(t *testing.T) {
				testTraffic(t, binary, method, direction)
			})
		}
	}
}

func testTraffic(t *testing.T, binary, method, direction string) {
	listen := func() *net.TCPListener {
		t.Helper()
		l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	echo, forward, carrier := listen(), listen(), listen()
	port := uint16(carrier.Addr().(*net.TCPAddr).Port)
	target := echo.Addr().String()
	address := forward.Addr().String()
	udp, err := net.ListenPacket("udp4", target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { udp.Close() })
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
	go func() {
		buf := make([]byte, 2048)
		for {
			n, peer, err := udp.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = udp.WriteTo(buf[:n], peer)
		}
	}()
	carrier.Close()
	forward.Close()
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	c := config.EZTunnelConfig{Direction: direction, Method: method,
		IranHost: "127.0.0.1", KharejHost: "127.0.0.1", Port: port,
		Token: key, Profile: "balance", Ports: []string{address + "=" + target}, AcceptUDP: true}
	if method == "packet" {
		c.Lanes = 3
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, side := range []string{"kharej", "iran"} {
		c.Side = side
		body, err := Build(c)
		if err != nil {
			t.Fatal(err)
		}
		work := t.TempDir()
		file := filepath.Join(work, "ez.json")
		if err := os.WriteFile(file, body, 0600); err != nil {
			t.Fatal(err)
		}
		var log bytes.Buffer
		cmd := exec.CommandContext(ctx, binary, "--config", file)
		cmd.Dir, cmd.Stdout, cmd.Stderr = work, &log, &log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			if t.Failed() {
				t.Logf("%s engine: %s", side, log.String())
			}
		})
	}
	for _, network := range []string{"tcp", "udp"} {
		want := []byte(fmt.Sprintf("authenticated %s/%s %s test payload", method, direction, network))
		ok := false
		for ctx.Err() == nil {
			conn, err := net.DialTimeout(network, address, 200*time.Millisecond)
			if err == nil {
				_ = conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
				_, werr := conn.Write(want)
				got := make([]byte, len(want))
				_, rerr := io.ReadFull(conn, got)
				conn.Close()
				if werr == nil && rerr == nil && bytes.Equal(got, want) {
					ok = true
					break
				}
			}
			time.Sleep(150 * time.Millisecond)
		}
		if !ok {
			t.Fatalf("%s echo did not pass through Parallax", network)
		}
	}
}
