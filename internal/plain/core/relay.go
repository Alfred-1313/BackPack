package core

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/backpack/backpack/internal/metrics"

	"github.com/backpack/backpack/internal/utils/handlers"
	"github.com/backpack/backpack/internal/web"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
)

// A FIN ends one direction only. Keep the reverse pump alive for the
// response, but bound idle half-closed connections and interrupt both reads
// on a generation change. A successful write extends only the idle deadline.
const drainIdle = 2 * time.Minute

type relayDrain struct{ timer atomic.Pointer[time.Timer] }

func (d *relayDrain) progress() {
	if timer := d.timer.Load(); timer != nil {
		timer.Reset(drainIdle)
	}
}
func (d *relayDrain) begin(closeBoth func()) {
	timer := time.AfterFunc(drainIdle, closeBoth)
	if !d.timer.CompareAndSwap(nil, timer) {
		timer.Stop()
	}
}
func (d *relayDrain) stop() {
	if timer := d.timer.Swap(nil); timer != nil {
		timer.Stop()
	}
}

// Unwrap accounting and admission only for the FIN. All data still flows
// through the original readers, writers and bandwidth limits.
func writeEnd(c net.Conn) interface{ CloseWrite() error } {
	for range 8 {
		if raw, ok := metrics.Uncount(c); ok {
			c = raw
			continue
		}
		if w, ok := c.(interface{ UnderlyingConn() net.Conn }); ok {
			c = w.UnderlyingConn()
			continue
		}
		end, _ := c.(interface{ CloseWrite() error })
		return end
	}
	return nil
}

// TCPConnectionHandler relays between from and to until both directions finish.
// With proxyProtocol, a PROXY v2 header naming from's peer goes first.
//
// A 16 KiB relay loop. A 64 KiB pooled buffer was tried and kept off:
// on a plain tcp tunnel it held the upload to 60 Mbit/s where this carries
// 810 (soak, 100 ms path, BBR) — the kharej side's loopback connection to the
// service has the 32 KiB buffers the plain engine pins there, and reads larger than
// that stalled it.
func TCPConnectionHandler(ctx context.Context, proxyProtocol bool, from net.Conn, to net.Conn, logger *logrus.Logger, usage *web.Usage, remotePort int, sniffer bool) {
	closeBoth := sync.OnceFunc(func() { from.Close(); to.Close() })
	stop := context.AfterFunc(ctx, closeBoth)
	defer stop()
	defer closeBoth()
	if proxyProtocol {
		if err := handlers.WriteProxyProtocol(from, to); err != nil {
			logger.Error(err)
			return
		}
	}
	var drain relayDrain
	defer drain.stop()
	pump := func(src, dst net.Conn) {
		err := transferData(src, dst, logger, usage, remotePort, sniffer, &drain)
		if errors.Is(err, io.EOF) {
			if end := writeEnd(dst); end != nil && end.CloseWrite() == nil {
				drain.begin(closeBoth)
				return
			}
		}
		closeBoth()
	}
	done := make(chan struct{})
	go func() { defer close(done); pump(from, to) }()
	pump(to, from)
	<-done
}

func transferData(from net.Conn, to net.Conn, logger *logrus.Logger, usage *web.Usage, remotePort int, sniffer bool, drain *relayDrain) error {
	buf := make([]byte, 16*1024)
	for {
		n, readErr := from.Read(buf)
		// Process bytes returned with EOF before propagating the half-close.
		for sent := 0; sent < n; {
			w, err := to.Write(buf[sent:n])
			if err != nil {
				logger.Trace("unable to write to the connection: ", err)
				return io.ErrClosedPipe
			}
			if w == 0 {
				return io.ErrShortWrite
			}
			drain.progress()
			sent += w
		}
		if n > 0 {
			logger.Tracef("transferred %d bytes", n)
			if sniffer {
				usage.AddOrUpdatePort(remotePort, uint64(n))
			}
		}
		if readErr != nil {
			logger.Trace("reader stopped: ", readErr)
			return readErr
		}
	}
}

// The websocket buffers. A write buffer is in use only while a message is
// being written, so they come from one pool rather than one per connection —
// plain ws is a websocket per user. 64 KiB is the relay's read size, so a
// relayed chunk leaves as one frame and one system call instead of the four
// the plain server's 16 KiB and gorilla's 4 KiB default (client) took.
const (
	wsReadBufferSize  = 16 * 1024
	wsWriteBufferSize = 64 * 1024
	wsRelayBufferSize = 64 * 1024
)

// WSWriteBuffers is the shared write buffer pool for both ends' websockets.
var WSWriteBuffers = &sync.Pool{}

var wsRelayBuffers = sync.Pool{New: func() any {
	b := make([]byte, wsRelayBufferSize)
	return &b
}}

// WSFinProtocol reserves a zero-length binary data message for directional
// EOF on dedicated WS/WSS streams only. Legacy peers retain full-close
// semantics. Mux streams already carry their own FIN.
const WSFinProtocol = "backpack-stream-fin-v1"

func WSConnectionHandler(ctx context.Context, wsConn *WSConn, tcpConn net.Conn, logger *logrus.Logger, usage *web.Usage, remotePort int, sniffer bool) {
	closeBoth := sync.OnceFunc(func() { wsConn.Close(); tcpConn.Close() })
	stop := context.AfterFunc(ctx, closeBoth)
	defer stop()
	defer closeBoth()
	var drain relayDrain
	defer drain.stop()
	finish := func(fin bool) {
		if fin {
			drain.begin(closeBoth)
		} else {
			closeBoth()
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		finish(transferWebSocketToTCP(wsConn, tcpConn, logger, usage, remotePort, sniffer, &drain))
	}()
	finish(transferTCPToWebSocket(tcpConn, wsConn, logger, usage, remotePort, sniffer, &drain))
	<-done
}

func transferWebSocketToTCP(wsConn *WSConn, tcpConn net.Conn, logger *logrus.Logger, usage *web.Usage, remotePort int, sniffer bool, drain *relayDrain) bool {
	bufp := wsRelayBuffers.Get().(*[]byte)
	defer wsRelayBuffers.Put(bufp)
	// Each message is streamed through the buffer rather than read whole into
	// a fresh allocation, which is what ReadMessage did for every message.
	reader, writer := &readerOnly{}, writerOnly{tcpConn}
	for {
		messageType, message, err := wsConn.NextReader()
		if err != nil {
			if errors.Is(err, websocket.ErrCloseSent) || errors.Is(err, io.EOF) {
				logger.Trace("WebSocket reader stream closed or EOF received")
			} else {
				logger.Trace("unable to read from the WebSocket connection: ", err)
			}
			return false
		}

		// Only text or binary messages (control messages like pings are not data).
		if messageType == websocket.TextMessage || messageType == websocket.BinaryMessage {
			reader.r = message
			n, err := io.CopyBuffer(writer, reader, *bufp)
			if n > 0 {
				drain.progress()
				// Backpack: the bytes arrived over the tunnel.
				countIn(int(n))
				if sniffer {
					usage.AddOrUpdatePort(remotePort, uint64(n))
				}
			}
			if err != nil {
				logger.Trace("unable to write to the TCP connection: ", err)
				return false
			}
			if n == 0 && messageType == websocket.BinaryMessage && wsConn.Subprotocol() == WSFinProtocol {
				end := writeEnd(tcpConn)
				return end != nil && end.CloseWrite() == nil
			}
			logger.Tracef("transferred data from WebSocket to TCP: %d bytes", n)
		}
	}
}

func transferTCPToWebSocket(tcpConn net.Conn, wsConn *WSConn, logger *logrus.Logger, usage *web.Usage, remotePort int, sniffer bool, drain *relayDrain) bool {
	bufp := wsRelayBuffers.Get().(*[]byte)
	defer wsRelayBuffers.Put(bufp)
	buf := *bufp
	for {
		n, readErr := tcpConn.Read(buf)
		if n > 0 {
			if err := wsConn.WriteMessage(websocket.BinaryMessage, buf[:n]); err != nil {
				if errors.Is(err, websocket.ErrCloseSent) || errors.Is(err, io.EOF) {
					logger.Trace("WebSocket writer stream closed or EOF received")
				} else {
					logger.Trace("unable to write to the WebSocket connection: ", err)
				}
				return false
			}
			// Backpack: the bytes left over the tunnel.
			drain.progress()
			countOut(n)
			logger.Tracef("transferred data from TCP to WebSocket: %d bytes", n)
			if sniffer {
				usage.AddOrUpdatePort(remotePort, uint64(n))
			}
		}
		// The bytes read with an error still went out first.
		if readErr != nil {
			if errors.Is(readErr, io.EOF) && wsConn.Subprotocol() == WSFinProtocol {
				return wsConn.WriteMessage(websocket.BinaryMessage, nil) == nil
			}
			if errors.Is(readErr, io.EOF) || errors.Is(readErr, net.ErrClosed) {
				logger.Trace("TCP reader stream closed or EOF received")
			} else {
				logger.Trace("unable to read from the TCP connection: ", readErr)
			}
			return false
		}
	}
}

// readerOnly and writerOnly hide ReadFrom/WriteTo, so io.CopyBuffer uses the
// pooled buffer instead of allocating one of its own.
type readerOnly struct{ r io.Reader }

func (r *readerOnly) Read(p []byte) (int, error) { return r.r.Read(p) }

type writerOnly struct{ w io.Writer }

func (w writerOnly) Write(p []byte) (int, error) { return w.w.Write(p) }
