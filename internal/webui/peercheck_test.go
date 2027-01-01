package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/transportprobe"
)

func TestPeerCheckHTTP(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var receiver, sender server
	receiver.ctx, sender.ctx = ctx, ctx
	call := func(s *server, body string, want int) string {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		w := httptest.NewRecorder()
		s.handlePeerCheck(w, httptest.NewRequest(method, "/api/conntest/peer", strings.NewReader(body)))
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("HTTP %d, expected %d and no-store", w.Code, want)
		}
		return w.Body.String()
	}
	for _, raw := range []string{`{"action":"receiver","host":"127.0.0.1"}`, `{"action":"sender","code":"not-a-code"}`, `{"action":"sender","sources":["192.0.2.1"]}`, `{"action":"bad"}`} {
		call(&receiver, raw, http.StatusBadRequest)
	}
	if !strings.Contains(call(&receiver, "", 200), `"code":""`) {
		t.Fatal("unexpected code in status")
	}
	var host string
	for _, ip := range manage.PanelSourceIPv4s() {
		if ip == "192.0.2.9" {
			host = ip
		}
	}
	if host == "" {
		return
	}
	var invite struct {
		Code string `json:"code"`
	}
	if json.Unmarshal([]byte(call(&receiver, `{"action":"receiver","protocol":"udp","host":"192.0.2.9","port":0,"timeout":15,"count":3,"lossLimit":0}`, 200)), &invite) != nil || invite.Code == "" {
		t.Fatal("no invitation")
	}
	if strings.Contains(call(&receiver, "", 200), invite.Code) {
		t.Fatal("leaked invitation")
	}
	call(&sender, `{"action":"sender","code":"`+invite.Code+`"}`, 200)
	for _, s := range []*server{&sender, &receiver} {
		deadline := time.Now().Add(4 * time.Second)
		var state struct {
			Result transportprobe.PeerState `json:"result"`
		}
		for time.Now().Before(deadline) {
			if err := json.Unmarshal([]byte(call(s, "", 200)), &state); err != nil {
				t.Fatal(err)
			}
			if state.Result.Status == "passed" {
				break
			}
			time.Sleep(30 * time.Millisecond)
		}
		if state.Result.Received != 3 || state.Result.Status != "passed" {
			t.Fatal(state.Result)
		}
	}
}
