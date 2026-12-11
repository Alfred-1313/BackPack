package manage

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/backpack/backpack/internal/app"
)

func TestPeerSetupAuthenticatesAndUsesObservedAddress(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	var calls atomic.Int32
	info, err := startPeerJoin(describePeerSetup(ctx, "l3/gre", "1212", "turbo"), "127.0.0.1", "local-test", "direct", func(_ context.Context, _, peer string) (peerJoinResult, error) {
		calls.Add(1)
		return peerJoinResult{Name: peer}, nil
	}, func() { close(done) })
	if err != nil {
		t.Fatal(err)
	}
	link := FindSetupLink(info.Apply)
	if !info.Pending || !strings.HasPrefix(link, peerJoinScheme) {
		t.Fatal("wait-for-peer setup command was not issued")
	}
	rows := PendingPeerSetups()
	if len(rows) != 1 || rows[0].Name != info.Name || rows[0].Transport != "l3/gre" || rows[0].Ports != "1212" {
		t.Fatalf("the waiting tunnel is missing from inventory: %+v", rows)
	}
	if saved, ok, err := PendingPeerSetupLink(info.Name); !ok || err != nil || saved.Apply != info.Apply {
		t.Fatal("the original Setup command cannot be reopened")
	}
	if _, err := startPeerJoin(ctx, "127.0.0.1", info.Name, "direct", nil, func() {}); err == nil {
		t.Fatal("a second Setup command replaced the waiting command")
	}
	if len(link) > 115 {
		t.Fatalf("IPv4 peer link length %d", len(link))
	}
	invalid, err := decodePeerJoin(link)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		change func(*peerJoinLink)
	}{
		{"key", func(l *peerJoinLink) { l.Key = base64.StdEncoding.EncodeToString(make([]byte, 32)) }},
		{"pin", func(l *peerJoinLink) { l.Pin = base64.RawURLEncoding.EncodeToString(make([]byte, 32)) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			tampered := invalid
			test.change(&tampered)
			data, err := json.Marshal(tampered)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fetchPeerJoin(peerJoinScheme + base64.RawURLEncoding.EncodeToString(data)); err == nil {
				t.Fatal("accepted an invalid setup credential")
			}
			if calls.Load() != 0 {
				t.Fatal("unauthenticated request ran setup")
			}
		})
	}
	legacy, err := json.Marshal(invalid)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{link, peerJoinScheme + base64.RawURLEncoding.EncodeToString(legacy)} {
		result, err := fetchPeerJoin(raw)
		if err != nil || result.Name != "127.0.0.1" || result.setupHost != "127.0.0.1" {
			t.Fatalf("observed peer %q, setup endpoint %q: %v", result.Name, result.setupHost, err)
		}
	}
	if len(PendingPeerSetups()) != 0 {
		t.Fatal("successful peer setup left a duplicate pending card")
	}
	if calls.Load() != 1 {
		t.Fatal("retry launched a second setup")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("temporary setup listener did not shut down")
	}
}

func TestPeerSetupRetriesAnIncompleteReplyOnce(t *testing.T) {
	for _, tc := range []struct {
		name    string
		reply   func(http.ResponseWriter)
		recover bool
	}{
		{"closed", func(w http.ResponseWriter) { panic(http.ErrAbortHandler) }, true},
		{"truncated", func(w http.ResponseWriter) { _, _ = w.Write([]byte("{")) }, true},
		{"closed twice", func(w http.ResponseWriter) { panic(http.ErrAbortHandler) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			key := base64.StdEncoding.EncodeToString(make([]byte, 32))
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/join" || r.Header.Get("Authorization") != "Bearer "+key {
					http.Error(w, "invalid Setup request", http.StatusBadRequest)
					return
				}
				if calls.Add(1) == 1 || !tc.recover {
					tc.reply(w)
					return
				}
				_ = json.NewEncoder(w).Encode(peerJoinResult{Name: "qa-peer"})
			}))
			defer server.Close()
			pin := sha256.Sum256(server.Certificate().Raw)
			data, err := json.Marshal(peerJoinLink{Addr: server.Listener.Addr().String(), Key: key,
				Pin: base64.RawURLEncoding.EncodeToString(pin[:])})
			if err != nil {
				t.Fatal(err)
			}
			out, err := fetchPeerJoin(peerJoinScheme + base64.RawURLEncoding.EncodeToString(data))
			if calls.Load() != 2 {
				t.Fatalf("got %d attempts, want two", calls.Load())
			}
			if tc.recover && (err != nil || out.Name != "qa-peer") {
				t.Fatalf("lost response did not recover: %+v, %v", out, err)
			}
			if !tc.recover && (err == nil || !strings.Contains(err.Error(), "closed before a complete reply")) {
				t.Fatalf("expected a useful error after the second failure, got %v", err)
			}
		})
	}
}

func TestApplyPeerSetupReportsIranAddressForXDI(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires a private Linux fixture for configs and service files")
	}
	const name = "qa-report-xdi"
	const iran = "198.51.100.41"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\n[ \"$1\" != is-active ] || printf 'active\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	if err := os.MkdirAll(app.ServiceDir, 0755); err != nil {
		t.Fatal(err)
	}
	peerName := name + "-kharej"
	configPath := app.ConfigPath(peerName)
	unitPath := filepath.Join(app.ServiceDir, app.ServiceName(peerName))
	for _, path := range []string{configPath, unitPath} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("fixture path already exists: %s", path)
		}
		t.Cleanup(func() { _ = os.Remove(path) })
	}
	raw, err := (ShareLink{Name: name, From: "iran", Kind: "direct", Tr: "xdi", Host: iran,
		Tok: "fixture-xdi-token", Port: "2443", LocalIP: "10.201.31.1/30", PeerIP: "10.201.31.2"}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	info, err := startPeerJoin(ctx, "127.0.0.1", name, "direct", func(context.Context, string, string) (peerJoinResult, error) {
		return peerJoinResult{Link: raw}, nil
	}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	applied, err := ApplySetupLink(FindSetupLink(info.Apply), LinkApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if applied.Name != peerName || applied.Peer != iran || applied.Dials != "" || !applied.Active {
		t.Fatalf("incorrect XDI setup report: %+v", applied)
	}
	saved, err := LoadTunnelConfig(applied.Name)
	if err != nil || saved.L3.Addr != "0.0.0.0:2443" || saved.L3.PeerIP != "10.201.31.1" {
		t.Fatalf("the peer must be reported from the Setup link, not the listen or inner tunnel address: %+v, %v", saved.L3, err)
	}
	again, err := ApplySetupLink(FindSetupLink(info.Apply), LinkApplyOptions{})
	if err != nil || again.Name != applied.Name || !again.Existing {
		t.Fatalf("repeating the same authenticated XDI Setup must reuse its interface: %+v, %v", again, err)
	}
}

func TestKharejSamePeerSetupKeepsItsReverseDirection(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires private configs and units")
	}
	const name = "qa-report-reverse"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\n[ \"$1\" != is-active ] || printf 'active\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	peer := name + "-kharej"
	for _, path := range []string{app.ConfigPath(peer), filepath.Join(app.ServiceDir, app.ServiceName(peer))} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("fixture path exists: %s", path)
		}
		t.Cleanup(func() { _ = os.Remove(path) })
	}
	raw, err := (ShareLink{Name: name, From: "iran", Kind: "reverse", Tr: "tcp", Host: "198.51.100.42", Port: "2443", Tok: strings.Repeat("r", 64)}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		done, err := applyPeerJoinResult(peerJoinResult{Link: raw, setupHost: "198.51.100.42"}, LinkApplyOptions{})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadTunnelConfig(done.Name)
		if err != nil || cfg.Client.RemoteAddr != "198.51.100.42:2443" || cfg.L3.Enabled() {
			t.Fatal("an authenticated reverse Setup was treated as a direct tunnel")
		}
	}
}
