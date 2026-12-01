package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/backpack/backpack/internal/manage"
)

func TestConnectionTestFinishesWithoutReturningToJoin(t *testing.T) {
	first := manage.ConnTestPath{Host: "192.0.2.1", State: ctRunning, Started: 12}
	second := manage.ConnTestPath{Host: "2001:db8::2", State: ctWaiting}
	v := conntestView{State: ctWaiting, Deadline: 31}
	v.applyPaths([]manage.ConnTestPath{first, second}, time.Minute, true)
	if v.State != ctRunning || v.Deadline != 0 {
		t.Fatalf("first path should leave the join phase: %+v", v)
	}

	first.State = ctFinished
	v.applyPaths([]manage.ConnTestPath{first, second}, time.Minute, true)
	if v.State != ctWaiting || v.Deadline == 0 {
		t.Fatalf("the explicitly selected second path should get a join window: %+v", v)
	}
	v.Deadline = 97
	v.applyPaths([]manage.ConnTestPath{first, second}, time.Minute, true)
	if v.Deadline != 97 {
		t.Fatal("a progress update extended the join window")
	}

	second.State = ctFinished
	second.Rows = []manage.ConnTestResult{{Transport: "tcp", OK: 60, Total: 60}}
	v.applyPaths([]manage.ConnTestPath{first, second}, time.Minute, true)
	if v.State != ctFinishing || v.Deadline != 0 || v.Paths[1].Rows[0].OK != 60 || !conntestBusy(v.State) {
		t.Fatalf("results must stay visible while waiting for final acknowledgement: %+v", v)
	}
}

func TestConnectionTestStopStaysBusyUntilCleanupFinishes(t *testing.T) {
	for _, state := range []string{ctStarting, ctWaiting, ctRunning} {
		t.Run(state, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := &server{conntest: conntestRunner{v: conntestView{State: state}, cancel: cancel}}
			post := func(action string) *httptest.ResponseRecorder {
				t.Helper()
				w := httptest.NewRecorder()
				r := httptest.NewRequest(http.MethodPost, "/api/conntest", strings.NewReader("action="+action))
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				s.handleConnTest(w, r)
				return w
			}
			for range 2 {
				w := post("stop")
				var v conntestView
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.State != ctStopping || v.Finished != 0 {
					t.Fatalf("stop response: %d %s", w.Code, w.Body)
				}
			}
			if ctx.Err() != context.Canceled || post("start").Code != http.StatusConflict {
				t.Fatal("stop must cancel the run and prevent a restart during cleanup")
			}
			s.conntest.finish(ctx, "startup interrupted", nil)
			v := s.conntest.view()
			if v.State != ctStopped || v.Finished == 0 || v.Error != "" || s.conntest.busy() {
				t.Fatalf("cleanup should complete cancellation: %+v", v)
			}
		})
	}
}

func TestConnectionTestPanelAdvertisesAddressCandidatesWithoutStartingATest(t *testing.T) {
	s := &server{}
	w := httptest.NewRecorder()
	s.handleConnTest(w, httptest.NewRequest(http.MethodGet, "/api/conntest", nil))
	var v conntestView
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.State != ctIdle || v.Addresses == nil {
		t.Fatalf("bad discovery response: %d %s", w.Code, w.Body)
	}
	if s.conntest.busy() {
		t.Fatal("reading address candidates started a test")
	}
}

func TestConnectionTestPanelRejectsWrongFamiliesBeforePreparingTunnels(t *testing.T) {
	for _, fields := range []url.Values{
		{"action": {"start"}, "path": {"both"}, "ipv4": {"127.0.0.1"}},
		{"action": {"start"}, "path": {"ipv6"}, "ipv6": {"127.0.0.1"}},
		{"action": {"start"}, "path": {"ipv4"}, "ipv4": {"::1"}},
		{"action": {"start"}, "path": {"wrong"}},
	} {
		s := &server{}
		r := httptest.NewRequest(http.MethodPost, "/api/conntest", strings.NewReader(fields.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.handleConnTest(w, r)
		if w.Code != http.StatusBadRequest || s.conntest.busy() {
			t.Fatalf("invalid request %v: %d %s", fields, w.Code, w.Body)
		}
	}
}

func TestConnectionTestSnapshotsOwnTheirPerPathRows(t *testing.T) {
	c := &conntestRunner{v: conntestView{Paths: []conntestPath{{Host: "::1", Rows: []conntestRow{{Status: "testing"}}}}}}
	v := c.view()
	v.Paths[0].Rows[0].Status = "changed"
	v.Paths[0].Host = "changed"
	if got := c.view().Paths[0]; got.Host != "::1" || got.Rows[0].Status != "testing" {
		t.Fatalf("snapshot modified a live path: %+v", got)
	}
}

func TestConnectionTestBatchValidationAndProgress(t *testing.T) {
	for _, raw := range []string{"-1", "129", "2.5", "x"} {
		s := &server{}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/conntest", strings.NewReader("action=start&scope=reverse&measurement=latency&batchSize="+raw))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		s.handleConnTest(w, r)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "transports per batch") || s.conntest.busy() {
			t.Fatalf("invalid batch %q created a run: %d %s", raw, w.Code, w.Body)
		}
	}
	v := conntestView{State: ctRunning}
	p := manage.ConnTestPath{Host: "192.0.2.1", Family: "IPv4", State: ctRunning, Started: time.Now().Unix(), BatchSize: 2, Batch: 2, Batches: 4, Rows: []manage.ConnTestResult{{Transport: "gre", Phase: "batch-queued", Status: "testing"}}}
	v.applyPaths([]manage.ConnTestPath{p}, time.Minute, true)
	if v.Batch != 2 || v.Batches != 4 || v.BatchSize != 2 || v.Paths[0].Batch != 2 || len(v.Rows) != 1 || v.Rows[0].Phase != "batch-queued" {
		t.Fatalf("batch progress missing: %+v", v)
	}
}
