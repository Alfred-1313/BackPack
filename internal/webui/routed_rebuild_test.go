package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/omni"
)

func TestTunnelEditCanRespondAfterPanelWriteTimeout(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		allowTunnelEditResponse(w)
		time.Sleep(150 * time.Millisecond)
		writeJSON(w, rebuildResponse{Saved: true})
	}))
	server.Config.WriteTimeout = 50 * time.Millisecond
	server.Start()
	defer server.Close()

	client := server.Client()
	client.Timeout = 5 * time.Second
	res, err := client.Post(server.URL, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var result rebuildResponse
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil || !result.Saved {
		t.Fatalf("the edit result did not reach the browser: %+v, %v", result, err)
	}
}

func TestOmniGRERebuildAPIUsesTheWizardPayload(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires the isolated Linux fixture")
	}
	name := "qa-api-gre-edit"
	dir := filepath.Join(app.ConfigDir, "omnitunnel", "inst", name)
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatal("fixture name already exists")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.RemoveAll(dir)
		os.Remove(filepath.Join(app.ServiceDir, omni.ServiceName(name)))
		os.RemoveAll(filepath.Join(app.ServiceDir, omni.ServiceName(name)+".d"))
	})
	files := map[string]string{filepath.Join(dir, "instance.conf"): "TYPE=gre\nROLE=client\nLOCAL_IP=192.0.2.12\nPEER_IP=198.51.100.4\nPORT=4512\nKEY=\nTUN_ADDR=10.10.70.1\nPEER_ADDR=10.10.70.2\nDEV=bpo-api-edit\nMTU=1400\n",
		filepath.Join(dir, "pf.conf"): "tcp:48101:48102\n", filepath.Join(app.ServiceDir, omni.ServiceName(name)): "[Service]\nExecStart=/bin/true\n"}
	for path, text := range files {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	bin := t.TempDir()
	for cmd, script := range map[string]string{"systemctl": "#!/bin/sh\ncase \"$1\" in\nis-active) echo active;;\nis-enabled) echo enabled;;\nesac\nexit 0\n", "ip": "#!/bin/sh\nexit 0\n"} {
		if err := os.WriteFile(filepath.Join(bin, cmd), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	s := &server{ctx: context.Background()}
	id := "routed:backpack-omni-" + name
	get := func() manage.RebuildInfo {
		t.Helper()
		w := httptest.NewRecorder()
		s.handleRoutedRebuild(w, httptest.NewRequest(http.MethodGet, "/api/routed/rebuild?name="+id, nil))
		var info manage.RebuildInfo
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &info) != nil {
			t.Fatalf("GET: %d %s", w.Code, w.Body.String())
		}
		return info
	}
	post := func(revision, kind string, form any) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"name": id, "revision": revision, "kind": kind, "form": form})
		w := httptest.NewRecorder()
		s.handleRoutedRebuild(w, httptest.NewRequest(http.MethodPost, "/api/routed/rebuild", strings.NewReader(string(body))))
		return w
	}
	before := get()
	form := *before.OmniGRE
	form.GREKey = "4513"
	form.Ports = "48103=48104"
	form.AcceptUDP = true
	mtu := 1320
	form.Tuning = manage.SetupTuning{Preset: "aggressive", MTU: &mtu}
	w := post(before.Revision, "routed", form)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"saved":true`) {
		t.Fatalf("actual wizard payload rejected: %d %s", w.Code, w.Body.String())
	}
	after := get()
	if after.OmniGRE.GREKey != "4513" || after.Tuning.Preset != "aggressive" || after.Tuning.MTU == nil || *after.Tuning.MTU != 1320 || !after.AcceptUDP || strings.Join(after.Ports, ",") != "48103=48104" {
		t.Fatalf("saved settings disappeared: %+v", after)
	}
	if w = post(before.Revision, "routed", form); w.Code == http.StatusOK {
		t.Fatal("stale revision accepted")
	}
	// Numeric destination ports are valid in other engines. They must reach
	// destination validation, never be decoded as string-only GRE fields.
	w = post(after.Revision, "unsupported", map[string]any{"name": name, "port": 443})
	if !strings.Contains(w.Body.String(), "unknown replacement transport") {
		t.Fatalf("transport selection did not reach replacement handling: %d %s", w.Code, w.Body.String())
	}
	if get().Revision != after.Revision {
		t.Fatal("invalid replacement altered the existing link")
	}
	w = post(after.Revision, "routed", map[string]any{"name": "another-tunnel", "transport": "gre"})
	if w.Code == http.StatusOK {
		t.Fatal("cross-tunnel mutation accepted")
	}
	previousIP := manage.PublicIPv4
	manage.PublicIPv4 = func() string { return "127.0.0.1" }
	t.Cleanup(func() { manage.PublicIPv4 = previousIP })
	lifetime, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.ctx = lifetime
	w = post(after.Revision, "routed", manage.RoutedPeerForm{Name: name, Transport: "udp", Port: "24443", Ports: "48103=48104", Tuning: manage.SetupTuning{Preset: "turbo"}})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "backpack://b.") || !strings.Contains(w.Body.String(), `"pending":true`) {
		t.Fatalf("changing GRE to UDP could not be staged: %d %s", w.Code, w.Body.String())
	}
	if get().Revision != after.Revision {
		t.Fatal("old link changed before Kharej accepted the replacement")
	}
}
