package webui

import (
	"encoding/json"
	"errors"
	"github.com/backpack/backpack/internal/manage/host"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestICMPStatusAndUpdateHaveSeparateEffects(t *testing.T) {
	enabled := true
	writes := 0
	read := func() (bool, error) { return enabled, nil }
	set := func(next bool) (bool, error) { enabled = next; writes++; return next, nil }
	for _, tc := range []struct {
		method, body string
		want         bool
	}{{"GET", "", true}, {"POST", `{"enabled":false}`, false}, {"POST", `{"enabled":true}`, true}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, "/api/network/icmp", strings.NewReader(tc.body))
		serveICMPEcho(w, r, read, set)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var state icmpState
		if json.Unmarshal(w.Body.Bytes(), &state) != nil || state.Enabled != tc.want {
			t.Fatal("incorrect state")
		}
		if state.Commands.Enable != host.ICMPEchoCommand(true) || state.Commands.Disable != host.ICMPEchoCommand(false) {
			t.Fatal("incorrect Kharej commands")
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("status may be cached")
		}
	}
	if writes != 2 {
		t.Fatal("GET changed state")
	}
}
func TestICMPMalformedRequestsNeverChangeKernelSetting(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `{"enabled":null}`, `{"enabled":"false"}`, `{"enabled":0}`, `{"enabled":false,"path":"/tmp/other"}`, `{"enabled":false} {}`, strings.Repeat("x", 300)} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/network/icmp", strings.NewReader(body))
		changed := false
		serveICMPEcho(w, r, func() (bool, error) { return true, nil }, func(bool) (bool, error) { changed = true; return true, nil })
		if w.Code != http.StatusBadRequest || changed {
			t.Fatalf("invalid request had effects: %.70s %d", body, w.Code)
		}
	}
	w := httptest.NewRecorder()
	serveICMPEcho(w, httptest.NewRequest("DELETE", "/api/network/icmp", nil), nil, nil)
	if w.Code != 405 {
		t.Fatal("unexpected method accepted")
	}
	w = httptest.NewRecorder()
	serveICMPEcho(w, httptest.NewRequest("GET", "/api/network/icmp", nil), func() (bool, error) { return false, errors.New("read-only host") }, nil)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "read-only host") {
		t.Fatal("unreadable setting reported as a boolean")
	}
}
