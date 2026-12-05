package daggerconnect

import (
	"net"
	"testing"

	"github.com/backpack/backpack/config"
)

func TestTUNCleanupRequiresTheExactConfiguredAddress(t *testing.T) {
	addrs := []net.Addr{&net.IPNet{IP: net.ParseIP("10.233.203.1"), Mask: net.CIDRMask(32, 32)}}
	for _, tc := range []struct {
		address string
		want    bool
	}{{"10.233.203.1", true}, {"10.233.203.2", false}, {"", false}, {"not-an-ip", false}, {"127.0.0.1", false}, {"0.0.0.0", false}} {
		if got := tunOwnsAddress(addrs, tc.address); got != tc.want {
			t.Errorf("address %q: owns=%v, want %v", tc.address, got, tc.want)
		}
	}
	if tunOwnsAddress(nil, "10.233.203.1") {
		t.Fatal("an unconfigured interface must not be removed")
	}
	if err := CleanupTUN("stream", config.DaggerConfig{Flavor: "tcp"}); err != nil {
		t.Fatal(err)
	}
}
