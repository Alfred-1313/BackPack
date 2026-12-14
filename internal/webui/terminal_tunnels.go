package webui

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/metrics"
	"github.com/backpack/backpack/internal/pengutunnel"
)

// LocalTunnelReadings uses the panel's local telemetry without reconciling
// firewall rules or enforcing quotas from the terminal.
func LocalTunnelReadings() []TunnelInfo {
	rows := append(gatherTunnels(nil), LocalRoutedReadings()...)
	for i := range rows {
		row := &rows[i]
		var peer string
		if row.RoutedID == "" {
			device, target := terminalExternalDevice(row.Name)
			if device != "" {
				row.Interface, peer = device, target
			}
		}
		switch row.State {
		case "running", "online", "checking-peer", "unknown", "offline":
			if peer != "" && row.Ping < 0 {
				if ping, ready := tunnelPingCached(row.Interface, peer); ready && ping >= 0 {
					row.Ping = ping
				}
			}
			if row.BytesTotal == "" && !row.HasInterfaceTraffic && row.Interface != "" {
				readTerminalInterface(row)
			}
		}
	}
	return rows
}

// LocalRoutedReadings also serves the non-interactive tunnel commands.
func LocalRoutedReadings() []TunnelInfo {
	return collectRoutedTunnels(nil, readRoutedInventory(), manage.Systemctl, serviceSince, false)
}

// The engine-owned devices carry only their own tunnel. Physical interfaces
// used by raw carriers must never be treated as per-tunnel counters.
func terminalExternalDevice(name string) (device, peer string) {
	cfg, err := manage.LoadTunnelConfig(name)
	if err != nil {
		return "", ""
	}
	switch {
	case cfg.Matrix.Present():
		if len(cfg.Matrix.Peers) == 1 {
			peer = cfg.Matrix.Peers[0].IP
		}
		device = matrix.Iface(name)
	case cfg.Dagger.Flavor == "tun" && cfg.Dagger.Present():
		device, peer = daggerconnect.TUNInterface(name), cfg.Dagger.KharejTunnelIP
		if cfg.Dagger.Role == "client" {
			peer = cfg.Dagger.IranTunnelIP
		}
	case cfg.Pengu.Present():
		if mode, ok := pengutunnel.Find(cfg.Pengu.Mode); ok && mode.TUN {
			device, peer = pengutunnel.DeviceName(name), cfg.Pengu.KharejTunnel
			if cfg.Pengu.Side == "kharej" {
				peer = cfg.Pengu.IranTunnel
			}
		}
	case cfg.Backhaul.Present() && !cfg.Backhaul.Native && backhaulpremium.IsTUN(cfg.Backhaul.Mode):
		device, peer = backhaulpremium.DeviceName(name), cfg.Backhaul.KharejTunnel
		if cfg.Backhaul.Role == "client" {
			peer = cfg.Backhaul.IranTunnel
		}
	}
	if prefix, err := netip.ParsePrefix(peer); err == nil {
		peer = prefix.Addr().String()
	}
	return device, peer
}

func readTerminalInterface(row *TunnelInfo) {
	root := os.DirFS("/sys/class/net")
	in, out, ok := routedInterfaceTraffic(root, row.Interface)
	if !ok {
		return
	}
	index, err := os.ReadFile(filepath.Join("/sys/class/net", row.Interface, "ifindex"))
	if err != nil {
		return
	}
	snap := metrics.Snapshot{Taken: time.Now(), BytesIn: in, BytesOut: out}
	row.InBytes, row.OutBytes, row.TotalBytes = in, out, in+out
	row.HasInterfaceTraffic = true
	row.TrafficTaken = snap.Taken
	row.Rates = rates.sample("terminal:"+row.Interface+":"+strings.TrimSpace(string(index)), snap)
}

// TerminalRoutedAction resolves the same installed instance as the panel.
func TerminalRoutedAction(id, action string) error {
	t, ok := configuredRoutedTunnel(id)
	if !ok {
		return fmt.Errorf("no routed tunnel %q", id)
	}
	if action == "logs" {
		return manage.FollowLog(t.unit)
	}
	return performRoutedAction(context.Background(), t, action)
}

// TerminalRoutedTunnels lists saved instances without polling telemetry.
func TerminalRoutedTunnels() []TunnelInfo {
	inventory := readRoutedInventory()
	rows := make([]TunnelInfo, 0, len(inventory))
	for _, tunnel := range inventory {
		rows = append(rows, tunnel.info)
	}
	return rows
}

// TerminalPeerPing is a public-path measurement, separate from tunnel RTT.
func TerminalPeerPing(row TunnelInfo) int {
	if row.State != "online" || row.PeerIP == "" || row.Interface != "" ||
		strings.HasPrefix(row.Transport, "omni-") || strings.HasPrefix(row.Transport, "gost-direct") {
		return -1
	}
	ping, _ := asyncTunnelProbe("terminal-icmp\x00"+row.PeerIP, func() int { return icmpPing(row.PeerIP) })
	return ping
}
