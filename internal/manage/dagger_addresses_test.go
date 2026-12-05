package manage

import (
	"context"
	"net/netip"
	"testing"

	"github.com/backpack/backpack/config"
)

func TestDaggerTUNDefaultSetupDefersWithAutomaticAddresses(t *testing.T) {
	old := linkHost
	linkHost = func() string { return "192.0.2.8" }
	t.Cleanup(func() { linkHost = old })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, err := CreateDaggerWithSetup(ctx, ctx, DaggerForm{Name: "dagger-automatic-fixture", Transport: "tun",
		License: "fixture-private-key", SetupFamily: "ipv4", TUNProfile: "gre"})
	if err != nil || !out.Setup.Pending || out.Setup.Kind != "direct" {
		t.Fatalf("default TUN setup must reach peer setup without manual addresses: %+v, %v", out, err)
	}
}

func TestDaggerTUNAllocatesAddressesOnlyWhenBothAreEmpty(t *testing.T) {
	c := config.DaggerConfig{License: "fixture-private-key"}
	if err := daggerTUNAddresses("dagger-default-addresses", &c); err != nil {
		t.Fatal(err)
	}
	near, a := netip.ParseAddr(c.IranTunnelIP)
	far, b := netip.ParseAddr(c.KharejTunnelIP)
	reserved := netip.MustParsePrefix("198.18.0.0/15")
	if a != nil || b != nil || !near.Is4() || !far.Is4() || near == far ||
		!reserved.Contains(near) || !reserved.Contains(far) || !netip.PrefixFrom(near, 30).Contains(far) {
		t.Fatalf("invalid automatic pair: %q, %q", c.IranTunnelIP, c.KharejTunnelIP)
	}
	manual := config.DaggerConfig{IranTunnelIP: "10.233.220.1", KharejTunnelIP: "10.233.220.2"}
	if err := daggerTUNAddresses("manual", &manual); err != nil || manual.IranTunnelIP != "10.233.220.1" || manual.KharejTunnelIP != "10.233.220.2" {
		t.Fatalf("explicit addresses changed: %+v, %v", manual, err)
	}
	for _, partial := range []config.DaggerConfig{{IranTunnelIP: "10.233.220.1"}, {KharejTunnelIP: "10.233.220.2"}} {
		if err := daggerTUNAddresses("partial", &partial); err == nil {
			t.Fatal("a partial explicit pair must be corrected instead of silently replaced")
		}
	}
}
