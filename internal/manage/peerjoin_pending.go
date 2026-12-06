package manage

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// A pending setup has a listener but may not have a tunnel config yet.
// Its command lives only as long as the listener and is never part of inventory JSON.
type PendingPeerSetup struct {
	Name, Direction, Transport, Ports, Preset string
	Failed                                    bool
}

type peerSetupDisplayKey struct{}

func describePeerSetup(ctx context.Context, transport, ports, preset string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, peerSetupDisplayKey{}, PendingPeerSetup{Transport: transport, Ports: ports, Preset: preset})
}

type pendingPeerEntry struct {
	display PendingPeerSetup
	link    SetupLinkInfo
	expires time.Time
}

var pendingPeer = struct {
	sync.Mutex
	entries map[string]*pendingPeerEntry
}{entries: make(map[string]*pendingPeerEntry)}

func rememberPeerSetup(ctx context.Context, info SetupLinkInfo, expires time.Time) (*pendingPeerEntry, error) {
	display, _ := ctx.Value(peerSetupDisplayKey{}).(PendingPeerSetup)
	display.Name, display.Direction = info.Name, info.Kind
	entry := &pendingPeerEntry{display: display, link: info, expires: expires}
	pendingPeer.Lock()
	defer pendingPeer.Unlock()
	if old := pendingPeer.entries[info.Name]; old != nil && time.Now().Before(old.expires) {
		return nil, errors.New("a Setup command is already waiting for this tunnel; reopen it from the tunnel card")
	}
	pendingPeer.entries[info.Name] = entry
	return entry, nil
}

func (p *pendingPeerEntry) finish(failed bool) {
	if p == nil {
		return
	}
	pendingPeer.Lock()
	defer pendingPeer.Unlock()
	if pendingPeer.entries[p.display.Name] != p {
		return
	}
	if failed {
		p.display.Failed = true
		p.link = SetupLinkInfo{}
	} else {
		delete(pendingPeer.entries, p.display.Name)
	}
}

func PendingPeerSetups() []PendingPeerSetup {
	pendingPeer.Lock()
	defer pendingPeer.Unlock()
	now := time.Now()
	var out []PendingPeerSetup
	for _, entry := range pendingPeer.entries {
		if now.Before(entry.expires) {
			out = append(out, entry.display)
		}
	}
	slices.SortFunc(out, func(a, b PendingPeerSetup) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func PendingPeerSetupLink(name string) (SetupLinkInfo, bool, error) {
	pendingPeer.Lock()
	defer pendingPeer.Unlock()
	entry := pendingPeer.entries[name]
	if entry == nil || !time.Now().Before(entry.expires) {
		return SetupLinkInfo{}, false, nil
	}
	if entry.display.Failed {
		return SetupLinkInfo{}, true, errors.New("the other server received a Setup error; check its terminal before preparing a new command")
	}
	return entry.link, true, nil
}
