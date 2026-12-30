package webui

import (
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/metrics"
	"github.com/backpack/backpack/internal/unitmetrics"
)

var (
	unitMetricsCache = core.NewTTLCache[map[string]unitmetrics.Sample](3*time.Second, time.Minute)
	readUnitMetrics  = unitmetrics.Read
)

func readUnitMetricsCached(targets []unitmetrics.Target) map[string]unitmetrics.Sample {
	if len(targets) == 0 {
		return nil
	}
	var key strings.Builder
	for _, t := range targets {
		key.WriteString(t.Unit)
		key.WriteByte('|')
		key.WriteString(t.Port)
		key.WriteByte('|')
		key.WriteString(t.Peer)
		key.WriteByte('|')
		if t.Dial {
			key.WriteByte('1')
		} else {
			key.WriteByte('0')
		}
		key.WriteByte(0)
	}
	return unitMetricsCache.Get(key.String(), func() map[string]unitmetrics.Sample {
		return readUnitMetrics(targets)
	})
}

// HelperReadings supplies the same observations to the non-interactive CLI.
func HelperReadings(tunnels []manage.Tunnel, health map[string]manage.Health) map[string]TunnelInfo {
	rows := make([]TunnelInfo, len(tunnels))
	var wg sync.WaitGroup
	for i, t := range tunnels {
		wg.Go(func() {
			rows[i] = tunnelInfo(t, health[t.Name], nil, nil)
		})
	}
	wg.Wait()
	addHelperMetrics(rows, tunnels)
	waitForLatency(rows)
	out := map[string]TunnelInfo{}
	for _, row := range rows {
		if row.Name != "" {
			out[row.Name] = row
		}
	}
	return out
}

// Several direct helpers use server/client as the Iran/Kharej labels.
func helperDials(t manage.Tunnel) bool {
	if manage.TunnelDirection(t) == "direct" {
		return t.Role == "iran" || t.Role == "server"
	}
	return manage.DialsOut(t)
}

func addHelperMetrics(rows []TunnelInfo, tunnels []manage.Tunnel) {
	var targets []unitmetrics.Target
	for i, t := range tunnels {
		row := &rows[i]
		if !t.UsesExternalHelper() && t.Transport != "matrix" {
			if canReadSocketLatency(row) && !manage.IsDatagram(t.Transport) {
				targets = append(targets, unitmetrics.Target{Unit: t.Service, Port: row.TunnelPort, Peer: row.PeerIP, Dial: manage.DialsOut(t)})
			}
			continue
		}
		switch row.State {
		case "running", "online", "unknown", "checking-peer", "offline":
		default:
			continue
		}
		device, target := terminalExternalDevice(row.Name)
		if device != "" {
			row.Interface = device
			if row.BytesTotal == "" {
				readTerminalInterface(row)
			}
			if target != "" && row.Ping < 0 && row.State != "offline" {
				if n, ok := tunnelPingCached(row, device, target); ok && n >= 0 {
					row.Ping = n
				}
			}
		}
		if canReadSocketLatency(row) || (row.BytesTotal == "" && !row.HasInterfaceTraffic) {
			targets = append(targets, unitmetrics.Target{Unit: t.Service, Port: row.TunnelPort, Peer: row.PeerIP, Dial: helperDials(t)})
		}
	}
	samples := readUnitMetricsCached(targets)
	for i, t := range tunnels {
		row := &rows[i]
		if t.UsesExternalHelper() || t.Transport == "matrix" {
			applyUnitSample(row, t.Service, samples[t.Service])
		} else {
			applySocketLatency(row, samples[t.Service])
		}
	}
}

// Only use an already-established transport socket. unitmetrics checks the
// owning unit, direction and port and discards ambiguous peers. A TUN tunnel
// or authenticated forward must wait for its own reply.
func canReadSocketLatency(row *TunnelInfo) bool {
	return row.Ping < 0 && row.latencyKey == "" && row.Unrunnable == "" && row.Interface == "" &&
		!strings.HasPrefix(row.Transport, "l3/") && row.TunnelPort != "" &&
		(row.State == "online" || row.State == "running")
}

func applySocketLatency(row *TunnelInfo, s unitmetrics.Sample) {
	if canReadSocketLatency(row) && s.RTT != nil && *s.RTT >= 0 && s.Peer != "" &&
		(row.PeerIP == "" || row.PeerIP == s.Peer) {
		row.Ping, row.LatencySource = *s.RTT, "TCP"
	}
}

func applyUnitSample(row *TunnelInfo, unit string, s unitmetrics.Sample) {
	if row.State == "running" || row.State == "online" || row.State == "unknown" {
		if row.PeerIP == "" && s.Peer != "" {
			locate(row, s.Peer)
		}
		applySocketLatency(row, s)
	}
	if s.Source == "" || row.BytesTotal != "" || row.HasInterfaceTraffic {
		return
	}
	row.TrafficSource = s.Source
	row.TrafficTaken = time.Now()
	row.InBytes, row.OutBytes, row.TotalBytes = s.In, s.Out, s.In+s.Out
	row.Rates = rates.sample("unit:"+unit+":"+s.Source+":"+s.Generation, metrics.Snapshot{BytesIn: s.In, BytesOut: s.Out, Taken: row.TrafficTaken})
}

func addRoutedSamples(rows []TunnelInfo, routed []routedTunnel) {
	var targets []unitmetrics.Target
	for i, r := range rows {
		if r.State != "running" && r.State != "online" {
			continue
		}
		if r.HasInterfaceTraffic && (r.Ping >= 0 || r.Interface != "") {
			continue
		}
		targets = append(targets, unitmetrics.Target{Unit: routed[i].unit, Port: r.TunnelPort, Peer: r.PeerIP, Dial: (r.Role == "iran") == (r.Direction == "direct")})
	}
	samples := readUnitMetricsCached(targets)
	for i, t := range routed {
		applyUnitSample(&rows[i], t.unit, samples[t.unit])
	}
}

// Prime service graphs even when no browser is open. Do not start probes.
func sampleHelperRates() {
	var targets []unitmetrics.Target
	for _, t := range manage.List() {
		if t.UsesExternalHelper() || t.Transport == "matrix" {
			targets = append(targets, unitmetrics.Target{Unit: t.Service})
		}
	}
	for unit, s := range unitmetrics.Read(targets) {
		applyUnitSample(&TunnelInfo{}, unit, s)
	}
}
