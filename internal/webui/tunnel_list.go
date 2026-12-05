package webui

import (
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/manage"
)

// Discover cards synchronously from configuration. Slow engine/peer checks
// refresh their readings in the background and cannot hide the whole list.
type tunnelList struct {
	mu   sync.Mutex
	rows map[string]TunnelInfo
	busy bool
	at   time.Time
}

func tunnelIdentity(t TunnelInfo) string {
	if t.RoutedID != "" {
		return t.RoutedID
	}
	return t.Name
}

func (list *tunnelList) poll(discovered []TunnelInfo, read func() []TunnelInfo) []TunnelInfo {
	list.mu.Lock()
	defer list.mu.Unlock()
	result := make([]TunnelInfo, 0, len(discovered))
	for _, t := range discovered {
		if cached, ok := list.rows[tunnelIdentity(t)]; ok && cached.Transport == t.Transport && cached.Addr == t.Addr {
			result = append(result, cached)
		} else {
			result = append(result, t)
		}
	}
	if !list.busy && time.Since(list.at) >= 850*time.Millisecond {
		list.busy = true
		go func() {
			fresh := read()
			rows := make(map[string]TunnelInfo, len(fresh))
			for _, t := range fresh {
				rows[tunnelIdentity(t)] = t
			}
			list.mu.Lock()
			list.rows, list.at, list.busy = rows, time.Now(), false
			list.mu.Unlock()
		}()
	}
	return result
}

func discoverTunnelCards() []TunnelInfo {
	native := manage.List()
	rows := make([]TunnelInfo, 0, len(native))
	for _, t := range native {
		info := TunnelInfo{Name: t.Name, Role: t.Role, Transport: t.Transport, Addr: t.Addr,
			Ports: strings.Join(t.Ports, ", "), State: "unknown", Ping: -1, Unrunnable: t.Unrunnable,
			MTProxy: mtProxyEligible(t)}
		info.Direction, info.Carrier = manage.TunnelDirection(t), manage.TunnelCarrier(t)
		rows = append(rows, info)
	}
	for _, t := range readRoutedInventory() {
		if !t.registered {
			t.info.State = "unregistered"
		} else {
			t.info.State = "unknown"
		}
		rows = append(rows, t.info)
	}
	return rows
}
