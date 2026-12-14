package webui

import (
	"time"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/metrics"
	"github.com/backpack/backpack/internal/unitmetrics"
)

// HelperReadings supplies the same observations to the non-interactive CLI.
func HelperReadings(tunnels []manage.Tunnel, health map[string]manage.Health) map[string]TunnelInfo {
	rows := make([]TunnelInfo, len(tunnels))
	for i, t := range tunnels {
		if t.UsesExternalHelper() || t.Transport == "matrix" {
			rows[i] = tunnelInfo(t, health[t.Name], nil, nil)
		}
	}
	addHelperMetrics(rows, tunnels)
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
		if !t.UsesExternalHelper() && t.Transport != "matrix" {
			continue
		}
		row := &rows[i]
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
				if n, ok := tunnelPingCached(device, target); ok && n >= 0 {
					row.Ping = n
				}
			}
		}
		if row.Ping < 0 || (row.BytesTotal == "" && !row.HasInterfaceTraffic) {
			targets = append(targets, unitmetrics.Target{Unit: t.Service, Port: row.TunnelPort, Peer: row.PeerIP, Dial: helperDials(t)})
		}
	}
	samples := unitmetrics.Read(targets)
	for i, t := range tunnels {
		if !t.UsesExternalHelper() && t.Transport != "matrix" {
			continue
		}
		row := &rows[i]
		applyUnitSample(row, t.Service, samples[t.Service])
		if row.Ping < 0 {
			if p := TerminalPeerPing(*row); p >= 0 {
				row.PublicPing = &p
			}
		}
	}
}

func applyUnitSample(row *TunnelInfo, unit string, s unitmetrics.Sample) {
	if row.State == "running" || row.State == "online" || row.State == "unknown" {
		if row.PeerIP == "" && s.Peer != "" {
			locate(row, s.Peer)
		}
		if row.Ping < 0 && s.RTT != nil {
			row.Ping = *s.RTT
			row.LatencySource = "TCP"
		}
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
	samples := unitmetrics.Read(targets)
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
