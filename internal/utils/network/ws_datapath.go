package network

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/gorilla/websocket"
)

// WSDataPathProtocol is negotiated on the authenticated control upgrade.
// Only servers which explicitly support the alternate data endpoint receive
// new clients there. Older clients and servers continue to use /tunnel.
const WSDataPathProtocol = "backpack-data-v1"

func IsWSDataPath(path string) bool {
	return strings.HasPrefix(path, "/tunnel") || path == "/data" || strings.HasPrefix(path, "/data/")
}

type WSDataPaths struct {
	supported atomic.Bool
	useLegacy atomic.Bool
}

func (p *WSDataPaths) Configure(control *websocket.Conn) {
	p.useLegacy.Store(false)
	p.supported.Store(control != nil && control.Subprotocol() == WSDataPathProtocol)
}

// Dial prefers the negotiated endpoint and remembers a working fallback.
// A proxy forwarding only the older data endpoint still works. Never try
// the alternate endpoint on an old server, which might upgrade it without
// actually attaching a data connection.
func (p *WSDataPaths) Dial(ctx context.Context, dial func(string, int) (*websocket.Conn, error)) (*websocket.Conn, error) {
	if !p.supported.Load() {
		return dial("/tunnel", 3)
	}
	legacy := p.useLegacy.Load()
	first, second := "/data", "/tunnel"
	if legacy {
		first, second = second, first
	}
	conn, err := dial(first, 1)
	if err == nil || ctx.Err() != nil {
		return conn, err
	}
	conn, err = dial(second, 2)
	if err == nil {
		p.useLegacy.CompareAndSwap(legacy, !legacy)
	}
	return conn, err
}
