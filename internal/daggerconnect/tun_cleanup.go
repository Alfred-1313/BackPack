package daggerconnect

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/config"
)

// CleanupTUN removes only this tunnel's generated TUN device, with the local
// address from its configuration. The supplied core can leave persistent TUNs
// behind after stopping; their peer routes otherwise break a later setup.
func CleanupTUN(name string, c config.DaggerConfig) error {
	if c.Flavor != "tun" {
		return nil
	}
	device := TUNInterface(name)
	flags, err := os.ReadFile("/sys/class/net/" + device + "/tun_flags")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(flags)), 0, 32)
	if err != nil || n&1 == 0 {
		return fmt.Errorf("refusing to remove %s: not a TUN interface", device)
	}
	iface, err := net.InterfaceByName(device)
	if err != nil {
		return err
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return err
	}
	local := c.IranTunnelIP
	if c.Role == "client" {
		local = c.KharejTunnelIP
	}
	if !tunOwnsAddress(addrs, local) {
		return fmt.Errorf("refusing to remove %s: its address differs from the tunnel configuration", device)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "ip", "link", "delete", "dev", device).CombinedOutput(); err != nil {
		return fmt.Errorf("remove Dagger TUN %s: %w: %s", device, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func tunOwnsAddress(addrs []net.Addr, local string) bool {
	want, err := netip.ParseAddr(local)
	if err != nil || !want.Is4() || want.IsUnspecified() || want.IsLoopback() || want.IsMulticast() {
		return false
	}
	for _, addr := range addrs {
		prefix, err := netip.ParsePrefix(addr.String())
		if err == nil && prefix.Addr() == want {
			return true
		}
	}
	return false
}
