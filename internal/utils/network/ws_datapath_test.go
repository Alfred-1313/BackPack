package network

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestWSDataPathNegotiationAndFallback(t *testing.T) {
	for _, advertised := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "negotiated"}[advertised], func(t *testing.T) {
			u := websocket.Upgrader{}
			if advertised {
				u.Subprotocols = []string{WSDataPathProtocol}
			}
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c, err := u.Upgrade(w, r, nil)
				if err == nil {
					c.Close()
				}
			}))
			defer s.Close()
			d := websocket.Dialer{Subprotocols: []string{WSDataPathProtocol}}
			control, _, err := d.Dial("ws"+strings.TrimPrefix(s.URL, "http")+"/channel", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer control.Close()
			var p WSDataPaths
			p.Configure(control)
			var got []string
			dial := func(path string, retries int) (*websocket.Conn, error) {
				got = append(got, path)
				if path == "/data" {
					return nil, errors.New("route failed")
				}
				return &websocket.Conn{}, nil
			}
			for range 2 {
				if _, err := p.Dial(context.Background(), dial); err != nil {
					t.Fatal(err)
				}
			}
			want := []string{"/tunnel", "/tunnel"}
			if advertised {
				want = []string{"/data", "/tunnel", "/tunnel"}
			}
			if !slices.Equal(got, want) {
				t.Fatal(got, want)
			}
		})
	}
}
