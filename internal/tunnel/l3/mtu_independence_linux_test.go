//go:build linux

package l3

import (
	"net"
	"os"
	"testing"

	"github.com/backpack/backpack/config"
	"github.com/sirupsen/logrus"
)

// Run in a disposable network namespace, e.g. unshare -n, as root.
func TestNativeInterfaceMTUIndependence(t *testing.T) {
	if os.Getenv("BACKPACK_MTU_ISOLATED") != "1" {
		t.Skip("requires a disposable network namespace")
	}
	if os.Geteuid() != 0 {
		t.Fatal("root required")
	}
	auto := false
	makeDevice := func(name, local, peer string, mtu int) packetDevice {
		t.Helper()
		cfg, err := ConfigFromTable(config.L3Config{Mode: "dial", Carrier: "xdi", Addr: "192.0.2.1:9321", Token: "test-token-dedicated", Iface: name, LocalIP: local, PeerIP: peer, MTU: mtu, AutoMTU: &auto})
		if err != nil {
			t.Fatal(err)
		}
		d, err := openDevice(deviceSpec{Name: cfg.Iface, LocalIP: cfg.LocalIP, PeerIP: cfg.PeerIP, MTU: cfg.MTU, Log: logrus.New()})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	a := makeDevice("bp-mtu-a", "10.99.0.1/30", "10.99.0.2", 1200)
	defer func() { a.Close() }()
	b := makeDevice("bp-mtu-b", "10.99.0.5/30", "10.99.0.6", 1360)
	defer b.Close()
	assertMTU := func(name string, want int) {
		t.Helper()
		dev, err := net.InterfaceByName(name)
		if err != nil {
			t.Fatal(err)
		}
		if dev.MTU != want {
			t.Fatalf("%s MTU %d, want %d", name, dev.MTU, want)
		}
	}
	assertMTU("bp-mtu-a", 1200)
	assertMTU("bp-mtu-b", 1360)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a = makeDevice("bp-mtu-a", "10.99.0.1/30", "10.99.0.2", 1280)
	assertMTU("bp-mtu-a", 1280)
	assertMTU("bp-mtu-b", 1360)
	t.Log("independent Linux TUN interfaces: 1200/1360, after recreation 1280/1360")
}
