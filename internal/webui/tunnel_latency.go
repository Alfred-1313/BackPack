package webui

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/peerprobe"
)

func canShowLatency(state string) bool {
	return state == "online" || state == "running" || state == "unknown" || state == "checking-peer"
}

// The challenge goes to the dedicated loopback forward on Iran only.
// On Kharej the same port is the responder itself, which would measure localhost.
func latencyForward(cfg config.Config) (uint16, string) {
	switch {
	case cfg.Dagger.Role == "server" && cfg.Dagger.Flavor != "tun":
		return cfg.Dagger.SetupProbePort, cfg.Dagger.SetupProbeKey
	case cfg.Backhaul.Role == "server" && !cfg.Backhaul.Native && !backhaulpremium.IsTUN(cfg.Backhaul.Mode):
		return cfg.Backhaul.SetupProbePort, cfg.Backhaul.Token
	case cfg.Paqet.Side == "iran":
		return cfg.Paqet.Options.ProbePort, cfg.Paqet.Key
	}
	return 0, ""
}

func observeConfiguredLatency(row *TunnelInfo, cfg config.Config) {
	if cfg.L3.Enabled() {
		if n, ready := tunnelPingCached(row, cfg.L3.Iface, peerHost(cfg.L3.PeerIP)); ready && n >= 0 {
			row.Ping, row.State = n, "online"
		}
		return
	}
	port, key := latencyForward(cfg)
	if port == 0 || key == "" || !canShowLatency(row.State) {
		return
	}
	// A replaced peer must not inherit a former credential's sample.
	id := fmt.Sprintf("forward\x00%s\x00%d\x00%x", row.Name, port, sha256.Sum256([]byte(key)))
	row.latencyKey = id
	n, ready := asyncTunnelProbe(id, func() int {
		elapsed, ok := peerprobe.RoundTrip(context.Background(), port, key)
		if !ok {
			return -1
		}
		return int(elapsed.Round(time.Millisecond).Milliseconds())
	})
	if ready {
		row.Ping = n
	}
}

// A one-shot CLI has no next poll. Wait for its own outstanding probes with
// one shared deadline for the whole batch. Dashboard polls never wait here.
func waitForLatency(rows []TunnelInfo) {
	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()
	for i := range rows {
		row := &rows[i]
		if row.latencyKey == "" || row.Ping >= 0 || !canShowLatency(row.State) {
			continue
		}
		probeMu.Lock()
		entry := probes[row.latencyKey]
		var done chan struct{}
		if entry != nil {
			done = entry.done
		}
		probeMu.Unlock()
		if done == nil {
			continue
		}
		select {
		case <-done:
			probeMu.Lock()
			if time.Since(entry.at) <= probeFresh {
				row.Ping = entry.val
			}
			probeMu.Unlock()
		case <-ctx.Done():
			return
		}
	}
}
