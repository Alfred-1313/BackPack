package transportprobe

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

// PeerCheck is one short-lived, authenticated check between two panels.
// It uses ordinary sockets, a single peer and a single outstanding probe.
type PeerCheck struct {
	mu     sync.Mutex
	state  PeerState
	cancel context.CancelFunc
}

type PeerState struct {
	Role      string  `json:"role"`
	Status    string  `json:"status"`
	Protocol  string  `json:"protocol"`
	Address   string  `json:"address,omitempty"`
	Count     int     `json:"count"`
	Received  int     `json:"received"`
	LossLimit int     `json:"lossLimit"`
	Expires   int64   `json:"expires,omitempty"`
	AverageMS float64 `json:"averageMs,omitempty"`
}

type PeerOffer struct {
	Protocol  string         `json:"protocol"`
	Endpoint  netip.AddrPort `json:"endpoint"`
	Count     int            `json:"count"`
	LossLimit int            `json:"lossLimit"`
	Expires   int64          `json:"expires"`
	Key       []byte         `json:"key"`
}

func (p *PeerCheck) State() PeerState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

func (p *PeerCheck) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		p.state.Status = "stopping"
		p.cancel()
	}
}

func (p *PeerCheck) finish() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cancel()
	p.cancel = nil
	switch {
	case p.state.Status == "stopping":
		p.state.Status = "stopped"
	case p.state.Received == 0:
		p.state.Status = "no reply"
	case (p.state.Count-p.state.Received)*100 > p.state.LossLimit*p.state.Count:
		p.state.Status = "loss exceeded"
	default:
		p.state.Status = "passed"
	}
}

func (p *PeerCheck) record(elapsed time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state.Status == "stopping" {
		return
	}
	p.state.Status = "running"
	p.state.Received++
	p.state.AverageMS += (float64(elapsed)/float64(time.Millisecond) - p.state.AverageMS) / float64(p.state.Received)
}

func (o PeerOffer) valid() bool {
	ip := o.Endpoint.Addr()
	return (o.Protocol == "udp" || o.Protocol == "tcp") && ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() &&
		o.Endpoint.Port() >= 1024 && o.Count >= 1 && o.Count <= 30 && o.LossLimit >= 0 && o.LossLimit <= 100 &&
		o.Expires > time.Now().Unix() && o.Expires <= time.Now().Unix()+121 && len(o.Key) == 32
}

// Each request and reply is bound to the receiver, direction and sequence.
// The offer is shown only in the response that starts the receiver.
func (o PeerOffer) frame(seq byte, reply bool) []byte {
	h := hmac.New(sha256.New, o.Key)
	fmt.Fprintf(h, "%s %s %d %d %d %d %t", o.Endpoint, o.Protocol, o.Count, o.LossLimit, o.Expires, seq, reply)
	return h.Sum([]byte{seq})
}

func (p *PeerCheck) start(ctx context.Context, role string, o PeerOffer, run func(context.Context)) {
	ctx, p.cancel = context.WithDeadline(ctx, time.Unix(o.Expires, 0))
	p.state = PeerState{Role: role, Status: "waiting", Protocol: o.Protocol, Address: o.Endpoint.String(), Count: o.Count, LossLimit: o.LossLimit, Expires: o.Expires}
	go func() { defer p.finish(); run(ctx) }()
}

func (p *PeerCheck) Receive(ctx context.Context, protocol, host string, port, timeout, count, limit int) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		return "", errors.New("stop the current peer test first")
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || port < 0 || port > 65535 || port > 0 && port < 1024 || timeout < 10 || timeout > 120 {
		return "", errors.New("choose a server IPv4, port 0 or 1024–65535 and timeout 10–120 seconds")
	}
	offer := PeerOffer{Protocol: protocol, Endpoint: netip.AddrPortFrom(ip, 65535), Count: count, LossLimit: limit, Expires: time.Now().Unix() + int64(timeout), Key: make([]byte, 32)}
	if !offer.valid() {
		return "", errors.New("choose TCP or UDP, a public IPv4, 1–30 probes and loss 0–100%")
	}
	if _, err := rand.Read(offer.Key); err != nil {
		return "", err
	}
	addr := netip.AddrPortFrom(ip, uint16(port))
	var udp *net.UDPConn
	var tcp *net.TCPListener
	if protocol == "udp" {
		udp, err = net.ListenUDP("udp4", net.UDPAddrFromAddrPort(addr))
		if err != nil {
			return "", err
		}
		offer.Endpoint = netip.AddrPortFrom(ip, uint16(udp.LocalAddr().(*net.UDPAddr).Port))
	} else {
		tcp, err = net.ListenTCP("tcp4", net.TCPAddrFromAddrPort(addr))
		if err != nil {
			return "", err
		}
		offer.Endpoint = netip.AddrPortFrom(ip, uint16(tcp.Addr().(*net.TCPAddr).Port))
	}
	data, _ := json.Marshal(offer)
	p.start(ctx, "receiver", offer, func(ctx context.Context) { p.receive(ctx, offer, tcp, udp) })
	return "bp-peer." + base64.RawURLEncoding.EncodeToString(data), nil
}

func (p *PeerCheck) receive(ctx context.Context, o PeerOffer, tcp *net.TCPListener, udp *net.UDPConn) {
	var peer netip.Addr
	var seen [30]bool
	count := 0
	accept := func(from netip.Addr, b []byte) []byte {
		if len(b) != 33 || int(b[0]) >= o.Count || seen[b[0]] || peer.IsValid() && from != peer || !hmac.Equal(b, o.frame(b[0], false)) {
			return nil
		}
		peer = from
		seen[b[0]] = true
		count++
		p.record(0)
		return o.frame(b[0], true)
	}
	buf := make([]byte, 34)
	if udp != nil {
		defer udp.Close()
		defer context.AfterFunc(ctx, func() { udp.Close() })()
		for count < o.Count && ctx.Err() == nil {
			n, from, err := udp.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			if reply := accept(from.Addr(), buf[:n]); reply != nil {
				_, _ = udp.WriteToUDPAddrPort(reply, from)
			}
		}
		return
	}
	defer tcp.Close()
	defer context.AfterFunc(ctx, func() { tcp.Close() })()
	for count < o.Count && ctx.Err() == nil {
		c, err := tcp.AcceptTCP()
		if err != nil {
			return
		}
		_ = c.SetDeadline(time.Now().Add(1500 * time.Millisecond))
		if _, err := io.ReadFull(c, buf[:33]); err == nil && ctx.Err() == nil {
			if reply := accept(c.RemoteAddr().(*net.TCPAddr).AddrPort().Addr(), buf[:33]); reply != nil {
				_, _ = c.Write(reply)
			}
		}
		c.Close()
	}
}

func (p *PeerCheck) Send(ctx context.Context, code string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		return errors.New("stop the current peer test first")
	}
	const prefix = "bp-peer."
	bad := errors.New("invalid or expired receiver code")
	if len(code) <= len(prefix) || len(code) > 512 || code[:len(prefix)] != prefix {
		return bad
	}
	data, err := base64.RawURLEncoding.DecodeString(code[len(prefix):])
	var o PeerOffer
	if err != nil || json.Unmarshal(data, &o) != nil || !o.valid() {
		return bad
	}
	p.start(ctx, "sender", o, func(ctx context.Context) {
		for i := 0; i < o.Count; i++ {
			if i > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(150 * time.Millisecond):
				}
			}
			now := time.Now()
			if !o.echo(ctx, byte(i)) {
				if i == 0 {
					return
				} // authenticate the receiver before sending a batch
				continue
			}
			p.record(time.Since(now))
		}
	})
	return nil
}

func (o PeerOffer) echo(ctx context.Context, seq byte) bool {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, o.Protocol+"4", o.Endpoint.String())
	if err != nil {
		return false
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	if _, err = c.Write(o.frame(seq, false)); err != nil {
		return false
	}
	buf := make([]byte, 34)
	var n int
	if o.Protocol == "tcp" {
		n, err = io.ReadFull(c, buf[:33])
	} else {
		n, err = c.Read(buf)
	}
	return err == nil && hmac.Equal(buf[:n], o.frame(seq, true))
}
