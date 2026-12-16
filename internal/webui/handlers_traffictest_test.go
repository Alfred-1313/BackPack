package webui

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/manage"
)

func TestTrafficApplyAndResume(t *testing.T) {
	original := trafficStatePath
	t.Cleanup(func() { trafficStatePath = original })
	trafficStatePath = filepath.Join(t.TempDir(), "traffic-readings.json")
	s := &server{}
	good := conntestRow{Kind: "reverse", Tr: "ws", Status: "ok", Traffic: &manage.TrafficReading{Factor: 1.3, Peer: "192.0.2.9"}}
	bad := good
	bad.Status, bad.Tr = "down", "tcp"
	session := &trafficSession{ID: "test", Direct: []string{"gre"}, Reverse: []string{"ws", "tcp"}, Plan: manage.TrafficOptions{MB: 3, Billing: "rx"}}
	s.trafficTest.v = conntestView{Traffic: session, Rows: []conntestRow{good, bad}, Host: "192.0.2.1", Preset: "turbo", State: ctStopped}
	request := func(action, id string) int {
		r := httptest.NewRequest("POST", "/api/traffic-test", strings.NewReader(url.Values{"action": {action}, "id": {id}, "factor": {"9"}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.handleTrafficTest(w, r)
		return w.Code
	}
	if request("apply", "old") != 409 || request("stop", "old") != 409 {
		t.Fatal("stale action")
	}
	if code := request("apply", "test"); code != 200 {
		t.Fatal(code)
	}
	entries, e := readTrafficRecords()
	if e != nil || len(entries) != 1 || entries["reverse/ws"].Factor != 1.3 {
		t.Fatal(e, entries)
	}
	st, e := os.Stat(trafficStatePath)
	if e != nil || st.Mode().Perm() != 0600 {
		t.Fatal(e, st)
	}
	session.Previous = verifiedTraffic(s.trafficTest.v)
	p := session.pending()
	if len(p.Direct) != 1 || len(p.Reverse) != 1 || p.Reverse[0] != "tcp" {
		t.Fatal(p)
	}
	s.conntest.v.State = ctRunning
	if request("resume", "test") != 409 {
		t.Fatal("overlap")
	}
	s.trafficTest.v.State = ctRunning
	if request("apply", "test") != 409 {
		t.Fatal("applied unfinished test")
	}
}

func TestTrafficCatalogAndIsolation(t *testing.T) {
	s := &server{}
	r := httptest.NewRequest("GET", "/api/traffic-test", nil)
	w := httptest.NewRecorder()
	s.handleTrafficTest(w, r)
	var v trafficSnapshot
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || len(v.Cores) < 100 {
		t.Fatal(err, len(v.Cores))
	}
	if os.Getenv("BACKPACK_ISOLATED_VM") == "1" {
		t.Log("TRAFFIC_CATALOG", w.Body.String())
	}
	if s.conntest.busy() || s.trafficTest.busy() {
		t.Fatal("started by GET")
	}
}
