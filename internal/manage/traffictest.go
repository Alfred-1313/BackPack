package manage

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Traffic tests use the same verified, temporary tunnels as Connection Test.
// A single batch is one carrier on one route. No background speed tests run.
type TrafficOptions struct {
	MB        int    `json:"mb"`
	Billing   string `json:"billing"`
	batchPort int
}

func (o TrafficOptions) valid() bool {
	return o.MB >= 1 && o.MB <= 1000 && (o.Billing == "rx" || o.Billing == "both" || o.Billing == "tx")
}

func TrafficTestSelection(plan TrafficOptions, protocols ConnTestProtocols, root bool) (ConnTestOptions, error) {
	if !root {
		return ConnTestOptions{}, errors.New("traffic measurement requires root")
	}
	if !plan.valid() {
		return ConnTestOptions{}, errors.New("choose which traffic counts and enter 1 to 1000 MB")
	}
	scope := "all"
	if len(protocols.Reverse) == 0 {
		scope = "direct"
	}
	if len(protocols.Direct) == 0 {
		scope = "reverse"
	}
	if len(protocols.Reverse)+len(protocols.Direct) == 0 {
		return ConnTestOptions{}, errors.New("select at least one transport")
	}
	o, err := ConnTestSelection(scope, "latency", ConnTestProtocols{Reverse: protocols.Reverse}, root)
	if err != nil {
		return o, err
	}
	o.protocols.Direct, err = ctSelectedFrom("direct", protocols.Direct, o.Direct, TrafficTransportOptions)
	if err != nil {
		return o, err
	}
	o.ExtraTransports = true
	o.SpoofSrc = ""
	o.BatchSize = 1
	o.Traffic = &plan
	return o, nil
}

// The wizard groups IPX encapsulations under one button. Test each one
// separately without adding extra work to an ordinary Connection Test.
var trafficIPX = []string{"bip", "tcp", "udp", "gre", "ipip"}

func trafficIPXProfile(id string) string {
	if id == ctBackhaulIPX {
		return defaultBackhaulIPXProfile
	}
	if suffix, ok := strings.CutPrefix(id, ctBackhaulIPX+"-"); ok && slices.Contains(trafficIPX, suffix) {
		return suffix
	}
	return ""
}

func TrafficTransportOptions(kind string) []ConnTestTransport {
	out := ConnTestTransportOptions(kind)
	if kind == "direct" {
		for _, profile := range trafficIPX {
			id := ctBackhaulIPX + "-" + profile
			out = append(out, ConnTestTransport{ID: id, Name: ctBackhaulLabel(id)})
		}
	}
	return out
}

func (o ConnTestOptions) helperCases() []*connTestCase {
	cases := append(ctExtraCases(), ctDaggerCases()...)
	if o.Traffic != nil {
		for _, profile := range trafficIPX {
			cases = append(cases, &connTestCase{kind: "direct", tr: ctBackhaulIPX + "-" + profile, extra: true})
		}
	}
	return cases
}

func ConnTestCoreName(id string) string { return ctTerminalCore(id) }

const (
	trafficMagic   = "BP-METER/1\n" // same length as ctSpeedMagic
	trafficTimeout = 15 * time.Minute
	trafficTrials  = 3
	trafficWarmup  = 16 << 10
)

type TrafficSample struct {
	Useful int64 `json:"useful"`
	RX     int64 `json:"rx"`
	TX     int64 `json:"tx"`
}
type TrafficReading struct {
	Samples  [trafficTrials]TrafficSample `json:"samples"`
	Factor   float64                      `json:"factor"`
	Variable bool                         `json:"variable"`
	UDP      bool                         `json:"udp"`
	Version  string                       `json:"coreVersion,omitempty"`
	Measured int64                        `json:"measured"`
	Peer     string                       `json:"peer"`
}

func (r *TrafficReading) summarize(plan TrafficOptions) error {
	var values []float64
	for i, s := range r.Samples {
		if !plan.valid() || s.Useful != trafficSize(plan.MB, i) || s.RX < s.Useful || s.TX <= 0 || (r.UDP && s.TX < s.Useful) {
			return errors.New("incomplete IP counters for this path")
		}
		charged := s.RX
		switch plan.Billing {
		case "both":
			charged += s.TX
		case "tx":
			charged = s.TX
		}
		values = append(values, float64(charged)/float64(s.Useful))
	}
	slices.Sort(values)
	r.Factor = values[1]
	r.Variable = values[2] > 1.15*values[0]
	return nil
}

// Size is a total in decimal MB. Divide the remainder without losing bytes.
func trafficSize(mb, i int) int64 {
	n := int64(mb) * 1000000
	return n*int64(i+1)/trafficTrials - n*int64(i)/trafficTrials
}

type trafficSource struct {
	mb    int
	proof string
	used  atomic.Bool
}

func trafficSourceFor(l ConnTestLink) *trafficSource {
	if l.TrafficMB < 1 || l.TrafficMB > 1000 || l.Tok == "" {
		return nil
	}
	return &trafficSource{mb: l.TrafficMB, proof: ctCaseToken(l.Tok, "traffic", strconv.Itoa(l.TrafficMB))}
}

// Only the coordinator with this session secret may request a single bounded
// stream. Never take a byte count from the echo socket.
func (s *trafficSource) send(c net.Conn) {
	token := make([]byte, len(s.proof))
	if _, e := io.ReadFull(c, token); e != nil || !hmac.Equal(token, []byte(s.proof)) || !s.used.CompareAndSwap(false, true) {
		return
	}
	_ = c.SetDeadline(time.Now().Add(trafficTimeout))
	buf := make([]byte, 32<<10)
	for i := -1; i < trafficTrials; i++ {
		var next [1]byte
		if _, e := io.ReadFull(c, next[:]); e != nil || next[0] != byte(i+1) {
			return
		}
		size := int64(trafficWarmup)
		if i >= 0 {
			size = trafficSize(s.mb, i)
		}
		sum := sha256.New()
		// Smooth bursts on fast paths so the counter and echo service
		// can keep up even on a small VPS.
		dst := io.MultiWriter(c, sum)
		for size > 0 {
			chunk := buf[:min(size, int64(len(buf)))]
			rand.Read(chunk)
			if _, err := dst.Write(chunk); err != nil {
				return
			}
			size -= int64(len(chunk))
			if size > 0 {
				time.Sleep(2 * time.Millisecond)
			}
		}
		if _, e := c.Write(sum.Sum(nil)); e != nil {
			return
		}
	}
}

func trafficReceive(c net.Conn, trial int, n int64) error {
	if _, err := c.Write([]byte{byte(trial + 1)}); err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.CopyN(h, c, n); err != nil {
		return err
	}
	var digest [sha256.Size]byte
	if _, err := io.ReadFull(c, digest[:]); err != nil {
		return err
	}
	if !hmac.Equal(h.Sum(nil), digest[:]) {
		return errors.New("payload digest mismatch")
	}
	return nil
}

// A UDP echo is a round trip. Send a bounded window, verify each reply once
// and fail rather than crediting lost, duplicate or corrupted datagrams.
func trafficEcho(ctx context.Context, c net.Conn, n int64) error {
	// Read echoes while writing. Waiting for the whole burst before reading
	// overflows the default Linux UDP receive buffer even on a lossless link.
	data := make([]byte, 384*1024)
	for n > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		size := min(n, int64(len(data)))
		if n > size && n-size < 32 {
			size -= 32
		}
		packets := data[:size]
		rand.Read(packets)
		deadline := time.Now().Add(5 * time.Second)
		if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
			deadline = end
		}
		_ = c.SetDeadline(deadline)
		var batch [][]byte
		pending := make(map[[32]byte]bool, 384)
		for len(packets) > 0 {
			l := min(1024, len(packets))
			if len(packets) > l && len(packets)-l < 32 {
				l -= 32
			}
			b := packets[:l]
			batch = append(batch, b)
			pending[sha256.Sum256(b)] = true
			packets = packets[l:]
		}
		sent := make(chan error, 1)
		go func() {
			for i, b := range batch {
				if err := ctx.Err(); err != nil {
					sent <- err
					return
				}
				if _, err := c.Write(b); err != nil {
					sent <- err
					return
				}
				if i%4 == 3 {
					ctSleep(ctx, time.Millisecond)
				}
			}
			sent <- nil
		}()
		var reply [1025]byte
		for len(pending) > 0 {
			l, err := c.Read(reply[:])
			if err != nil {
				break
			}
			delete(pending, sha256.Sum256(reply[:l]))
		}
		if err := <-sent; err != nil {
			return err
		}
		if len(pending) != 0 {
			return fmt.Errorf("%d missing UDP replies", len(pending))
		}
		n -= size
	}
	return nil
}

type trafficProbe struct {
	options     TrafficOptions
	peer        string
	coord       int
	sender      *trafficSource
	extraPort   string
	coreVersion string
}

type trafficCounter interface {
	read() (rx, tx int64, err error)
	close()
}

func (p *trafficProbe) run(parent context.Context, t *connTestCase, port int, r ConnTestResult, report func(ConnTestResult)) ConnTestResult {
	ctx, cancel := context.WithTimeout(parent, trafficTimeout)
	defer cancel()
	r.Total, r.Tried, r.OK = trafficTrials, 0, 0
	say := func() {
		if report != nil {
			report(r)
		}
	}
	r.Phase, r.Detail = "traffic", "Checking the path"
	say()
	result, err := p.measure(ctx, t, port, func(i int) {
		r.Tried = i + 1
		r.OK = i
		r.Detail = fmt.Sprintf("Measuring %d of %d", i+1, trafficTrials)
		say()
	})
	r.Detail, r.Phase = "", ""
	switch {
	case parent.Err() != nil:
		r.Status, r.Detail = ctStopped, "Stopped"
	case err != nil:
		r.Status, r.Detail = ctDown, ctShortErr(err)
	default:
		r.Status, r.OK, r.Traffic = ctOK, trafficTrials, result
	}
	say()
	return r
}

func (p *trafficProbe) measure(ctx context.Context, t *connTestCase, port int, progress func(int)) (*TrafficReading, error) {
	c, err := ctDial(ctx, t, port)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	_ = c.SetDeadline(time.Now().Add(12 * time.Second))
	if !t.udp {
		if p.sender == nil {
			return nil, errors.New("traffic session not available")
		}
		if _, err = io.WriteString(c, trafficMagic+p.sender.proof); err != nil {
			return nil, err
		}
		if err = trafficReceive(c, -1, trafficWarmup); err != nil {
			return nil, errors.New("download warmup failed, check the tunnel and update Kharej")
		}
	} else if err = trafficEcho(ctx, c, trafficWarmup); err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(deadline)
	}
	peer := strings.Trim(p.peer, "[]")
	counter, err := openTrafficCounter(peer, p.coord, p.options.batchPort, t)
	if err != nil {
		return nil, fmt.Errorf("IP counter unavailable: %w", err)
	}
	defer counter.close()
	result := &TrafficReading{Peer: peer, Version: p.coreVersion, UDP: t.udp}
	for i := range result.Samples {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		ctSleep(ctx, 150*time.Millisecond)
		idleRX, idleTX, e := counter.read()
		if e != nil {
			return nil, e
		}
		if idleRX+idleTX > 4200 {
			return nil, errors.New("other traffic on this path, retry when idle")
		}
		progress(i)
		size := trafficSize(p.options.MB, i)
		if t.udp {
			err = trafficEcho(ctx, c, size)
		} else {
			err = trafficReceive(c, i, size)
		}
		if err != nil {
			return nil, fmt.Errorf("trial %d failed: %w", i+1, err)
		}
		ctSleep(ctx, 150*time.Millisecond)
		rx, tx, e := counter.read()
		if e != nil {
			return nil, e
		}
		result.Samples[i] = TrafficSample{Useful: size, RX: rx, TX: tx}
	}
	if err = result.summarize(p.options); err != nil {
		return nil, err
	}
	result.Measured = time.Now().Unix()
	return result, nil
}
