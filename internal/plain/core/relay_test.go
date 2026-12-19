package core

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
)

func TestRelayCancellationInterruptsIdleSockets(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	x, y := net.Pipe()
	defer y.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		TCPConnectionHandler(ctx, false, a, x, logrus.New(), nil, 0, false)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("relay leaked after cancellation")
	}
}

// A peer without the negotiated subprotocol may send empty messages.
// Never treat those as a FIN, or write one back as a synthetic FIN.
func TestLegacySocketEmptyBinaryIsNotEOF(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{Subprotocols: []string{WSFinProtocol}}
		c, err := u.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		WSConnectionHandler(r.Context(), &WSConn{Conn: c}, a, logrus.New(), nil, 0, false)
	}))
	defer srv.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	b.SetDeadline(time.Now().Add(2 * time.Second))
	for _, payload := range []string{"", "after"} {
		if err := conn.WriteMessage(websocket.BinaryMessage, []byte(payload)); err != nil {
			t.Fatal(err)
		}
	}
	msg := make([]byte, 5)
	if _, err := io.ReadFull(b, msg); err != nil || string(msg) != "after" {
		t.Fatalf("legacy data %q: %v", msg, err)
	}
	b.Close()
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("sent a FIN to an old peer")
	}
}
