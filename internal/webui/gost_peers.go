package webui

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/enginectl"
	"github.com/backpack/backpack/internal/gostdirect"
)

const (
	gostProbeEvery = 10 * time.Second
	gostPeerHold   = 35 * time.Second
)

type gostPeerObservation struct {
	lastSuccess time.Time
	ping        int
	attempted   bool
}

type savedGostPeer struct {
	Generation  string
	LastSuccess time.Time
	Ping        int
	Attempted   bool
}

func gostPeerPath(name string) string {
	return filepath.Join(enginectl.Dir, "gost-peer-"+name+".json")
}

func saveGostPeer(name, generation string, reading gostPeerObservation) {
	if err := os.MkdirAll(enginectl.Dir, 0700); err != nil {
		return
	}
	body, err := json.Marshal(savedGostPeer{generation, reading.lastSuccess, reading.ping, reading.attempted})
	if err == nil {
		_ = app.WriteFileAtomic(gostPeerPath(name), body, 0600)
	}
}

func loadGostPeer(name, generation string) gostPeerObservation {
	var saved savedGostPeer
	if body, err := os.ReadFile(gostPeerPath(name)); err == nil &&
		json.Unmarshal(body, &saved) == nil && saved.Generation == generation &&
		!saved.LastSuccess.After(time.Now()) {
		return gostPeerObservation{saved.LastSuccess, saved.Ping, saved.Attempted}
	}
	return gostPeerObservation{}
}

type gostPeerWatch struct {
	name       string
	generation string
	cancel     context.CancelFunc
	done       <-chan struct{}
	mu         sync.Mutex
	reading    gostPeerObservation
}

func (w *gostPeerWatch) record(ping int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reading.attempted = true
	if ping >= 0 {
		w.reading.lastSuccess, w.reading.ping = time.Now(), ping
	}
	saveGostPeer(w.name, w.generation, w.reading)
}

var gostPeers = struct {
	sync.RWMutex
	watches map[string]*gostPeerWatch
}{watches: make(map[string]*gostPeerWatch)}

var gostProbeSlots = make(chan struct{}, 4)

func watchGostPeer(ctx context.Context, c gostdirect.StatusConfig, w *gostPeerWatch) {
	ticker := time.NewTicker(gostProbeEvery)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if c.Role == "kharej" {
			// A port occupied by another service stays unavailable. Try again
			// later so releasing it does not require a panel restart.
			_ = gostdirect.ListenPeer(ctx, c, w.record)
		} else {
			select {
			case gostProbeSlots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			ping, err := gostdirect.Probe(ctx, c)
			w.record(ping)
			if err == nil {
				_ = gostdirect.ReportPeer(ctx, c, ping)
			}
			<-gostProbeSlots
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func reconcileGostPeers(ctx context.Context, current map[string]gostdirect.StatusConfig) {
	gostPeers.Lock()
	defer gostPeers.Unlock()
	for name, watch := range gostPeers.watches {
		if cfg, exists := current[name]; !exists || cfg.Generation != watch.generation {
			watch.cancel()
			<-watch.done
			_ = os.Remove(gostPeerPath(name))
			delete(gostPeers.watches, name)
		}
	}
	for name, cfg := range current {
		if gostPeers.watches[name] != nil || ctx.Err() != nil {
			continue
		}
		run, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		watch := &gostPeerWatch{name: name, generation: cfg.Generation, cancel: cancel, done: done}
		gostPeers.watches[name] = watch
		go func() {
			defer close(done)
			watchGostPeer(run, cfg, watch)
		}()
	}
}

func runGostPeers(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	defer reconcileGostPeers(ctx, nil)
	for ctx.Err() == nil {
		var tunnels []routedTunnel
		var units []string
		for _, t := range readRoutedInventory() {
			if gostdirect.ModeVersion(t.info.Transport) != 0 && t.registered {
				tunnels = append(tunnels, t)
				units = append(units, t.unit)
			}
		}
		current := make(map[string]gostdirect.StatusConfig)
		if len(units) > 0 {
			queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			states := routedUnitStates(units, func(args ...string) (string, error) {
				out, err := exec.CommandContext(queryCtx, "systemctl", args...).Output()
				return string(out), err
			})
			cancel()
			for _, t := range tunnels {
				if state := states[t.unit]; state != "active" && state != "reloading" {
					continue
				}
				cfg, err := gostdirect.ReadStatus(filepath.Join(app.ConfigDir, "gost-direct"), t.info.Name)
				if err == nil {
					current[t.info.Name] = cfg
				}
			}
		}
		reconcileGostPeers(ctx, current)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func gostPeerReading(name, generation string) gostPeerObservation {
	gostPeers.RLock()
	watch := gostPeers.watches[name]
	gostPeers.RUnlock()
	if watch == nil || watch.generation != generation {
		return loadGostPeer(name, generation)
	}
	watch.mu.Lock()
	defer watch.mu.Unlock()
	return watch.reading
}
