package manage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPeerSetupAuthenticatesAndUsesObservedAddress(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	var calls atomic.Int32
	info, err := startPeerJoin(describePeerSetup(ctx, "l3/gre", "1212"), "127.0.0.1", "local-test", "direct", func(_ context.Context, _, peer string) (peerJoinResult, error) {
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
		if err != nil || result.Name != "127.0.0.1" {
			t.Fatalf("observed peer %q: %v", result.Name, err)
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
