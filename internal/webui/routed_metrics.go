package webui

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/gostdirect"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/quota"
	"github.com/backpack/backpack/internal/tunhist"
)

type routedCounters struct {
	Generation             string
	RawIn, RawOut, In, Out uint64
	Taken                  time.Time
	Rates                  []RatePoint
	History                tunhist.History
	QuotaStopped           bool
}

var routedMetricsMu sync.Mutex
var tunnelProbes = make(chan struct{}, 4)

func routedValues(body string) map[string]string {
	values := map[string]string{}
	for line := range strings.SplitSeq(body, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			values[k] = v
		}
	}
	return values
}

func sampleRoutedRates() {
	inventory := readRoutedInventory()
	hasDevice := false
	for _, t := range inventory {
		hasDevice = hasDevice || t.info.Interface != "" || gostdirect.ModeVersion(t.info.Transport) != 0
	}
	if hasDevice {
		appendRoutedTunnels(nil, inventory, manage.Systemctl, serviceSince)
	} else {
		readGostTraffic(nil)
	}
}

func routedMetricsDir(t TunnelInfo) string {
	if gostdirect.ModeVersion(t.Transport) != 0 {
		return filepath.Join(app.ConfigDir, "gost-direct", t.Name)
	}
	return filepath.Join(app.ConfigDir, "omnitunnel", "inst", t.Name)
}

func loadRoutedCounters(dir string) (routedCounters, error) {
	var state routedCounters
	body, err := os.ReadFile(filepath.Join(dir, "panel-traffic.json"))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(body, &state)
	return state, err
}

func saveRoutedCounters(dir string, state routedCounters) error {
	body, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return app.WriteFileAtomic(filepath.Join(dir, "panel-traffic.json"), body, 0600)
}

func (s *routedCounters) sample(generation string, rx, tx uint64, now time.Time) {
	var in, out uint64
	if s.Generation == generation && rx >= s.RawIn && tx >= s.RawOut {
		in, out = rx-s.RawIn, tx-s.RawOut
	} else {
		in, out = rx, tx
	}
	elapsed := now.Sub(s.Taken).Seconds()
	if !s.Taken.IsZero() && elapsed > 0 && elapsed <= 3*rateSampleEvery.Seconds() {
		s.Rates = append(s.Rates, RatePoint{T: now.Unix(), In: float64(in) / elapsed, Out: float64(out) / elapsed})
		if len(s.Rates) > rateKeep {
			s.Rates = s.Rates[len(s.Rates)-rateKeep:]
		}
	}
	s.In, s.Out = s.In+in, s.Out+out
	s.RawIn, s.RawOut, s.Generation, s.Taken = rx, tx, generation, now
	if len(s.History.Recent) == 0 || now.Unix()-s.History.Recent[len(s.History.Recent)-1].T >= int64(tunhist.SampleEvery.Seconds()) {
		file := tunhist.File{Tunnels: map[string]*tunhist.History{"tunnel": &s.History}}
		file.Record("tunnel", s.In, s.Out, true, now)
	}
}

var pingInterfaceName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}$`)

func tunnelPing(device, target string) int {
	ip, err := netip.ParseAddr(target)
	if err != nil || ip.Zone() != "" || !pingInterfaceName.MatchString(device) {
		return -1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()
	// A lone lost echo is not evidence that the carrier disconnected. Probe a
	// short, bounded burst through the tunnel itself; never fall back to the
	// public endpoint, which may answer after the tunnel has stopped.
	out, _ := exec.CommandContext(ctx, "ping", "-n", "-I", device,
		"-c", "3", "-i", "0.2", "-W", "1", "-w", "3", ip.String()).Output()
	// iputils can return exit 1 when a deadline expires with partial replies.
	// An actual reply still proves this path; an exit code alone does not.
	_, tail, found := strings.Cut(string(out), "time=")
	if !found {
		_, tail, found = strings.Cut(string(out), "time<")
	}
	if !found || len(strings.Fields(tail)) == 0 {
		return -1
	}
	ms, err := strconv.ParseFloat(strings.Fields(tail)[0], 64)
	if err != nil {
		return -1
	}
	return int(ms + 0.5)
}

// Probes never hold up the list request, including the first probe after boot.
func tunnelPingCached(row *TunnelInfo, device, target string) (int, bool) {
	ip, err := netip.ParseAddr(target)
	if err != nil || !ip.IsGlobalUnicast() || !pingInterfaceName.MatchString(device) || device == "lo" || ip.Unmap().String() == row.PeerIP {
		return -1, true
	}
	// A restarted kernel tunnel can reuse its name with a new interface index.
	// Do not carry its predecessor's green result into the new connection.
	index, err := os.ReadFile(filepath.Join("/sys/class/net", device, "ifindex"))
	if err != nil {
		return -1, true
	}
	key := "tunnel-icmp\x00" + device + "\x00" + strings.TrimSpace(string(index)) + "\x00" + target
	row.latencyKey = key
	return asyncTunnelProbe(key, func() int { return tunnelPing(device, target) })
}

func asyncTunnelProbe(key string, probe func() int) (int, bool) {
	probeMu.Lock()
	entry := probes[key]
	if entry == nil {
		entry = &probeEntry{val: -1}
		probes[key] = entry
	}
	value, ready := entry.val, time.Since(entry.at) < 2*probeFresh
	if !ready {
		value = -1
	}
	if !entry.busy && time.Since(entry.at) > probeFresh {
		select {
		case tunnelProbes <- struct{}{}:
			entry.busy = true
			entry.done = make(chan struct{})
			go func() {
				defer func() { <-tunnelProbes }()
				next := probe()
				probeMu.Lock()
				entry.val, entry.at, entry.busy = next, time.Now(), false
				close(entry.done)
				probeMu.Unlock()
			}()
		default:
		}
	}
	probeMu.Unlock()
	return value, ready
}

func hysteriaPeerCached(name, peer string, started time.Time) bool {
	key := "omni-hysteria\x00" + name + "\x00" + peer + "\x00" + started.Format(time.RFC3339Nano)
	probeMu.Lock()
	defer probeMu.Unlock()
	entry := probes[key]
	if entry == nil {
		entry = &probeEntry{val: -1}
		probes[key] = entry
	}
	if !entry.busy && time.Since(entry.at) > probeFresh {
		select {
		case tunnelProbes <- struct{}{}:
			entry.busy = true
			go func() {
				defer func() { <-tunnelProbes }()
				value := -1
				if manage.RoutedKharejConnected(context.Background(), "omni", "hysteria", name) {
					value = 0
				}
				probeMu.Lock()
				entry.val, entry.at, entry.busy = value, time.Now(), false
				probeMu.Unlock()
			}()
		default:
		}
	}
	return entry.val == 0
}

// Each edited destination gets a fresh probe. The list returns immediately
// while the bounded probe pool verifies the new data path.
func kharejPeerOnlineCached(name string, cfg config.Config) bool {
	body, err := json.Marshal(cfg)
	if err != nil {
		return false
	}
	digest := sha256.Sum256(body)
	key := fmt.Sprintf("kharej-setup\x00%s\x00%x", name, digest)
	probeMu.Lock()
	defer probeMu.Unlock()
	entry := probes[key]
	if entry == nil {
		entry = &probeEntry{val: -1}
		probes[key] = entry
	}
	if !entry.busy && time.Since(entry.at) > probeFresh {
		select {
		case tunnelProbes <- struct{}{}:
			entry.busy = true
			go func() {
				defer func() { <-tunnelProbes }()
				value := -1
				if manage.KharejSetupConnected(cfg, name) {
					value = 0
				}
				probeMu.Lock()
				entry.val, entry.at, entry.busy = value, time.Now(), false
				probeMu.Unlock()
			}()
		default:
		}
	}
	return entry.val == 0
}

func applyRoutedCounters(info *TunnelInfo, state routedCounters) {
	info.InBytes, info.OutBytes, info.TotalBytes = state.In, state.Out, state.In+state.Out
	info.TrafficTaken = state.Taken
	info.HasInterfaceTraffic, info.Rates = !state.Taken.IsZero(), append([]RatePoint(nil), state.Rates...)
}

func fillRoutedMetrics(info *TunnelInfo, values map[string]string, maintain bool) {
	if info.Interface == "" {
		return
	}
	dir := routedMetricsDir(*info)
	routedMetricsMu.Lock()
	state, err := loadRoutedCounters(dir)
	if err != nil {
		routedMetricsMu.Unlock()
		info.ServiceDown = "Could not read this tunnel's traffic counters."
		return
	}
	running := info.State == "running"
	if running && (maintain || !state.Taken.IsZero()) && time.Since(state.Taken) >= rateSampleEvery {
		rx, tx, ok := routedInterfaceTraffic(os.DirFS("/sys/class/net"), info.Interface)
		index, _ := os.ReadFile(filepath.Join("/sys/class/net", info.Interface, "ifindex"))
		boot, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
		if ok {
			state.sample(strings.TrimSpace(string(boot))+"/"+strings.TrimSpace(string(index)), rx, tx, time.Now())
			if maintain {
				if err := saveRoutedCounters(dir, state); err != nil {
					info.ServiceDown = "Could not save this tunnel's traffic counters."
				}
			}
		}
	}
	q, quotaErr := quota.Load(dir, "panel-traffic")
	applyRoutedCounters(info, state)
	if !maintain && running && !info.HasInterfaceTraffic {
		readTerminalInterface(info)
	}
	info.QuotaSettable, info.QuotaLimit, info.QuotaHit = info.Role == "iran", q.Limit, q.Reached(info.TotalBytes)
	if quotaErr != nil {
		info.QuotaSettable = false
		info.ServiceDown = "Could not read this tunnel's traffic limit."
	}
	stop := maintain && info.QuotaHit && running
	if stop {
		state.QuotaStopped = true
		_ = saveRoutedCounters(dir, state)
	}
	routedMetricsMu.Unlock()
	if stop {
		if err := manage.StopService("backpack-omni-" + info.Name + ".service"); err != nil {
			info.ServiceDown = "Could not stop this tunnel at its traffic limit."
			return
		}
		info.State = "stopped"
		return
	}
	if running {
		ping, ready := tunnelPingCached(info, info.Interface, values["PEER_ADDR"])
		info.Ping = ping
		if ready && ping >= 0 {
			info.State = "online"
		}
		if ready && ping < 0 {
			info.State = "offline"
		}
	}
}

func (s *server) handleRoutedQuota(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	id := r.FormValue("name")
	t, ok := configuredRoutedTunnel(id)
	if !ok || t.info.Interface == "" {
		http.Error(w, "no routed traffic counters for this tunnel", http.StatusBadRequest)
		return
	}
	dir := routedMetricsDir(t.info)
	routedMetricsMu.Lock()
	defer routedMetricsMu.Unlock()
	state, err := loadRoutedCounters(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	q, err := quota.Load(dir, "panel-traffic")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	out := manage.TunnelQuota{Name: t.info.Name, Settable: t.info.Role == "iran", Used: state.In + state.Out, Limit: q.Limit}
	out.Hit = q.Reached(out.Used)
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if r.FormValue("reset") == "1" {
			state.In, state.Out = 0, 0
			state.Rates = nil
			out.Used = 0
			err = saveRoutedCounters(dir, state)
		} else {
			var limit uint64
			limit, err = strconv.ParseUint(r.FormValue("limit"), 10, 64)
			if err == nil && !out.Settable {
				err = fmt.Errorf("set this limit on the Iran server")
			}
			if err == nil {
				err = quota.Save(dir, "panel-traffic", limit)
				out.Limit = limit
			}
		}
		out.Hit = out.Limit > 0 && out.Used >= out.Limit
		if err == nil && state.QuotaStopped && !out.Hit {
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			err = performRoutedAction(ctx, t, "start")
			if err == nil {
				state.QuotaStopped = false
				err = saveRoutedCounters(dir, state)
			}
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.tunnelList.invalidate()
	writeJSON(w, out)
}
