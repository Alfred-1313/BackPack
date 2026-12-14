// Package peerprobe verifies a replacement through an engine-owned loopback forward.
package peerprobe

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

const probeTimeout = 650 * time.Millisecond

func Endpoint(port uint16) string {
	return "127.0.0.1:" + strconv.Itoa(int(port))
}

func probeReply(key string, challenge []byte) []byte {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("backpack/setup-peer/v1"))
	mac.Write(challenge)
	return mac.Sum(nil)
}

// Serve starts a bounded, authenticated loopback-only responder.
func Serve(port uint16, key string) (func(), error) {
	if port == 0 {
		return func() {}, nil
	}

	listener, err := net.Listen("tcp4", Endpoint(port))
	if err != nil {
		return nil, fmt.Errorf("start loopback tunnel health responder: %w", err)
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(probeTimeout))
			var challenge [32]byte
			if _, err := io.ReadFull(conn, challenge[:]); err == nil {
				_, _ = conn.Write(probeReply(key, challenge[:]))
			}
			_ = conn.Close()
		}
	}()
	return func() {
		_ = listener.Close()
		<-stopped
	}, nil
}

// Verify checks the new peer over the tunnel's loopback forward.
func Verify(parent context.Context, port uint16, key string) bool {
	_, ok := RoundTrip(parent, port, key)
	return ok
}

// RoundTrip times a challenge through the existing tunnel forward. Opening
// the local socket is not evidence that the other end received any bytes.
func RoundTrip(parent context.Context, port uint16, key string) (time.Duration, bool) {
	if port == 0 || key == "" {
		return 0, false
	}

	ctx, cancel := context.WithTimeout(parent, probeTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", Endpoint(port))
	if err != nil {
		return 0, false
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	var challenge, reply [32]byte
	rand.Read(challenge[:])
	start := time.Now()
	if _, err := conn.Write(challenge[:]); err != nil {
		return 0, false
	}
	_, err = io.ReadFull(conn, reply[:])
	if err != nil || !hmac.Equal(reply[:], probeReply(key, challenge[:])) {
		return 0, false
	}
	return time.Since(start), true
}

// NewPort chooses a presently unused loopback port. Kharej must
// bind it too before it confirms preparation.
func NewPort() (uint16, error) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return uint16(listener.Addr().(*net.TCPAddr).Port), nil
}
