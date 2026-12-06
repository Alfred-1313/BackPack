package gostdirect

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"net"
	"net/netip"
	"time"
)

const (
	peerHello = 1 + iota
	peerChallenge
	peerConfirm
)

const (
	peerPayload = 1 + 16 + 16 + 2 // type, two nonces, TLS time in milliseconds
	peerPacket  = peerPayload + sha256.Size
	peerTimeout = 2 * time.Second
)

func heartbeatKey(password string, certificate []byte) [32]byte {
	block, _ := pem.Decode(certificate)
	if block == nil || block.Type != "CERTIFICATE" {
		return [32]byte{}
	}
	id := sha256.Sum256(block.Bytes)
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write([]byte("backpack/gost-peer/v1"))
	mac.Write(id[:])
	var key [32]byte
	copy(key[:], mac.Sum(nil))
	return key
}

func signPeer(p []byte, key [32]byte) {
	mac := hmac.New(sha256.New, key[:])
	mac.Write(p[:peerPayload])
	mac.Sum(p[:peerPayload])
}

func validPeer(p []byte, key [32]byte) bool {
	if len(p) != peerPacket {
		return false
	}
	mac := hmac.New(sha256.New, key[:])
	mac.Write(p[:peerPayload])
	return hmac.Equal(p[peerPayload:], mac.Sum(nil))
}

// ReportPeer runs after the forwarder verifies the relay certificate over TCP.
// UDP uses the same port number, independent of the application's TCP stream.
// Existing peers can continue using the forwarder even without this exchange.
func ReportPeer(ctx context.Context, c StatusConfig, ping int) error {
	if c.Role != "iran" || c.peerKey == ([32]byte{}) || ping < 0 || ping > 2000 {
		return errors.New("GOST peer health is unavailable")
	}
	return reportPeer(ctx, c.Endpoint, c.peerKey, ping)
}

func reportPeer(ctx context.Context, endpoint string, key [32]byte, ping int) error {
	ctx, cancel := context.WithTimeout(ctx, peerTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp4", endpoint)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	var request [peerPacket]byte
	request[0] = peerHello
	rand.Read(request[1:17])
	binary.BigEndian.PutUint16(request[33:35], uint16(ping))
	signPeer(request[:], key)
	if _, err = conn.Write(request[:]); err != nil {
		return err
	}
	var response [peerPacket + 1]byte
	n, err := conn.Read(response[:])
	if err != nil {
		return err
	}
	if !validPeer(response[:n], key) || response[0] != peerChallenge ||
		!bytes.Equal(response[1:17], request[1:17]) ||
		!bytes.Equal(response[33:35], request[33:35]) {
		return errors.New("invalid GOST peer challenge")
	}
	response[0] = peerConfirm
	signPeer(response[:peerPacket], key)
	_, err = conn.Write(response[:peerPacket])
	return err
}

// ListenPeer only answers authenticated, fixed-size requests and accepts
// a single-use challenge from the same source address. No traffic is relayed.
func ListenPeer(ctx context.Context, c StatusConfig, confirmed func(int)) error {
	if c.Role != "kharej" || c.peerKey == ([32]byte{}) {
		return errors.New("GOST peer health is unavailable")
	}
	listener, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp4", ":"+c.ListenerPort)
	if err != nil {
		return err
	}
	defer listener.Close()
	return servePeer(ctx, listener.(*net.UDPConn), c.peerKey, confirmed)
}

func servePeer(ctx context.Context, conn *net.UDPConn, key [32]byte, confirmed func(int)) error {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	var pending [peerPacket]byte
	var source netip.AddrPort
	var issued time.Time
	var reading [peerPacket + 1]byte
	for {
		n, addr, err := conn.ReadFromUDPAddrPort(reading[:])
		if err != nil {
			return err
		}
		if !validPeer(reading[:n], key) {
			continue
		}
		switch reading[0] {
		case peerHello:
			if time.Since(issued) < peerTimeout {
				continue
			}
			copy(pending[:], reading[:n])
			pending[0] = peerChallenge
			rand.Read(pending[17:33])
			signPeer(pending[:], key)
			source, issued = addr, time.Now()
			_, _ = conn.WriteToUDPAddrPort(pending[:], addr)
		case peerConfirm:
			if addr != source || time.Since(issued) >= peerTimeout ||
				!bytes.Equal(reading[1:peerPayload], pending[1:peerPayload]) {
				continue
			}
			issued = time.Time{}
			if ping := int(binary.BigEndian.Uint16(reading[33:35])); ping <= 2000 {
				confirmed(ping)
			}
		}
	}
}
