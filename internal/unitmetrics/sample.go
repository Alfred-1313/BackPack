// Package unitmetrics reads passive Linux measurements for external engines.
package unitmetrics

import (
	"context"
	"net/netip"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
)

type Target struct {
	Unit, Port, Peer string
	Dial             bool
}

type Sample struct {
	Source, Generation, Peer string
	In, Out                  uint64
	RTT                      *int
}

// IPAccounting includes both legs of a relay. Keep it separate from payload
// counters and never use it to enforce quotas or infer connectivity.
func services(data string) map[string]Sample {
	out := make(map[string]Sample)
	for block := range strings.SplitSeq(strings.TrimSpace(data), "\n\n") {
		fields := map[string]string{}
		for line := range strings.SplitSeq(block, "\n") {
			k, v, _ := strings.Cut(line, "=")
			fields[k] = v
		}
		rx, e := strconv.ParseUint(fields["IPIngressBytes"], 10, 64)
		tx, f := strconv.ParseUint(fields["IPEgressBytes"], 10, 64)
		if e == nil && f == nil && rx != ^uint64(0) && tx != ^uint64(0) && fields["IPAccounting"] == "yes" && fields["ActiveState"] == "active" && fields["Id"] != "" {
			out[fields["Id"]] = Sample{Source: "Service IP", Generation: fields["InvocationID"], In: rx, Out: tx}
		}
	}
	return out
}

func number(s string) uint64 { n, _ := strconv.ParseUint(s, 10, 64); return n }

// ss -HtinOe emits one line per established socket. Require the systemd
// cgroup and the tunnel endpoint so forwarded connections cannot supply RTT.
func sockets(data string, targets map[string]Target, result map[string]Sample) {
	ambiguous := map[string]bool{}
	for line := range strings.SplitSeq(data, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		if f[0] == "ESTAB" {
			f = f[1:]
		}
		local, e := netip.ParseAddrPort(f[2])
		remote, err := netip.ParseAddrPort(f[3])
		if e != nil || err != nil || remote.Addr().Unmap().IsLoopback() || remote.Addr().Unmap().IsUnspecified() || remote.Addr().Unmap() == local.Addr().Unmap() {
			continue
		}
		var unit string
		var rx, tx uint64
		var rtt *int
		var stale bool
		for _, field := range f[4:] {
			k, v, _ := strings.Cut(field, ":")
			switch k {
			case "cgroup":
				unit = path.Base(v)
			case "bytes_received":
				rx = number(v)
			case "bytes_acked":
				tx = number(v)
			case "lastack":
				stale = number(v) > 15000
			case "rtt":
				raw, _, _ := strings.Cut(v, "/")
				if ms, err := strconv.ParseFloat(raw, 64); err == nil && ms > 0 && ms < 60000 {
					n := int(ms + 0.5)
					rtt = &n
				}
			}
		}
		t, ok := targets[unit]
		if !ok || ambiguous[unit] {
			continue
		}
		port := local.Port()
		if t.Dial {
			port = remote.Port()
		}
		peer := remote.Addr().Unmap().String()
		if strconv.Itoa(int(port)) != t.Port || (t.Peer != "" && t.Peer != peer) {
			continue
		}
		s := result[unit]
		if s.Peer != "" && s.Peer != peer {
			ambiguous[unit] = true
			s.Peer = ""
			s.RTT = nil
			if s.Source != "Service IP" {
				s = Sample{}
			}
			result[unit] = s
			continue
		}
		s.Peer = peer
		if !stale && rtt != nil && (s.RTT == nil || *rtt < *s.RTT) {
			s.RTT = rtt
		}
		if s.Source != "Service IP" && (rx != 0 || tx != 0) {
			s.Source = "Open TCP"
			s.In += rx
			s.Out += tx
		}
		result[unit] = s
	}
}

func Read(targets []Target) map[string]Sample {
	if len(targets) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	args := []string{"show", "--property=Id,ActiveState,InvocationID,IPAccounting,IPIngressBytes,IPEgressBytes", "--"}
	byUnit := map[string]Target{}
	filters := []string{}
	for _, t := range targets {
		if t.Unit == "" {
			continue
		}
		args = append(args, t.Unit)
		if p, err := strconv.ParseUint(t.Port, 10, 16); err == nil && p > 0 {
			byUnit[t.Unit] = t
			field := "sport"
			if t.Dial {
				field = "dport"
			}
			filters = append(filters, field+" = :"+t.Port)
		}
	}
	if len(args) == 3 {
		return nil
	}
	data, _ := exec.CommandContext(ctx, "systemctl", args...).Output()
	result := services(string(data))
	if len(filters) > 0 {
		if data, err := exec.CommandContext(ctx, "ss", "-HtinOe", "state", "established", "( "+strings.Join(filters, " or ")+" )").Output(); err == nil {
			sockets(string(data), byUnit, result)
		}
	}
	return result
}
