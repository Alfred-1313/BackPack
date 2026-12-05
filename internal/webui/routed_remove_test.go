package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage"
)

func TestRoutedRemovalAPIAndKharejCommand(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires an isolated fixture with private config and service directories")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte(`#!/bin/sh
if [ "$1" = disable ] && [ "$BP_FAIL_GOST_STOP" = 1 ]; then
	echo 'fixture stop failed' >&2
	exit 1
fi
exit 0
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	const iran, kharej = "qa-gost-iran", "qa-gost-renamed"
	near := `{"ServeNodes":["tcp://0.0.0.0:2444/127.0.0.1:8080"],"ChainNodes":["relay+tls://backpack:fixture@192.0.2.10:2443"]}`
	far := `{"ServeNodes":["relay+tls://backpack:fixture@:2443"]}`
	nearPath := writeGOSTRemovalConfig(t, iran, near)
	farPath := writeGOSTRemovalConfig(t, kharej, far)
	otherPath := writeGOSTRemovalConfig(t, "qa-gost-other", strings.Replace(far, ":2443", ":2445", 1))
	srv := &server{}
	remove := func(name string) *httptest.ResponseRecorder {
		args := url.Values{"name": {"routed:bp-gost-direct-" + name}, "action": {"delete"}, "alsoFarEnd": {"1"}}
		r := httptest.NewRequest(http.MethodPost, "/api/routed/action", strings.NewReader(args.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		srv.handleRoutedAction(w, r)
		return w
	}
	t.Setenv("BP_FAIL_GOST_STOP", "1")
	w := remove(iran)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "fixture stop failed") {
		t.Fatalf("service failure should prevent deletion: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(nearPath); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BP_FAIL_GOST_STOP", "0")
	w = remove(iran)
	var result map[string]string
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatalf("delete response: %d %s", w.Code, w.Body.String())
	}
	command, ok := strings.CutPrefix(result["removeCommand"], "sudo backpack link remove '")
	if !ok || result["status"] != "partial" {
		t.Fatalf("missing removal command: %v", result)
	}
	if _, err := os.Stat(nearPath); !os.IsNotExist(err) {
		t.Fatal("Iran config remained after deletion")
	}
	token := strings.TrimSuffix(command, "'")
	if _, err := manage.RemoveLinkedPeer(token, "qa-gost-other"); err == nil {
		t.Fatal("accepted a mismatched --name")
	}
	duplicate := writeGOSTRemovalConfig(t, "qa-gost-duplicate", far)
	if _, err := manage.RemoveLinkedPeer(token, ""); err == nil {
		t.Fatal("accepted an ambiguous removal command")
	}
	name, err := manage.RemoveLinkedPeer(token, kharej)
	if err != nil || name != kharej {
		t.Fatalf("Kharej removal: %q %v", name, err)
	}
	if _, err := os.Stat(farPath); !os.IsNotExist(err) {
		t.Fatal("Kharej config remained after deletion")
	}
	for _, dir := range []string{otherPath, duplicate} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatal("unrelated config was removed")
		}
	}
	w = remove("qa-gost-other")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "removeCommand") {
		t.Fatalf("Kharej-side delete returned another removal command: %d %s", w.Code, w.Body.String())
	}
}

func writeGOSTRemovalConfig(t *testing.T, name, json string) string {
	t.Helper()
	root := filepath.Join(app.ConfigDir, "gost-direct")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, name)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.MkdirAll(app.ServiceDir, 0755); err != nil {
		t.Fatal(err)
	}
	unit := filepath.Join(app.ServiceDir, "bp-gost-direct-"+name+".service")
	for file, content := range map[string]string{
		filepath.Join(dir, "gost.json"): json,
		filepath.Join(dir, "cert.pem"):  "-----BEGIN CERTIFICATE-----\nb25l\n-----END CERTIFICATE-----\n",
		unit:                            "[Service]\n",
	} {
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Remove(unit) })
	return dir
}
