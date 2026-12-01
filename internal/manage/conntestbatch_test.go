package manage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestConnTestBatchPlanCoversSelectedScopesExactly(t *testing.T) {
	for _, scope := range []string{"all", "reverse", "direct"} {
		t.Run(scope, func(t *testing.T) {
			o, err := ConnTestSelection(scope, "latency", ConnTestProtocols{}, true)
			if err != nil {
				t.Fatal(err)
			}
			o.BatchSize = 2
			groups, err := ctBatchPlan(o)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]bool{}
			for _, kind := range []string{"reverse", "direct"} {
				if kind == "direct" && !o.Direct || !o.selected(kind, "") {
					continue
				}
				for _, c := range ConnTestTransportOptions(kind) {
					want[kind+"/"+c.ID] = true
				}
			}
			if scope == "all" {
				want["spoof/"+ctSpoofToKharej] = true
				want["spoof/"+ctSpoofToIran] = true
			}
			got := map[string]bool{}
			for n, group := range groups {
				if len(group) > 2 || len(group) == 0 || n < len(groups)-1 && len(group) != 2 {
					t.Fatalf("invalid batch %d size %d", n, len(group))
				}
				child := ctBatchOptions(o, group)
				for _, c := range group {
					key := c.Kind + "/" + c.Transport
					if got[key] {
						t.Fatalf("duplicate %s", key)
					}
					got[key] = true
					if !child.selected(c.Kind, c.Transport) {
						t.Fatalf("child lost %s", key)
					}
				}
				for key := range want {
					kind, tr, _ := strings.Cut(key, "/")
					inGroup := false
					for _, c := range group {
						inGroup = inGroup || c.Kind == kind && c.Transport == tr
					}
					if child.selected(kind, tr) != inGroup {
						t.Fatalf("batch %d leaked %s", n, key)
					}
				}
				if child.BatchSize != 0 || !child.LatencyOnly {
					t.Fatal("child changed ping-only mode or recursed into batching")
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("catalog mismatch: got %d, want %d", len(got), len(want))
			}
		})
	}
	o, _ := ConnTestSelection("reverse", "bandwidth", ConnTestProtocols{Reverse: []string{"tcp", "tcpmux", "ws"}}, true)
	if groups, err := ctBatchPlan(o); err != nil || groups != nil {
		t.Fatal("default must keep the existing all-at-once path")
	}
	o.BatchSize = 2
	groups, _ := ctBatchPlan(o)
	if !reflect.DeepEqual(groups, [][]ctBatchCase{{{"reverse", "tcp"}, {"reverse", "tcpmux"}}, {{"reverse", "ws"}}}) {
		t.Fatalf("selection/order/remainder: %v", groups)
	}
	child := ctBatchOptions(o, groups[0])
	if child.LatencyOnly {
		t.Fatal("batching disabled bandwidth")
	}
	if ConnTestEstimate(o) <= ConnTestEstimate(child) {
		t.Fatal("estimate ignores sequential batches")
	}
	for raw, want := range map[string]int{"": 0, "  ": 0, "0": 0, "2": 2, "128": 128} {
		if got, err := ConnTestBatchSize(raw); err != nil || got != want {
			t.Fatalf("%q: %d %v", raw, got, err)
		}
	}
	for _, raw := range []string{"-1", "129", "1.5", "abc", "999999999999999999999"} {
		if _, err := ConnTestBatchSize(raw); err == nil {
			t.Fatalf("accepted invalid size %q", raw)
		}
	}
}

func TestConnTestBatchLinkAndAuthenticatedCleanup(t *testing.T) {
	keyText := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	key, _ := ctExtraCipher(keyText)
	link := ConnTestLink{Host: "192.0.2.1", Coord: 12345, Tok: ctNewSecret(), pairKey: keyText, Batch: &ctBatchInfo{Hosts: []string{"192.0.2.1", "2001:db8::1"}, Count: 2}}
	a, err := parseConnTestLink(link.Short())
	if err != nil || !a.Batch || a.PairKey != keyText || len(a.Routes) != 2 || a.Coord != 12345 {
		t.Fatalf("bad batched link: %v", err)
	}
	link.Batch.Hosts = []string{"192.0.2.1", "192.0.2.2"}
	if _, err := parseConnTestLink(link.Short()); err == nil {
		t.Fatal("accepted two IPv4 paths")
	}
	for _, raw := range [][]byte{{4}, append(make([]byte, connTestFixedLen+ctPairKeySize), []byte("[]")...)} {
		if _, err := ctParseBatchAddr(raw); err == nil {
			t.Fatal("accepted truncated batch link")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	coord := &ctCoordinator{tok: "root-secret", joined: make(chan struct{})}
	slot := &ctBatchSlot{Index: 0, Link: "backpack://t.secret-child-link", ack: make(chan struct{})}
	m := &ctBatchSuite{key: key, ctx: ctx, cancel: cancel, current: slot, acknowledged: map[int]bool{}, root: &ConnTestIran{coord: coord, link: link}}
	coord.batchAnswer = m.answer
	if got := coord.answer("hello root-secret", "192.0.2.2"); got != "batch-required" {
		t.Fatal(got)
	}
	sealed, _ := ctExtraSeal(key, "batch-join", ctBatchAck{})
	if got := coord.answer("batch-join wrong "+sealed, "192.0.2.2"); got != "" {
		t.Fatal("accepted wrong coordinator secret")
	}
	if got := coord.answer("batch-join root-secret invalid", "192.0.2.2"); got != "" {
		t.Fatal("accepted invalid proof")
	}
	select {
	case <-coord.joined:
		t.Fatal("unauthenticated join")
	default:
	}
	if coord.answer("batch-join root-secret "+sealed, "192.0.2.2") != "ok" {
		t.Fatal("valid join rejected")
	}
	reply := coord.answer("batch-next root-secret 0", "192.0.2.2")
	if strings.Contains(reply, slot.Link) {
		t.Fatal("child credentials disclosed in plaintext")
	}
	var decoded ctBatchSlot
	if ctExtraOpen(key, "batch-next", strings.TrimPrefix(reply, "batch "), &decoded) != nil || decoded.Link != slot.Link {
		t.Fatal("child link did not decrypt")
	}
	if ctExtraOpen(key, "batch-ack", strings.TrimPrefix(reply, "batch "), &decoded) == nil {
		t.Fatal("cross-action replay accepted")
	}
	wrong, _ := ctExtraSeal(key, "batch-ack", ctBatchAck{Index: 1, Cleanup: true})
	if coord.answer("batch-ack root-secret "+wrong, "192.0.2.2") != "" {
		t.Fatal("acknowledged a queued batch")
	}
	select {
	case <-slot.ack:
		t.Fatal("cleanup barrier opened early")
	default:
	}
	ack, _ := ctExtraSeal(key, "batch-ack", ctBatchAck{Index: 0, Cleanup: true})
	for range 2 {
		if coord.answer("batch-ack root-secret "+ack, "192.0.2.2") != "ok" {
			t.Fatal("valid/idempotent cleanup ack rejected")
		}
	}
	select {
	case <-slot.ack:
	default:
		t.Fatal("cleanup barrier did not open")
	}
	stop, _ := ctExtraSeal(key, "batch-ack", ctBatchAck{Stop: true, Index: -1})
	if coord.answer("batch-ack root-secret "+stop, "192.0.2.2") != "ok" || ctx.Err() == nil {
		t.Fatal("authenticated stop did not cancel queued work")
	}
}

// Drive the actual scheduler/coordinators, withholding the peer cleanup ack.
// A deliberately exited engine gives a fast setup failure, never a fake timeout.
func TestConnTestBatchSchedulerWaitsForBothCleanupsAndStopCancelsQueue(t *testing.T) {
	previous := connTestBinary
	connTestBinary = func() (string, error) { return "/bin/true", nil }
	defer func() { connTestBinary = previous }()
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprint("stop=", stop), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			o, _ := ConnTestSelection("reverse", "latency", ConnTestProtocols{Reverse: []string{"tcp", "tcpmux"}}, true)
			o.Context = ctx
			o.BatchSize = 1
			suite, raw, err := StartConnTestSuite(o, []string{"127.0.0.1"})
			if err != nil {
				t.Fatal(err)
			}
			defer suite.Close()
			if suite.batch == nil || len(suite.batch.root.engines) != 0 {
				t.Fatal("transports started before their batch")
			}
			a, err := parseConnTestLink(raw)
			if err != nil {
				t.Fatal(err)
			}
			key, _ := ctExtraCipher(a.PairKey)
			done := make(chan []ConnTestPath, 1)
			go func() { done <- suite.Run(ctx, nil) }()
			ask := func(command string) string {
				t.Helper()
				reply, err := ctAskContext(ctx, a.Host, a.Coord, command+" "+a.Tok)
				if err != nil {
					t.Fatal(err)
				}
				return reply
			}
			join, _ := ctExtraSeal(key, "batch-join", ctBatchAck{})
			if reply := suite.batch.root.coord.answer("batch-join "+a.Tok+" "+join, "127.0.0.1"); reply != "ok" {
				t.Fatal(reply)
			}
			waitSlot := func(index int) ctBatchSlot {
				t.Helper()
				for ctx.Err() == nil {
					reply, err := ctAskContext(ctx, a.Host, a.Coord, fmt.Sprintf("batch-next %s %d", a.Tok, index))
					if err == nil && strings.HasPrefix(reply, "batch ") {
						var slot ctBatchSlot
						if err := ctExtraOpen(key, "batch-next", strings.TrimPrefix(reply, "batch "), &slot); err != nil {
							t.Fatal(err)
						}
						return slot
					}
					time.Sleep(10 * time.Millisecond)
				}
				t.Fatal(ctx.Err())
				return ctBatchSlot{}
			}
			slot := waitSlot(0)
			suite.batch.mu.Lock()
			dir := suite.batch.child.dir
			suite.batch.mu.Unlock()
			child, _ := parseConnTestLink(slot.Link)
			if _, err := ctAskContext(ctx, child.Host, child.Coord, "hello "+child.Tok); err != nil {
				t.Fatal(err)
			}
			for ctx.Err() == nil {
				reply, _ := ctAskContext(ctx, child.Host, child.Coord, "result "+child.Tok)
				if strings.HasPrefix(reply, "done ") {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			time.Sleep(80 * time.Millisecond)
			if got := suite.batch.root.coord.answer("batch-next "+a.Tok+" 1", "127.0.0.1"); got != "wait" {
				t.Fatal("next batch started before peer cleanup")
			}
			if stop {
				sealed, _ := ctExtraSeal(key, "batch-ack", ctBatchAck{Index: -1, Stop: true})
				suite.batch.root.coord.answer("batch-ack "+a.Tok+" "+sealed, "127.0.0.1")
			} else {
				sealed, _ := ctExtraSeal(key, "batch-ack", ctBatchAck{Index: 0, Cleanup: true})
				suite.batch.root.coord.answer("batch-ack "+a.Tok+" "+sealed, "127.0.0.1")
				slot = waitSlot(1)
				if _, err := os.Lstat(dir); !os.IsNotExist(err) {
					t.Fatal("next batch published before local cleanup")
				}
				child, _ = parseConnTestLink(slot.Link)
				ctAskContext(ctx, child.Host, child.Coord, "hello "+child.Tok)
				for ctx.Err() == nil {
					reply, _ := ctAskContext(ctx, child.Host, child.Coord, "result "+child.Tok)
					if strings.HasPrefix(reply, "done ") {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				sealed, _ = ctExtraSeal(key, "batch-ack", ctBatchAck{Index: 1, Cleanup: true})
				suite.batch.root.coord.answer("batch-ack "+a.Tok+" "+sealed, "127.0.0.1")
				for ctx.Err() == nil {
					if strings.HasPrefix(ask("result"), "done ") {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			select {
			case paths := <-done:
				if len(paths) != 1 || len(paths[0].Rows) != 2 {
					t.Fatalf("results lost across batches: %+v", paths)
				}
				if stop {
					if paths[0].Batch != 1 || paths[0].Rows[1].Status != ctStopped {
						t.Fatal("stop ran the queued batch")
					}
				} else {
					if paths[0].Batch != 2 || paths[0].State != "done" {
						t.Fatal("did not complete both batches")
					}
					for _, r := range paths[0].Rows {
						if r.Failure != ctFailureSetup {
							t.Fatalf("bad config classified as network timeout: %+v", r)
						}
					}
				}
			case <-ctx.Done():
				t.Fatal("scheduler did not finish", ctx.Err())
			}
			suite.Close()
			if _, err := os.Lstat(suite.batch.root.dir); !os.IsNotExist(err) {
				t.Fatal("root workspace left behind")
			}
		})
	}
}

func TestConnTestBatchQueuedPresentationDoesNotClaimAProbe(t *testing.T) {
	row := ConnTestResult{Kind: "direct", Transport: "gre", Status: ctTesting, Phase: ctPhaseBatchQueued}
	if ctHasEchoCount(row) || ctStatusLabel(row) != "Batch queued" {
		t.Fatal("queued transport shown as tested")
	}
	if counts := ctTerminalCount([]ConnTestResult{row}); counts.ready != 0 || counts.setup != 0 || counts.queued != 1 {
		t.Fatalf("queued transport affects active phase: %+v", counts)
	}
	if ConnTestTimeLeft([]ConnTestResult{{Phase: "speed"}, row}) != 0 {
		t.Fatal("countdown omitted future batches")
	}
	raw, _ := json.Marshal(ctBatchCatalog([][]ctBatchCase{{{"direct", "gre"}}, {{"direct", "gretap"}}}))
	if !strings.Contains(string(raw), "batch-queued") {
		t.Fatal("queued status missing from API")
	}
}

func TestConnTestBatchUnavailablePathNeverStartsItsQueue(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	o, _ := ConnTestSelection("reverse", "latency", ConnTestProtocols{Reverse: []string{"tcp", "tcpmux"}}, true)
	o.Context = ctx
	o.BatchSize = 1
	suite, _, err := StartConnTestSuite(o, []string{"127.0.0.1", "::1"})
	if err != nil {
		t.Fatal(err)
	}
	defer suite.Close()
	if !suite.batch.unavailable(0) || !suite.batch.unavailable(1) || suite.batch.unavailable(2) {
		t.Fatal("preflight rejected the waiting paths")
	}
	if suite.Paths()[0].Rows != nil {
		t.Fatal("unavailable control path looks like protocol measurements")
	}
	suite.batch.root.coord.joinOne.Do(func() { close(suite.batch.root.coord.joined) })
	suite.batch.root.coord.fetchOn.Do(func() { close(suite.batch.root.coord.fetched) })
	paths := suite.Run(ctx, nil)
	for _, p := range paths {
		if p.State != "unavailable" || p.Batch != 0 || len(p.Rows) > 0 {
			t.Fatalf("unreachable path started a batch: %+v", p)
		}
	}
	if suite.batch.current != nil || suite.batch.child != nil {
		t.Fatal("an unavailable path launched transport setup")
	}
}

func TestConnTestBatchPeerStopIsNotASetupFailure(t *testing.T) {
	if !ConnTestPathsStopped([]ConnTestPath{{State: "done"}, {State: "stopped"}}) {
		t.Fatal("peer stop was not recognized")
	}
	if ConnTestPathsStopped([]ConnTestPath{{State: "stopped", Error: "peer cleanup failed"}}) {
		t.Fatal("cleanup failure was hidden as a normal stop")
	}
}
