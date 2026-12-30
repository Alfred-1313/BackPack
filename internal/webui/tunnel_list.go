package webui

import (
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/omni"
)

// Discover cards synchronously from configuration. Slow engine/peer checks
// refresh their readings in the background and cannot hide the whole list.
type tunnelList struct {
	mu         sync.Mutex
	rows       map[string]TunnelInfo
	busy       bool
	at         time.Time
	generation uint64
}

func invalidateTunnelReadCaches() {
	unitMetricsCache.Forget()
	routedUnitQueryCache.Forget()
	tunnelHealthCache.Forget()
	invalidateGostTrafficCache()
}

func (list *tunnelList) invalidate() {
	list.mu.Lock()
	list.at = time.Time{}
	list.generation++
	list.mu.Unlock()
	invalidateTunnelReadCaches()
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
		if t.State == "waiting-peer" || t.State == "setup-failed" {
			result = append(result, t)
			continue
		}
		if cached, ok := list.rows[tunnelIdentity(t)]; ok && cached.Transport == t.Transport && cached.Role == t.Role && cached.Addr == t.Addr {
			// Legacy bot relay ports are recognized only after reading the full
			// config. Do not replace those details with the lightweight scan.
			if !cached.BotRelay || t.BotRelay {
				cached.Ports, cached.BotRelay, cached.BotRelayPort = t.Ports, t.BotRelay, t.BotRelayPort
			}
			cached.Unrunnable, cached.MTProxy = t.Unrunnable, t.MTProxy
			result = append(result, cached)
		} else {
			result = append(result, t)
		}
	}
	if !list.busy && time.Since(list.at) >= 850*time.Millisecond {
		list.busy = true
		generation := list.generation
		go func() {
			fresh := read()
			rows := make(map[string]TunnelInfo, len(fresh))
			for _, t := range fresh {
				rows[tunnelIdentity(t)] = t
			}
			list.mu.Lock()
			if generation == list.generation {
				list.rows, list.at = rows, time.Now()
			}
			list.busy = false
			list.mu.Unlock()
		}()
	}
	return result
}

func discoverTunnelCards() []TunnelInfo {
	pending := manage.PendingPeerSetups()
	native := manage.List()
	rows := make([]TunnelInfo, 0, len(native))
	for _, t := range native {
		ports, relayPort, relay := splitBotRelay(t.Ports, "")
		info := TunnelInfo{Name: t.Name, Role: t.Role, Transport: t.Transport, Addr: t.Addr,
			PeerIP: cardPeerIP(t.PeerAddr), TunnelPort: tunnelPortOf(t.Addr),
			Ports: ports, State: "checking", Ping: -1, Unrunnable: t.Unrunnable,
			MTProxy: mtProxyEligible(t), BotRelay: relay, BotRelayPort: relayPort}
		info.Direction, info.Carrier = manage.TunnelDirection(t), manage.TunnelCarrier(t)
		rows = append(rows, info)
	}
	for _, t := range readRoutedInventory() {
		if !t.registered {
			t.info.State = "unregistered"
		} else {
			t.info.State = "checking"
		}
		rows = append(rows, t.info)
	}
	return includePendingPeerCards(rows, pending)
}

func includePendingPeerCards(rows []TunnelInfo, pending []manage.PendingPeerSetup) []TunnelInfo {
	configured := make(map[string]bool, len(rows))
	for _, t := range rows {
		configured[t.Name] = true
	}
	for _, p := range pending {
		if configured[p.Name] {
			continue
		}
		state := "waiting-peer"
		if p.Failed {
			state = "setup-failed"
		}
		carrier := strings.TrimPrefix(strings.TrimPrefix(p.Transport, "l3/"), "omni-")
		if mode, ok := strings.CutPrefix(p.Transport, "omni-"); ok {
			carrier = omni.Label(mode)
		}
		var preset string
		if p.Preset != "" {
			preset = manage.PresetValueLabel(p.Preset)
		}
		rows = append(rows, TunnelInfo{Name: p.Name, Role: "iran", Direction: p.Direction, Transport: p.Transport,
			Carrier: carrier, Ports: p.Ports, Preset: preset, State: state, Ping: -1})
	}
	return rows
}
