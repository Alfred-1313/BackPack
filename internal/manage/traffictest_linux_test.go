package manage

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/bpf"
)

func TestTrafficSelection(t *testing.T) {
	plan := TrafficOptions{MB: 100, Billing: "rx"}
	p := ConnTestProtocols{}
	count := 0
	for _, kind := range []string{"direct", "reverse"} {
		for _, o := range TrafficTransportOptions(kind) {
			if ConnTestCoreName(o.ID) == "" {
				t.Fatal(o.ID)
			}
			if kind == "direct" {
				p.Direct = append(p.Direct, o.ID)
			} else {
				p.Reverse = append(p.Reverse, o.ID)
			}
			count++
		}
	}
	o, e := TrafficTestSelection(plan, p, true)
	if e != nil {
		t.Fatal(e)
	}
	g, e := ctBatchPlan(o)
	if e != nil || len(g) != count || o.SpoofSrc != "" || !o.LatencyOnly {
		t.Fatal(e, len(g), count)
	}
	for _, group := range g {
		if len(group) != 1 || group[0].Kind == "spoof" {
			t.Fatal(group)
		}
	}
	t.Log("Serial modes", count)
	if os.Getenv("BACKPACK_ISOLATED_VM") == "1" {
		suite, link, err := StartConnTestSuite(o, []string{"127.0.0.1"})
		if err != nil {
			t.Fatal(err)
		}
		defer suite.Close()
		addr, err := parseConnTestLink(link)
		if err != nil {
			t.Fatal("invalid batch command")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		root, err := fetchConnTestLink(ctx, addr)
		if err != nil || root.Batch == nil || len(root.Batch.Catalog) != count {
			t.Fatal("incomplete full catalog on peer", err)
		}
	}
	for _, profile := range trafficIPX {
		id := ctBackhaulIPX + "-" + profile
		if !ctBackhaulTransport(id) || trafficIPXProfile(id) != profile || ConnTestCoreName(id) != "Backhaul" {
			t.Fatal(id)
		}
	}
	for _, p := range []ConnTestProtocols{{}, {Direct: []string{"bogus"}}} {
		if _, e := TrafficTestSelection(plan, p, true); e == nil {
			t.Fatal("accepted invalid selection")
		}
	}
	for _, bad := range []TrafficOptions{{MB: 1001, Billing: "rx"}, {MB: 0, Billing: "both"}, {MB: 2, Billing: "bogus"}} {
		if _, e := TrafficTestSelection(bad, p, true); e == nil {
			t.Fatal("accepted invalid plan")
		}
	}
	if _, e := TrafficTestSelection(plan, p, false); e == nil {
		t.Fatal("accepted unprivileged start")
	}
}

func TestTrafficMedianAndBilling(t *testing.T) {
	r := TrafficReading{}
	for i, rx := range []int64{1100000, 1300000, 2100000} {
		r.Samples[i] = TrafficSample{1000000, rx, 200000}
	}
	for mode, want := range map[string]float64{"rx": 1.3, "both": 1.5, "tx": 0.2} {
		if err := r.summarize(TrafficOptions{MB: 3, Billing: mode}); err != nil || r.Factor != want || r.Variable != (mode != "tx") {
			t.Fatal(err, r)
		}
	}
	r.Samples[1].Useful--
	if r.summarize(TrafficOptions{MB: 3, Billing: "rx"}) == nil {
		t.Fatal("partial result accepted")
	}
	for _, size := range []int{1, 100, 500, 1000} {
		if trafficSize(size, 0)+trafficSize(size, 1)+trafficSize(size, 2) != int64(size)*1000000 {
			t.Fatal(size)
		}
	}
}

func TestTrafficPeerFilter(t *testing.T) {
	for _, addr := range []string{"192.0.2.9", "2001:db8:0:1::1"} {
		peer := net.ParseIP(addr)
		instructions, e := trafficBPF(peer)
		if e != nil {
			t.Fatal(e)
		}
		vm, e := bpf.NewVM(instructions)
		if e != nil {
			t.Fatal(e)
		}
		size, off, typ := 4, 26, 0x800
		if peer.To4() == nil {
			size, off, typ = 16, 22, 0x86dd
		} else {
			peer = peer.To4()
		}
		for i := range 3 {
			frame := make([]byte, 80)
			binary.BigEndian.PutUint16(frame[12:], uint16(typ))
			if i < 2 {
				copy(frame[off+i*size:], peer)
			}
			got, e := vm.Run(frame)
			if e != nil || (got != 0) != (i < 2) {
				t.Fatal(i, addr, e, got)
			}
		}
	}
	f := trafficFilter{peer: net.ParseIP("192.0.2.9"), mtu: 1500, control: 5000, batch: 5001, port: 3000}
	b := make([]byte, 92)
	ip := b[24:]
	ip[0], ip[9], ip[32] = 0x45, 6, 0x50
	copy(ip[12:], f.peer.To4())
	binary.BigEndian.PutUint16(ip[2:], 2960)
	binary.NativeEndian.PutUint16(b[4:], 1460)
	binary.BigEndian.PutUint16(ip[22:], 4000)
	for _, port := range []int{5000, 5001, 3001, 22, 3000} {
		binary.BigEndian.PutUint16(ip[20:], uint16(port))
		rx, tx, ok := f.count(b)
		if !ok || tx != 0 || (port == 3000 && rx != 3000) || (port != 3000 && rx != 0) {
			t.Fatal(rx, tx, ok)
		}
	}
	binary.NativeEndian.PutUint16(b[4:], 0)
	if _, _, ok := f.count(b); ok {
		t.Fatal("unresolved offload accepted")
	}
	for i := 0; i < len(b); i++ {
		f.count(b[:i])
	}
}

func TestTrafficBoundedStream(t *testing.T) {
	if len(trafficMagic) != len(ctSpeedMagic) {
		t.Fatal("magic mismatch")
	}
	source := trafficSourceFor(ConnTestLink{Tok: ctNewSecret(), TrafficMB: 1})
	for _, mode := range []string{"invalid", "valid", "replay"} {
		a, b := net.Pipe()
		a.SetDeadline(time.Now().Add(10 * time.Second))
		go func() { defer b.Close(); ctServeStream(b, source) }()
		proof := source.proof
		if mode == "invalid" {
			proof = strings.Repeat("x", len(proof))
		}
		if _, e := a.Write([]byte(trafficMagic + proof)); e != nil {
			t.Fatal(e)
		}
		err := trafficReceive(a, -1, trafficWarmup)
		if mode == "valid" {
			if err != nil {
				t.Fatal(err)
			}
			for i := range trafficTrials {
				if err := trafficReceive(a, i, trafficSize(1, i)); err != nil {
					t.Fatal(err)
				}
			}
		} else if err == nil {
			t.Fatal("unauthorized stream")
		}
		a.Close()
	}
}

func TestTrafficUDPEcho(t *testing.T) {
	l, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go ctServeUDPEcho(l)
	c, err := net.Dial("udp", l.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = trafficEcho(context.Background(), c, 333333); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if trafficEcho(ctx, c, 1024) == nil {
		t.Fatal("ignored stop")
	}
}

func TestTrafficLiveCounter(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires isolated Linux network")
	}
	dev, e := net.InterfaceByName("lo")
	if e != nil {
		t.Fatal(e)
	}
	peer := net.ParseIP("127.0.0.2")
	prog, _ := trafficBPF(peer)
	meter, e := startTrafficCounter(dev, peer, prog, 5001, 5002, &connTestCase{})
	if e != nil {
		t.Fatal(e)
	}
	defer meter.close()
	l, e := net.Listen("tcp", "127.0.0.2:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	source := trafficSourceFor(ConnTestLink{Tok: ctNewSecret(), TrafficMB: 1})
	go ctServeTCPEcho(l, &ctEchoes{source: source})
	c, e := net.Dial("tcp", l.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	c.Write([]byte(trafficMagic + source.proof))
	if e := trafficReceive(c, -1, trafficWarmup); e != nil {
		t.Fatal(e)
	}
	for i := range trafficTrials {
		if err := trafficReceive(c, i, trafficSize(1, i)); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(250 * time.Millisecond)
	rx, tx, err := meter.read()
	if err != nil || rx < 1000000 || tx <= 0 {
		t.Fatal(rx, tx, err)
	}
	t.Log("Live test socket", rx, tx)
}

// Run only in a disposable Linux VM with iproute2, veth and the just-built
// binary. The remote CLI gets an isolated network namespace and a private
// point-to-point link. No traffic can be routed to a public server.
func TestTrafficTwoEndpoints(t *testing.T) {
	if os.Getenv("BACKPACK_TRAFFIC_INTEGRATION") != "1" || os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires isolated two-endpoint fixture")
	}
	bin, err := exec.LookPath("backpack")
	if err != nil {
		t.Fatal(err)
	}
	prev := connTestBinary
	connTestBinary = func() (string, error) { return bin, nil }
	defer func() { connTestBinary = prev }()
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()
	ip := func(args ...string) {
		if out, e := exec.CommandContext(ctx, "ip", args...).CombinedOutput(); e != nil {
			t.Fatal(args, e, string(out))
		}
	}
	ip("link", "add", "ttiran", "type", "veth", "peer", "name", "ttremote")
	defer exec.Command("ip", "link", "del", "ttiran").Run()
	ip("addr", "add", "192.0.2.1/30", "dev", "ttiran")
	ip("link", "set", "ttiran", "up")
	var log bytes.Buffer
	child := exec.CommandContext(ctx, "sh", "-ec", `read -r link
 mount -t sysfs sysfs /sys
 ip link set lo up
 ip addr add 192.0.2.2/30 dev ttremote
 ip link set ttremote up
 exec backpack link apply "$link"`)
	child.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNET | syscall.CLONE_NEWNS}
	child.Stdout = &log
	child.Stderr = &log
	feed, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	defer child.Process.Kill()
	ip("link", "set", "ttremote", "netns", strconv.Itoa(child.Process.Pid))
	protocols := ConnTestProtocols{Reverse: []string{"tcp", "ws", "udp"}}
	if os.Getenv("BACKPACK_TRAFFIC_GRE") == "1" {
		protocols.Direct = []string{"gre"}
	}
	opts, err := TrafficTestSelection(TrafficOptions{MB: 1, Billing: "rx"}, protocols, true)
	if err != nil {
		t.Fatal(err)
	}
	opts.Context = ctx
	suite, link, err := StartConnTestSuite(opts, []string{"192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer suite.Close()
	fmt.Fprintln(feed, link)
	feed.Close()
	paths := suite.Run(ctx, func(p []ConnTestPath) {})
	err = child.Wait()
	if err != nil {
		t.Fatalf("peer failed: %v %s", err, strings.ReplaceAll(log.String(), link, "[test command]"))
	}
	if len(paths) != 1 || len(paths[0].Rows) != len(protocols.Reverse)+len(protocols.Direct) {
		t.Fatal("missing test rows")
	}
	for _, row := range paths[0].Rows {
		if row.Traffic == nil || row.Status != ctOK || row.Traffic.Factor < 1 || row.Traffic.Factor > 1.8 {
			t.Errorf("%s %s %s %+v", row.Transport, row.Status, row.Detail, row.Traffic)
			continue
		}
		t.Log("verified isolated tunnel", row.Transport, row.Traffic.Factor)
	}
}
