package webui

import (
	"context"
	"fmt"
	"maps"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/gostdirect"
)

const gostTrafficTable = "inet backpack_gost"
const gostTrafficCacheTTL = 3 * time.Second

var (
	gostTrafficMu       sync.Mutex
	gostTrafficCacheKey string
	gostTrafficCacheAt  time.Time
	gostTrafficCache    map[string]gostReading
)

func invalidateGostTrafficCache() {
	gostTrafficMu.Lock()
	gostTrafficCacheAt = time.Time{}
	gostTrafficCache = nil
	gostTrafficMu.Unlock()
}

type gostReading struct {
	config gostdirect.StatusConfig
	rx, tx uint64
	err    error
}

func gostCounterNames(c gostdirect.StatusConfig, name string) (string, string) {
	return "rx_" + name + "_" + c.Generation, "tx_" + name + "_" + c.Generation
}

// Rules only count the GOST relay's TCP traffic. They never accept, drop or
// redirect packets. Named counters survive panel and tunnel service restarts.
func gostCounterRules(name string, c gostdirect.StatusConfig) []string {
	rx, tx := gostCounterNames(c, name)
	var incoming, outgoing string
	if c.Role == "iran" {
		host, port, _ := net.SplitHostPort(c.Endpoint)
		if net.ParseIP(host).To4() == nil {
			return nil
		}
		incoming = "ip saddr " + host + " tcp sport " + port
		outgoing = "ip daddr " + host + " tcp dport " + port
	} else {
		incoming = "tcp dport " + c.ListenerPort
		outgoing = "tcp sport " + c.ListenerPort
	}
	return []string{
		fmt.Sprintf("add rule %s rx %s counter name %q comment %q\n", gostTrafficTable, incoming, rx, rx),
		fmt.Sprintf("add rule %s tx %s counter name %q comment %q\n", gostTrafficTable, outgoing, tx, tx),
	}
}

func readGostTraffic(inventory []routedTunnel) map[string]gostReading {
	gostTrafficMu.Lock()
	defer gostTrafficMu.Unlock()
	var keyBuf strings.Builder
	for _, t := range inventory {
		if gostdirect.ModeVersion(t.info.Transport) == 0 {
			continue
		}
		keyBuf.WriteString(t.info.Name)
		keyBuf.WriteByte('|')
		keyBuf.WriteString(t.info.Transport)
		keyBuf.WriteByte(0)
	}
	key := keyBuf.String()
	if !gostTrafficCacheAt.IsZero() && key == gostTrafficCacheKey && time.Since(gostTrafficCacheAt) < gostTrafficCacheTTL {
		return maps.Clone(gostTrafficCache)
	}
	store := func(r map[string]gostReading) map[string]gostReading {
		gostTrafficCacheKey = key
		gostTrafficCacheAt = time.Now()
		gostTrafficCache = maps.Clone(r)
		return r
	}
	readings := map[string]gostReading{}
	for _, t := range inventory {
		if gostdirect.ModeVersion(t.info.Transport) == 0 {
			continue
		}
		c, err := gostdirect.ReadStatus(filepath.Join(app.ConfigDir, "gost-direct"), t.info.Name)
		readings[t.info.Name] = gostReading{config: c, err: err}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	state, err := readNamedTrafficNFT(ctx, "backpack_gost")
	if err != nil {
		for name, r := range readings {
			r.err = err
			readings[name] = r
		}
		return store(readings)
	}
	var script strings.Builder
	if len(readings) == 0 {
		if state.exists {
			_, _ = mtProxyNFTCommand(ctx, "delete table "+gostTrafficTable+"\n", "-f", "-")
		}
		return store(readings)
	}
	if !state.exists {
		fmt.Fprintf(&script, "add table %s\n", gostTrafficTable)
	}
	for chain, hook := range map[string]string{"rx": "input", "tx": "output"} {
		if !state.chains[chain] {
			fmt.Fprintf(&script, "add chain %s %s { type filter hook %s priority 10; policy accept; }\n", gostTrafficTable, chain, hook)
		}
	}
	wanted := map[string]bool{}
	for name, r := range readings {
		if r.err != nil {
			continue
		}
		rx, tx := gostCounterNames(r.config, name)
		saved, _ := loadRoutedCounters(filepath.Join(app.ConfigDir, "gost-direct", name))
		if saved.Generation != "gost-nft/"+r.config.Generation {
			saved.RawIn, saved.RawOut = 0, 0
		}
		for counter, seed := range map[string]uint64{rx: saved.RawIn, tx: saved.RawOut} {
			wanted[counter] = true
			if _, ok := state.counters[counter]; !ok {
				fmt.Fprintf(&script, "add counter %s %s { packets 0 bytes %d; }\n", gostTrafficTable, counter, seed)
				state.counters[counter] = mtProxyCounter{Bytes: seed}
			}
		}
		for i, rule := range gostCounterRules(name, r.config) {
			counter := rx
			if i == 1 {
				counter = tx
			}
			if state.rules[counter] == 0 {
				script.WriteString(rule)
			}
		}
		r.rx, r.tx = state.counters[rx].Bytes, state.counters[tx].Bytes
		readings[name] = r
	}
	// Reconcile removed/replaced tunnels atomically while retaining other counters.
	stale := false
	for counter := range state.counters {
		stale = stale || !wanted[counter]
	}
	if stale {
		fmt.Fprintf(&script, "flush chain %s rx\nflush chain %s tx\n", gostTrafficTable, gostTrafficTable)
		for counter := range state.counters {
			if !wanted[counter] {
				fmt.Fprintf(&script, "delete counter %s %s\n", gostTrafficTable, counter)
			}
		}
		for name, r := range readings {
			if r.err == nil {
				for _, rule := range gostCounterRules(name, r.config) {
					script.WriteString(rule)
				}
			}
		}
	}
	if script.Len() > 0 {
		if _, err = mtProxyNFTCommand(ctx, script.String(), "-f", "-"); err != nil {
			for name, r := range readings {
				r.err = err
				readings[name] = r
			}
		}
	}
	return store(readings)
}

func fillGostMetrics(info *TunnelInfo, r gostReading) {
	if info.PeerIP == "" && r.config.Peer != "" {
		info.PeerIP = cardPeerIP(r.config.Peer)
	}
	routedMetricsMu.Lock()
	dir := filepath.Join(app.ConfigDir, "gost-direct", info.Name)
	s, err := loadRoutedCounters(dir)
	if err == nil && r.err == nil && time.Since(s.Taken) >= rateSampleEvery {
		s.sample("gost-nft/"+r.config.Generation, r.rx, r.tx, time.Now())
		err = saveRoutedCounters(dir, s)
	}
	applyRoutedCounters(info, s)
	routedMetricsMu.Unlock()
	fillGostPeerState(info, r.config)
	if err != nil || r.err != nil {
		info.StateDetail = strings.TrimSpace(info.StateDetail + " GOST traffic counters are unavailable.")
	}
}

func fillGostPeerState(info *TunnelInfo, c gostdirect.StatusConfig) {
	applyGostPeerState(info, c.Role, gostPeerReading(info.Name, c.Generation), time.Now())
}

func applyGostPeerState(info *TunnelInfo, role string, reading gostPeerObservation, now time.Time) {
	if info.State != "running" {
		return
	}
	info.Ping = -1
	if !reading.lastSuccess.IsZero() && now.Sub(reading.lastSuccess) <= gostPeerHold {
		// This handshake establishes relay health only. The latency field
		// is filled from the live GOST forwarding socket, when present.
		info.State = "online"
		info.StateDetail = "GOST relay verified."
		return
	}
	switch {
	case !reading.lastSuccess.IsZero():
		info.State = "offline"
		info.StateDetail = "The peer has not answered the recent connection checks."
	case role == "kharej" || (role == "" && info.Role == "kharej"):
		info.State = "listening"
		info.StateDetail = "Waiting for a peer health response."
	case reading.attempted:
		info.State = "offline"
		info.StateDetail = "The configured GOST TLS relay did not answer or its certificate could not be verified."
	case role == "iran":
		info.State = "checking-peer"
		info.StateDetail = "Checking the configured GOST TLS relay."
	default:
		info.StateDetail = "GOST peer status is unavailable."
	}
}
