package server

import (
	"context"
	"net"
	"testing"
	"time"
)

// Both transports used to hold a local connection indefinitely when the
// control channel remained online and the peer could not supply data channels.
func TestPendingConnectionExpiresWithoutCarrier(t *testing.T) {
	for _, transport := range []string{"tcp", "ws"} {
		t.Run(transport, func(t *testing.T) {
			local, caller := net.Pipe()
			defer local.Close()
			defer caller.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan struct{})
			c := LocalTCPConn{conn: local, timeCreated: time.Now().Add(-localQueueTimeout + 100*time.Millisecond).UnixMilli()}
			go func() {
				defer close(done)
				if transport == "tcp" {
					(&TcpTransport{}).pairLocal(&tcpGen{ctx: ctx, tunnelChannel: make(chan net.Conn)}, c)
				} else {
					(&WsTransport{}).pairLocal(&wsGen{ctx: ctx, tunnelChannel: make(chan TunnelChannel)}, c)
				}
			}()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("connection held after its deadline")
			}
			if _, err := caller.Write([]byte("x")); err == nil {
				t.Fatal("expired local socket stayed open")
			}
		})
	}
}

func TestWaitForCarrierDoesNotConsumeCarrierForExpiredRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queue := make(chan int, 1)
	queue <- 1
	if _, ok := waitForCarrier(ctx, queue, time.Now().Add(-time.Millisecond)); ok || len(queue) != 1 {
		t.Fatal("expired request consumed a carrier")
	}
	if v, ok := waitForCarrier(ctx, queue, time.Now().Add(time.Second)); !ok || v != 1 {
		t.Fatal("new request could not claim carrier")
	}
	cancel()
	if _, ok := waitForCarrier(ctx, queue, time.Now().Add(time.Second)); ok {
		t.Fatal("cancelled context accepted carrier")
	}
}
