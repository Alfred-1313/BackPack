package manage

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTheBarIsFilledByTheRealShare(t *testing.T) {
	for _, c := range []struct {
		share float64
		want  string
	}{
		{0, "▱▱▱▱▱▱▱▱   0%"},
		{30.0 / 60, "▰▰▰▰▱▱▱▱  50%"},
		{22.0 / 60, "▰▰▰▱▱▱▱▱  37%"},
		{45.0 / 60, "▰▰▰▰▰▰▱▱  75%"},
		{1, "▰▰▰▰▰▰▰▰ 100%"},
	} {
		if got := ctBar(c.share); got != c.want {
			t.Errorf("share %.2f: %q, want %q", c.share, got, c.want)
		}
	}
}

// The progress bar advances through attempts; the echo count is the replies.
func TestARowShowsProgressWhileTestingAndTheVerdictAfter(t *testing.T) {
	running := ConnTestResult{Kind: "reverse", Transport: "stealth", Status: ctTesting, Tried: 30, OK: 20, Total: 60}
	if row := ctRow(running); !strings.Contains(row, "Testing") || !strings.Contains(row, "20/60") ||
		!strings.Contains(row, "▰▰▰▰▱▱▱▱  50%") || !strings.HasPrefix(row, "Reverse") {
		t.Errorf("running row: %q", row)
	}
	done := ConnTestResult{Kind: "reverse", Transport: "stealth", Status: ctUnstable, Tried: 60, OK: 52, Total: 60}
	if row := ctRow(done); !strings.Contains(row, "Unstable") || !strings.Contains(row, "52/60") ||
		!strings.Contains(row, "87%") || !strings.Contains(row, "Stealth") {
		t.Errorf("unstable row: %q", row)
	}
	down := ConnTestResult{Kind: "direct", Transport: "sni", Status: ctDown, Total: 60}
	if row := ctRow(down); !strings.Contains(row, "Down") || !strings.Contains(row, "0/60") ||
		!strings.Contains(row, "▱▱▱▱▱▱▱▱   0%") || !strings.Contains(row, "Direct") {
		t.Errorf("down row: %q", row)
	}
	ok := ConnTestResult{Kind: "direct", Transport: "xdi", Status: ctOK, Tried: 60, OK: 60, Total: 60}
	if row := ctRow(ok); !strings.Contains(row, "OK") || !strings.Contains(row, "▰▰▰▰▰▰▰▰ 100%") || !strings.Contains(row, "xDi") {
		t.Errorf("ok row: %q", row)
	}
}

func TestTheVerdictIsGroupedAndListsWhatWorks(t *testing.T) {
	table := ConnTestTable([]ConnTestResult{
		{Kind: "reverse", Transport: "kcp", Status: ctDown, Total: 60},
		{Kind: "direct", Transport: "udp", Status: ctOK, OK: 60, Tried: 60, Total: 60, RTTms: 73, Mbps: 28},
		{Kind: "reverse", Transport: "tcp", Status: ctUnstable, OK: 29, Tried: 60, Total: 60},
		{Kind: "direct", Transport: "pck", Status: ctOK, OK: 60, Tried: 60, Total: 60, RTTms: 69, Mbps: 29.9},
		{Kind: "direct", Transport: "quic", Status: ctDown, Total: 60},
	})
	order := []string{"REVERSE", "Reverse  TCP", "Reverse  KCP FEC", "DIRECT", "Direct   PCK", "Direct   UDP", "Direct   QUIC", "Works Steadily:",
		"🟢 Direct PCK                 69ms    29.9 Mbps", "🟢 Direct UDP                 73ms    28.0 Mbps"}
	at := 0
	for _, want := range order {
		i := strings.Index(table[at:], want)
		if i < 0 {
			t.Fatalf("%q missing or out of order in\n%s", want, table)
		}
		at += i + len(want)
	}
}

func TestConnTestTableExplainsLocalFailuresWithoutClaimingFiltering(t *testing.T) {
	table := ConnTestTable([]ConnTestResult{
		{Kind: "reverse", Transport: "naive", Status: ctSkipped, Detail: "helper unavailable"},
		{Kind: "reverse", Transport: "xhttp", Status: ctDown, Detail: "test stopped"},
		{Kind: "reverse", Transport: "reality", Status: ctUnstable, Detail: "bulk transfer failed"},
	})
	for _, want := range []string{"Naive / HTTP2", "XHTTP / TLS", "REALITY / Vision", "helper unavailable", "test stopped", "bulk transfer failed"} {
		if !strings.Contains(table, want) {
			t.Errorf("table is missing %q", want)
		}
	}
	if strings.Contains(table, "filtered for every transport") {
		t.Fatal("local failures were reported as route filtering")
	}
}

// Only the rows that changed are written again.
func TestTheLiveTableRewritesOnlyWhatChanged(t *testing.T) {
	var out bytes.Buffer
	b := &ctBoard{out: &out, title: "1.2.3.4", tty: true}
	b.set(0, ConnTestResult{Kind: "reverse", Transport: "tcp", Status: ctTesting, Total: 60})
	b.set(1, ConnTestResult{Kind: "direct", Transport: "pck", Status: ctTesting, Phase: ctPhaseStageQueued, Total: 60})
	b.draw()
	if !strings.Contains(out.String(), "CONNECTION TEST — 1.2.3.4") {
		t.Fatalf("first draw: %q", out.String())
	}
	if !strings.Contains(out.String(), "DIRECT\nDirect") {
		t.Fatalf("waiting row missing: %q", out.String())
	}
	out.Reset()
	b.draw()
	if out.Len() != 0 {
		t.Errorf("nothing changed, yet %q was written", out.String())
	}
	b.set(0, ConnTestResult{Kind: "reverse", Transport: "tcp", Status: ctTesting, Tried: 1, OK: 1, Total: 60})
	b.draw()
	if n := strings.Count(out.String(), "\033[2K"); n != 1 || !strings.Contains(out.String(), "1/60") {
		t.Errorf("one row changed; %d lines rewritten: %q", n, out.String())
	}
}

func TestConnTestBoardKeepsEveryRowVisible(t *testing.T) {
	b := &ctBoard{}
	b.setAll([]ConnTestResult{
		{Kind: "spoof", Transport: ctSpoofToIran, Status: ctTesting, Phase: ctPhaseStageQueued},
		{Kind: "direct", Transport: "gre", Status: ctTesting, Total: 60, Tried: 22, OK: 22},
		{Kind: "reverse", Transport: "tcp", Status: ctTesting, Phase: "speed-queued", Total: 60, Tried: 60, OK: 60},
		{Kind: "reverse", Transport: "reality", Status: ctSkipped},
	})
	board := strings.Join(b.lines(), "\n")
	reverse := strings.Index(board, "REVERSE\n")
	direct := strings.Index(board, "DIRECT\n")
	spoof := strings.Index(board, "SPOOF\n")
	if reverse < 0 || direct <= reverse || spoof <= direct || !strings.Contains(board, "22/60") ||
		!strings.Contains(board, "REALITY") || !strings.Contains(board, "Kharej→Iran") {
		t.Fatalf("wrong live table:\n%s", board)
	}
}

func TestConnTestBoardFitsShortTerminalsWithoutLosingGroups(t *testing.T) {
	board := &ctBoard{title: "1.2.3.4"}
	for _, kind := range ctTestKinds {
		for range 8 {
			board.rows = append(board.rows, ConnTestResult{Kind: kind, Transport: "tcp", Status: ctTesting, Total: 60})
		}
	}
	window := ctBoardWindow(board.lines(), 12, 52)
	if len(window) >= 12 {
		t.Fatalf("board does not fit: %d lines", len(window))
	}
	for _, kind := range ctTestKinds {
		if !strings.Contains(strings.Join(window, "\n"), strings.ToUpper(kind)+"\n"+ctKind(kind)) {
			t.Errorf("missing %s in %q", kind, window)
		}
	}
	for _, line := range window {
		if utf8.RuneCountInString(line) >= 52 {
			t.Errorf("line may wrap: %q", line)
		}
	}
}

func TestConnTestManagedNamesKeepColumnsAligned(t *testing.T) {
	rows := []ConnTestResult{}
	for _, tr := range []string{"tcp", "naive", "xhttp", "reality"} {
		rows = append(rows, ConnTestResult{Kind: "reverse", Transport: tr, Status: ctOK, RTTms: 26, Mbps: 60.3})
	}
	table := ConnTestTable(rows)
	steady := strings.Split(table, "Works Steadily:")[1]
	column := -1
	for _, line := range strings.Split(steady, "\n") {
		if !strings.Contains(line, "26ms") {
			continue
		}
		at := strings.Index(line, "26ms")
		if column < 0 {
			column = at
		}
		if at != column {
			t.Fatalf("RTT column moved: %q", line)
		}
		if !strings.Contains(line, "  26ms") {
			t.Fatalf("name touches RTT: %q", line)
		}
	}
	header := ctTableHeader("PROGRESS")
	for _, r := range append(rows, ConnTestResult{Kind: "direct", Transport: "omni-ws", Status: ctTesting, Phase: ctPhaseAgain, Tried: 60, OK: 60}) {
		line := ctRow(r)
		if strings.Index(line, ctStatusLabel(r)) != strings.Index(header, "STATUS") ||
			strings.IndexAny(line, "▰▱") != strings.Index(header, "PROGRESS") ||
			utf8.RuneCountInString(line) != utf8.RuneCountInString(ctRule()) {
			t.Fatalf("columns drifted: %q / %q", header, line)
		}
	}
	measured := -1
	for _, tr := range []string{"tcp", "naive", "xhttp", "reality"} {
		table := ConnTestBestTable(ConnTestBest{Transport: "reverse " + tr, Mbps: 60.3})
		for _, line := range strings.Split(table, "\n") {
			if !strings.HasPrefix(line, "Transport") {
				continue
			}
			at := strings.Index(line, "60.3 Mbps")
			if measured < 0 {
				measured = at
			}
			if measured != at {
				t.Fatalf("best settings column moved: %q", line)
			}
		}
	}
}

// set records one tunnel's state.
func (b *ctBoard) set(i int, r ConnTestResult) {
	b.mu.Lock()
	for len(b.rows) <= i {
		b.rows = append(b.rows, ConnTestResult{})
	}
	b.rows[i] = r
	b.mu.Unlock()
}

func TestLiveRowDistinguishesSetupAndSpeedQueues(t *testing.T) {
	skipped := ConnTestResult{Kind: "reverse", Transport: "reality", Status: ctSkipped, Total: 60}
	if got := ctRow(skipped); !strings.Contains(got, "Skipped") || !strings.HasSuffix(got, "—") {
		t.Errorf("skipped row should have no echo measurement: %q", got)
	}
	for _, tc := range []struct {
		phase                   string
		count                   int
		label, echoes, progress string
	}{
		{ctPhaseStageQueued, 0, "Waiting", "—", "—"},
		{ctPhaseTransportQueued, 0, "Queued", "—", "—"},
		{ctPhaseTransportSetup, 0, "Setting up", "—", "—"},
		{ctPhaseTransportCleanup, 0, "Cleaning up", "—", "—"},
		{ctPhaseTransportCleanup, 22, "Cleaning up", "22/60", " 37%"},
		{ctPhaseEchoVerified, 0, "First echo OK", "—", "—"},
		{ctPhaseEchoRetry, 0, "Retry pending", "—", "—"},
		{ctPhaseTransportEcho, 9, "Testing", "9/60", " 15%"},
		{"speed-queued", 60, "Speed queued", "60/60", "100%"},
		{ctPhaseAgain, 60, "Retest queued", "60/60", "100%"},
		{ctPhaseSecond, 60, "Speed retest", "60/60", "100%"},
	} {
		r := ConnTestResult{Kind: "direct", Transport: "gre", Status: ctTesting, Phase: tc.phase, Total: 60, Tried: tc.count, OK: tc.count}
		if got := ctRow(r); !strings.Contains(got, tc.label) || !strings.Contains(got, tc.echoes) || !strings.HasSuffix(got, tc.progress) {
			t.Errorf("%s: %q", tc.phase, got)
		}
	}
}
