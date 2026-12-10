package paqetcore

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/peerprobe"
	"github.com/backpack/backpack/internal/utils/network"
)

func TestPaqetPeerProbeRequiresTheNewKey(t *testing.T) {
	near := sample()
	near.Key = strings.Repeat("1a", 32)
	port, err := peerprobe.NewPort()
	if err != nil {
		t.Fatal(err)
	}
	near.Options.ProbePort = port
	closeProbe, err := peerprobe.Serve(port, near.Key)
	if err != nil {
		t.Fatal(err)
	}
	defer closeProbe()

	if !peerprobe.Verify(context.Background(), port, near.Key) {
		t.Fatal("the new peer did not answer the challenge")
	}
	near.Key = strings.Repeat("2b", 32)
	if peerprobe.Verify(context.Background(), port, near.Key) {
		t.Fatal("the previous key must not confirm the connection")
	}
}

func TestPaqetPeerProbeForwardIsLoopbackOnly(t *testing.T) {
	c := sample()
	c.Key = strings.Repeat("1a", 32)
	c.Options.ProbePort = 45542
	raw, err := Build(c, &network.PckPath{
		Iface: "eth0", LocalIP: net.ParseIP(c.IranHost),
		NextHop: net.HardwareAddr{2, 0, 0, 0, 0, 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	var result struct{ Forward []Forward }
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	const probe = "127.0.0.1:45542"
	if len(result.Forward) != 3 || result.Forward[2] != (Forward{Listen: probe, Target: probe, Protocol: "tcp"}) {
		t.Fatalf("Paqet health forward did not stay on loopback: %+v", result.Forward)
	}
	c.Ports = append(c.Ports, "45542=443")
	if Validate(c) == nil {
		t.Fatal("a user-defined forward must not share the health port")
	}
}
