package manage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"
)

const ctGameSamples = 300
const ctGameInterval = 100 * time.Millisecond

func (c *connTestCase) soakTotal() int {
	if c.gaming {
		return ctGameSamples
	}
	return connTestSoak
}

// ctGamingProbe pipelines the small echo messages. Serial request/response
// would make a perfectly stable 220ms path miss the 100ms sample schedule.
func ctGamingProbe(ctx context.Context, c *connTestCase, conn net.Conn, r ConnTestResult, report func(ConnTestResult), samples int, interval time.Duration) ConnTestResult {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	r.Total, r.Gaming = samples, true
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		conn.Close()
		r.Status, r.Detail = ctSkipped, "could not prepare gaming probes"
		if report != nil {
			report(r)
		}
		return r
	}
	type sentProbe struct {
		packet   [32]byte
		at       time.Time
		answered bool
	}
	sent := make([]sentProbe, samples)
	type answer struct {
		packet [32]byte
		at     time.Time
	}
	replies := make(chan answer, samples)
	sentTicker := make(chan int, samples)
	var mu sync.Mutex
	start := time.Now()
	deadline := start.Add(time.Duration(samples)*interval + ctEchoWait)
	_ = conn.SetReadDeadline(deadline)
	var workers sync.WaitGroup
	workers.Add(2)
	defer func() { cancel(); conn.Close(); workers.Wait() }()
	// The echo service copies TCP bytes or echoes UDP datagrams unchanged.
	// Decode the original nonce/sequence and timestamp, rejecting duplicates.
	go func() {
		defer workers.Done()
		defer close(replies)
		for {
			var a answer
			if c.udp {
				n, err := conn.Read(a.packet[:])
				if err != nil {
					return
				}
				if n != len(a.packet) {
					continue
				}
			} else {
				if _, err := io.ReadFull(conn, a.packet[:]); err != nil {
					return
				}
			}
			a.at = time.Now()
			select {
			case replies <- a:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		defer workers.Done()
		defer close(sentTicker)
		failed := false
		for i := range samples {
			ctSleep(ctx, time.Until(start.Add(time.Duration(i)*interval)))
			if ctx.Err() != nil {
				return
			}
			var p sentProbe
			copy(p.packet[:16], nonce[:])
			binary.BigEndian.PutUint64(p.packet[16:24], uint64(i))
			p.at = time.Now()
			binary.BigEndian.PutUint64(p.packet[24:], uint64(p.at.UnixNano()))
			sentTicker <- i + 1
			if failed {
				continue
			}
			mu.Lock()
			sent[i] = p
			mu.Unlock()
			_ = conn.SetWriteDeadline(p.at.Add(interval))
			if n, err := conn.Write(p.packet[:]); err != nil || n != len(p.packet) {
				failed = true
			}
		}
	}()
	emit := func() {
		if report != nil {
			report(r)
		}
	}
	rtts := make([]time.Duration, 0, samples)
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
loop:
	for sentTicker != nil || replies != nil {
		select {
		case <-ctx.Done():
			break loop
		case <-timer.C:
			break loop
		case count, ok := <-sentTicker:
			if !ok {
				sentTicker = nil
				continue
			}
			r.Tried = max(r.Tried, count)
			emit()
			if r.OK == samples {
				break loop
			}
		case a, ok := <-replies:
			if !ok {
				replies = nil
				continue
			}
			if !bytes.Equal(a.packet[:16], nonce[:]) {
				continue
			}
			index := binary.BigEndian.Uint64(a.packet[16:24])
			if index >= uint64(samples) {
				continue
			}
			mu.Lock()
			p := &sent[index]
			elapsed := a.at.Sub(p.at)
			valid := !p.answered && !p.at.IsZero() && p.packet == a.packet && elapsed >= 0 && elapsed <= ctEchoWait
			if valid {
				p.answered = true
			}
			mu.Unlock()
			if !valid {
				continue
			}
			r.Tried = max(r.Tried, int(index)+1)
			r.OK++
			rtts = append(rtts, elapsed)
			q := ctQuality(r, rtts)
			r.RTTms, r.JitterMs, r.WorstMs = int(q.Avg.Milliseconds()), int(q.Jitter.Milliseconds()), int(q.Max.Milliseconds())
			emit()
			if r.OK == samples && r.Tried == samples {
				break loop
			}
		}
	}
	c.rtts = rtts
	r.Phase = ""
	switch {
	case ctx.Err() != nil:
		r.Status, r.Detail = ctStopped, "stopped during gaming test"
	case r.OK == 0:
		r.Status, r.Detail = ctDown, "no gaming echoes returned"
	case r.Tried == samples && float64(samples-r.OK)*100/float64(samples) <= 1:
		r.Status, r.Detail = ctOK, ""
	default:
		r.Status, r.Detail = ctUnstable, "gaming loss exceeds 1%"
	}
	emit()
	return r
}

func ctGamingScore(rtt, jitter int, loss float64) float64 {
	return float64(rtt) + 2*float64(jitter) + 10*loss
}

func ctBetterGamingBest(a, b ConnTestBest) bool {
	return a.Gaming && b.Gaming && ctGamingScore(a.RTTms, a.JitterMs, a.LossPct) < ctGamingScore(b.RTTms, b.JitterMs, b.LossPct)
}
