package webui

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage"
)

var trafficStatePath = app.ConfigDir + "/traffic-readings.json"

// Session configuration and completed results are immutable after start.
// A resumed run gets its own pairing secret and skips successful rows.
type trafficSession struct {
	ID       string                `json:"id"`
	Plan     manage.TrafficOptions `json:"plan"`
	Direct   []string              `json:"direct"`
	Reverse  []string              `json:"reverse"`
	Previous []conntestRow         `json:"previous,omitempty"`
}

type trafficSnapshot struct {
	conntestView
	Cores map[string]string `json:"cores,omitempty"`
	Busy  bool              `json:"connectionTestBusy"`
}

func (s *server) trafficView() trafficSnapshot {
	v := trafficSnapshot{conntestView: s.trafficTest.view(), Busy: s.conntest.busy()}
	// Only one path can be measured. Don't send duplicate rows or installation links.
	v.Paths, v.Link, v.Install, v.Best = nil, "", "", nil
	if !conntestBusy(v.State) {
		v.Addresses = manage.ConnTestAddresses()
		v.DirectOptions = manage.TrafficTransportOptions("direct")
		v.ReverseOptions = manage.TrafficTransportOptions("reverse")
		v.Cores = map[string]string{}
		for _, opts := range [][]manage.ConnTestTransport{v.DirectOptions, v.ReverseOptions} {
			for _, opt := range opts {
				v.Cores[opt.ID] = manage.ConnTestCoreName(opt.ID)
			}
		}
	}
	return v
}

type trafficRecord struct {
	*manage.TrafficReading
	Host    string `json:"host"`
	Billing string `json:"billing"`
	Preset  string `json:"preset"`
	Version string `json:"version"`
	Core    string `json:"core"`
}

func readTrafficRecords() (map[string]trafficRecord, error) {
	entries := make(map[string]trafficRecord)
	data, err := os.ReadFile(trafficStatePath)
	if errors.Is(err, os.ErrNotExist) {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &entries); err != nil || entries == nil {
		return nil, errors.New("could not read saved traffic results")
	}
	return entries, nil
}

func (s *server) handleTrafficReadings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", 405)
		return
	}
	s.trafficFiles.Lock()
	defer s.trafficFiles.Unlock()
	entries, err := readTrafficRecords()
	if err != nil {
		http.Error(w, "could not load traffic results", 500)
		return
	}
	writeJSON(w, entries)
}

func verifiedTraffic(v conntestView) []conntestRow {
	if v.Traffic == nil {
		return nil
	}
	out := append([]conntestRow(nil), v.Traffic.Previous...)
	for _, row := range v.Rows {
		if row.Status == "ok" && row.Traffic != nil && row.Traffic.Factor > 0 && row.Traffic.Peer != "" && row.Phase == "" {
			out = append(out, row)
		}
	}
	return out
}

func (s *server) applyTraffic(v conntestView) (int, error) {
	rows := verifiedTraffic(v)
	if len(rows) == 0 || conntestBusy(v.State) {
		return 0, errors.New("no completed measurements to apply")
	}
	s.trafficFiles.Lock()
	defer s.trafficFiles.Unlock()
	entries, err := readTrafficRecords()
	if err != nil {
		return 0, err
	}
	for _, row := range rows {
		entries[row.Kind+"/"+row.Tr] = trafficRecord{TrafficReading: row.Traffic, Host: v.Host, Billing: v.Traffic.Plan.Billing, Preset: v.Preset, Version: app.Version, Core: manage.ConnTestCoreName(row.Tr)}
	}
	data, err := json.Marshal(entries)
	if err == nil {
		err = app.WriteFileAtomic(trafficStatePath, data, 0600)
	}
	return len(rows), err
}

func (t *trafficSession) pending() manage.ConnTestProtocols {
	done := map[string]bool{}
	for _, r := range t.Previous {
		done[r.Kind+"/"+r.Tr] = true
	}
	var p manage.ConnTestProtocols
	for _, id := range t.Direct {
		if !done["direct/"+id] {
			p.Direct = append(p.Direct, id)
		}
	}
	for _, id := range t.Reverse {
		if !done["reverse/"+id] {
			p.Reverse = append(p.Reverse, id)
		}
	}
	return p
}

func (s *server) handleTrafficTest(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, s.trafficView())
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	form := r.PostForm
	action := form.Get("action")
	if action == "stop" {
		c := &s.trafficTest
		c.mu.Lock()
		if c.v.Traffic == nil || c.v.Traffic.ID != form.Get("id") {
			c.mu.Unlock()
			http.Error(w, "test changed, refresh this page", 409)
			return
		}
		c.stopLocked()
		c.mu.Unlock()
		writeJSON(w, s.trafficView())
		return
	}
	if !s.testStart.TryLock() {
		http.Error(w, "another test is starting", 409)
		return
	}
	defer s.testStart.Unlock()
	v := s.trafficTest.view()
	if conntestBusy(v.State) {
		http.Error(w, "a traffic test is already running", 409)
		return
	}
	if action == "apply" || action == "resume" {
		if v.Traffic == nil || form.Get("id") != v.Traffic.ID {
			http.Error(w, "test changed, refresh this page", 409)
			return
		}
	}
	if action == "apply" {
		n, err := s.applyTraffic(v)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, map[string]int{"applied": n})
		return
	}
	if action != "start" && action != "resume" {
		http.Error(w, "unknown traffic test action", 400)
		return
	}
	if s.conntest.busy() {
		http.Error(w, "stop Connection test first", 409)
		return
	}
	session := &trafficSession{ID: rand.Text()}
	host, preset := strings.TrimSpace(form.Get("host")), form.Get("preset")
	if action == "resume" {
		host, preset = v.Host, v.Preset
		session.Plan, session.Direct, session.Reverse = v.Traffic.Plan, v.Traffic.Direct, v.Traffic.Reverse
		session.Previous = verifiedTraffic(v)
	} else {
		session.Plan.MB, _ = strconv.Atoi(form.Get("mb"))
		session.Plan.Billing = form.Get("billing")
		session.Direct, session.Reverse = form["direct"], form["reverse"]
	}
	switch preset {
	case "balance", "turbo", "aggressive":
	default:
		http.Error(w, "choose a performance preset", 400)
		return
	}
	options, err := manage.TrafficTestSelection(session.Plan, session.pending(), os.Geteuid() == 0)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	hosts, err := manage.ConnTestHosts(r.Context(), "manual", host, "", "")
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	options.Preset = preset
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(4 * time.Minute))
	if err = s.trafficTest.start(ctx, hosts, "traffic", options, session); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	writeJSON(w, s.trafficView())
}
