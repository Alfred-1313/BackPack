package manage

import (
	"context"
	"encoding/base64"
	"net"
	"slices"
	"testing"
	"time"
)

func TestConnTestFirstEchoDeadlineAndPeerSetupFailure(t *testing.T) {
	// Accept connections in the kernel but never reply to their payloads.
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	previous := connTestConnectWait
	connTestConnectWait = 55 * time.Millisecond
	defer func() { connTestConnectWait = previous }()

	c := &connTestCase{kind: "reverse", tr: "tcp", entry: l.Addr().(*net.TCPAddr).Port}
	start := time.Now()
	r := ctProbe(context.Background(), c, 0, nil)
	if r.Status != ctDown || r.Failure != ctFailureTimeout || r.OK != 0 || ctStatusLabel(r) != "Timeout" {
		t.Fatalf("expected a verified-echo timeout, got %+v", r)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("first echo read overran its deadline: %v", elapsed)
	}

	coord := &ctCoordinator{tok: "secret"}
	encoded := base64.RawURLEncoding.EncodeToString([]byte("the listener could not bind"))
	if reply := coord.answer("skip secret reverse/tcp:"+encoded, "127.0.0.1"); reply != "ok" {
		t.Fatalf("setup failure rejected: %q", reply)
	}
	c.peerFailure = func() string { return coord.failureLocked(c.kind, c.tr) }
	r = ctProbe(context.Background(), c, 0, nil)
	if r.Status != ctSkipped || r.Failure != ctFailureSetup || r.Detail != "Kharej: the listener could not bind" ||
		ctStatusLabel(r) != "Setup failed" || coord.failureLocked("reverse", "ws") != "" {
		t.Fatalf("expected a setup failure isolated to TCP, got %+v", r)
	}
}

func TestConnTestSelectionCreatesOnlyRequestedDirectCases(t *testing.T) {
	o, err := ConnTestSelection("direct", "latency", []string{"gre", "omni-udp"}, true)
	if err != nil {
		t.Fatal(err)
	}
	o.Host = "127.0.0.1"
	s, _, err := StartConnTestIran(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !s.link.LatencyOnly || s.link.SpoofSrc != "" {
		t.Fatalf("unexpected measurement or spoof options: %v / %v", s.link.LatencyOnly, s.link.SpoofSrc != "")
	}
	var got []string
	for _, c := range s.cases {
		if c.kind != "direct" || !c.latencyOnly {
			t.Fatalf("unexpected case: %s %s (%v)", c.kind, c.tr, c.latencyOnly)
		}
		got = append(got, c.tr)
	}
	if !slices.Equal(got, []string{"gre", "omni-udp"}) {
		t.Fatalf("started cases %v", got)
	}
}

func TestConnTestSelectionFiltersGroupsAndRejectsInvalidDirectChoices(t *testing.T) {
	for _, test := range []struct {
		scope              string
		root               bool
		rev, direct, spoof bool
	}{
		{"all", true, true, true, true},
		{"all", false, true, false, false},
		{"reverse", true, true, false, false},
		{"direct", true, false, true, false},
		{"spoof", true, false, false, true},
	} {
		o, err := ConnTestSelection(test.scope, "bandwidth", nil, test.root)
		if err != nil || o.selected("reverse", "tcp") != test.rev ||
			o.selected("direct", "gre") != test.direct || (o.SpoofSrc != "") != test.spoof {
			t.Errorf("%s with root=%t: %+v, %v", test.scope, test.root, o, err)
		}
	}
	if _, err := ConnTestSelection("reverse", "latency", []string{"gre"}, true); err == nil {
		t.Error("accepted a Direct selection for Reverse")
	}
	if _, err := ConnTestSelection("direct", "latency", []string{"unknown"}, true); err == nil {
		t.Error("accepted an unknown protocol")
	}
}

func TestConnTestPingOnlyDoesNotQueueBandwidth(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	echoes := &ctEchoes{}
	echoes.add(l)
	defer echoes.close()
	go ctServeTCPEcho(l, echoes)
	previous := connTestSoak
	connTestSoak = 1
	defer func() { connTestSoak = previous }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := &connTestCase{kind: "reverse", tr: "tcp", entry: l.Addr().(*net.TCPAddr).Port, latencyOnly: true}
	r := ctProbe(ctx, c, 0, nil)
	if r.Status != ctOK || r.Phase != "" || r.OK != 1 || r.Mbps != 0 {
		t.Fatalf("ping-only result: %+v", r)
	}
}
