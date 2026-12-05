//go:build linux

package daggerconnect

import (
	"net"
	"net/netip"
	"os"
	"os/exec"
	"testing"

	"github.com/backpack/backpack/config"
)

func TestTUNCleanupRemovesOnlyItsOwnedPersistentDevice(t *testing.T) {
	if os.Getenv("BACKPACK_TEST_TUN_CLEANUP") != "1" || os.Geteuid() != 0 {
		t.Skip("explicit root-run fixture with one temporary TUN device")
	}
	const name = "backpack-qa-cleanup-fixture"
	device := TUNInterface(name)
	if _, err := net.InterfaceByName(device); err == nil {
		t.Fatal("fixture device already exists; refusing to reuse it")
	}
	block := netip.MustParsePrefix("10.234.254.0/30")
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range addrs {
		if p, err := netip.ParsePrefix(addr.String()); err == nil && (p.Contains(block.Addr()) || block.Contains(p.Addr())) {
			t.Skip("fixture address overlaps an existing interface")
		}
	}
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("ip", args...).CombinedOutput(); err != nil {
			t.Fatalf("ip %v: %v: %s", args, err, out)
		}
	}
	run("tuntap", "add", "dev", device, "mode", "tun")
	t.Cleanup(func() { _ = exec.Command("ip", "link", "delete", "dev", device).Run() })
	run("addr", "add", "10.234.254.1/30", "dev", device)
	c := config.DaggerConfig{Flavor: "tun", Role: "server", IranTunnelIP: "10.234.254.2"}
	if err := CleanupTUN(name, c); err == nil {
		t.Fatal("must refuse a device whose address belongs to another configuration")
	}
	if _, err := net.InterfaceByName(device); err != nil {
		t.Fatal("a refused cleanup removed the device")
	}
	c.IranTunnelIP = "10.234.254.1"
	if err := CleanupTUN(name, c); err != nil {
		t.Fatal(err)
	}
	if _, err := net.InterfaceByName(device); err == nil {
		t.Fatal("the persistent TUN and its route remain after cleanup")
	}
}
