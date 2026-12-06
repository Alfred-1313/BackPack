package gostdirect

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"testing"
	"time"
)

func TestGostPeerHeartbeatAuthenticatesAndRejectsReplay(t *testing.T) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var key [32]byte
	rand.Read(key[:])
	ctx, cancel := context.WithCancel(context.Background())
	observations, stopped := make(chan int, 4), make(chan struct{})
	go func() {
		defer close(stopped)
		_ = servePeer(ctx, listener, key, func(ping int) { observations <- ping })
	}()
	defer func() { cancel(); <-stopped }()
	endpoint := listener.LocalAddr().String()
	if err := reportPeer(ctx, endpoint, key, 42); err != nil {
		t.Fatal(err)
	}
	select {
	case ping := <-observations:
		if ping != 42 {
			t.Fatalf("got %d ms, want 42 ms", ping)
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not verify the real exchange")
	}

	client, err := net.Dial("udp4", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var request [peerPacket]byte
	request[0] = peerHello
	rand.Read(request[1:17])
	binary.BigEndian.PutUint16(request[33:35], 45)
	signPeer(request[:], key)
	request[peerPayload] ^= 1
	if _, err := client.Write(request[:]); err != nil {
		t.Fatal(err)
	}
	_ = client.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var response [peerPacket]byte
	if _, err = client.Read(response[:]); !errors.Is(err, context.DeadlineExceeded) {
		if failure, ok := err.(net.Error); !ok || !failure.Timeout() {
			t.Fatalf("unauthenticated request got an unexpected response: %v", err)
		}
	}
	_ = client.SetDeadline(time.Now().Add(time.Second))
	signPeer(request[:], key)
	if _, err := client.Write(request[:]); err != nil {
		t.Fatal(err)
	}
	n, err := client.Read(response[:])
	if err != nil || !validPeer(response[:n], key) || response[0] != peerChallenge {
		t.Fatalf("did not receive the authenticated challenge: %v", err)
	}
	response[0] = peerConfirm
	signPeer(response[:], key)
	for i := 0; i < 2; i++ {
		if _, err := client.Write(response[:]); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-observations:
	case <-time.After(time.Second):
		t.Fatal("missing confirmation")
	}
	select {
	case <-observations:
		t.Fatal("replayed confirmation extended liveness")
	case <-time.After(100 * time.Millisecond):
	}
}
