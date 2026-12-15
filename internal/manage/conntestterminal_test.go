package manage

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCTTerminalTransportCores(t *testing.T) {
	for _, tc := range []struct{ tr, want string }{
		{"cptunnel-xhttp", "CP-Tunnel"}, {"ctunnel-tcp", "C-Tunnel"},
		{"xhttp", "Xray"}, {"tcp", "BackPack"}, {"gre", "BackPack"},
		{"easytier", "EasyTier"}, {"easytier-reverse-ws", "EasyTier"},
		{"matrix-direct", "Tinc"}, {"waterwall-packet", "WaterWall"},
		{"dagger-tcp", "DaggerConnect"}, {"native-dagger-http", "BackPack"},
	} {
		if got := ctTerminalCore(tc.tr); got != tc.want {
			t.Errorf("%s core = %q, want %q", tc.tr, got, tc.want)
		}
	}

	for _, kind := range []string{"direct", "reverse"} {
		options := ConnTestTransportOptions(kind)
		t.Logf("%s: checking %d rows", kind, len(options))
		for _, opt := range options {
			core := ctTerminalCore(opt.ID)
			if id := ctCoreID(opt.ID); id != "" && core == "BackPack" {
				t.Errorf("%s %s: %s labeled BackPack", kind, opt.ID, id)
			}
			row := ConnTestResult{Kind: kind, Transport: opt.ID, Status: ctTesting, Tried: 4, OK: 4, Total: 60, RTTms: 220}
			if opt.ID == "cptunnel-xhttp" {
				t.Log(ctTerminalColumns(&row, 120))
			}
			for _, width := range []int{90, 108, 120} {
				header := ctTerminalColumns(nil, width)
				line := []rune(ctTerminalColumns(&row, width))
				start, end := strings.Index(header, "CORE"), strings.Index(header, "STATUS")
				if start < 0 || end <= start || len(line) < end || strings.TrimSpace(string(line[start:end])) != core || len(line) > width {
					t.Errorf("%s at width %d: expected %q in CORE, got %q", opt.ID, width, core, string(line))
					break
				}
			}
		}
	}
}

func TestCTTerminalPagesIncludeEveryTransportWithinTerminalBounds(t *testing.T) {
	var rows []ConnTestResult
	for i := 0; i < 37; i++ {
		rows = append(rows, ConnTestResult{Kind: ctTestKinds[i%3], Transport: fmt.Sprintf("tr%02d", i), Status: ctTesting, Phase: ctPhaseTransportSetup})
	}
	for _, size := range []struct{ w, h int }{{120, 40}, {100, 24}, {78, 20}, {52, 12}, {40, 8}, {24, 6}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			var seen strings.Builder
			for page := 0; page < len(rows); page++ {
				lines := ctTerminalFrame("IPv4 / 203.0.113.10", rows, []string{"helper details"}, time.Duration(page)*6*time.Second, size.w, size.h)
				if len(lines) >= size.h {
					t.Fatalf("frame exceeds height: %d", len(lines))
				}
				for _, line := range lines {
					if utf8.RuneCountInString(line) >= size.w {
						t.Fatalf("line wraps: %q", line)
					}
					if strings.ContainsAny(line, "\r\x1b") {
						t.Fatalf("control sequence in plain frame: %q", line)
					}
					seen.WriteString(line)
					seen.WriteByte('\n')
				}
			}
			for i := range rows {
				if !strings.Contains(seen.String(), fmt.Sprintf("TR%02d", i)) {
					t.Errorf("transport %d never displayed", i)
				}
			}
		})
	}
}

func TestCTTerminalDistinguishesReadySetupFailureAndRealEchoes(t *testing.T) {
	rows := []ConnTestResult{
		{Kind: "direct", Transport: "gre", Status: ctTesting, Phase: ctPhaseStabilityReady, Total: 60},
		{Kind: "direct", Transport: "easytier", Status: ctDown, Failure: ctFailureSetup, Detail: "helper missing", Total: 60},
	}
	c := ctTerminalCount(rows)
	if c.ready != 1 || c.failed != 1 || c.testing != 0 {
		t.Fatalf("incorrect counts: %+v", c)
	}
	if ctTerminalStage(c, len(rows)) != "READY / WAITING" {
		t.Fatal("ready row incorrectly shown as measuring")
	}
	if line := ctTerminalColumns(&rows[1], 120); strings.Contains(line, "0/60") || !strings.Contains(line, "Setup failed") {
		t.Fatal(line)
	}
	measured := ConnTestResult{Kind: "reverse", Transport: "tcp", Status: ctTesting, Phase: ctPhaseTransportEcho, Total: 60, Tried: 10, OK: 8, RTTms: 42}
	line := ctTerminalColumns(&measured, 120)
	for _, want := range []string{"8/60", "42 ms", "20%", "BackPack"} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q: %s", want, line)
		}
	}
	if strings.Contains(line, "Mbps 0") {
		t.Fatal("invented speed measurement")
	}
}

func TestCTTerminalKeepsCompleteFailureDetailsAfterLiveViewCloses(t *testing.T) {
	detail := "Kharej setup failed: " + strings.Repeat("long-helper-path-", 12) + " license rejected"
	rows := []ConnTestResult{{Kind: "direct", Transport: "pengu-ipx-gre", Status: ctDown, Failure: ctFailureSetup, Detail: detail}}
	report := ctTerminalReport("IPv4 / example", rows, ConnTestBest{}, 52, "Temporary transport cleanup: failed to remove a rule")
	if !strings.Contains(report, "SETUP / FAILURE DETAILS") || !strings.Contains(strings.ReplaceAll(report, "\n", ""), strings.ReplaceAll(detail, " ", "")) {
		// Wrapping changes whitespace, but must never drop any part of the cause.
		for _, word := range strings.Fields(detail) {
			if !strings.Contains(strings.ReplaceAll(report, "\n", ""), word) {
				t.Fatalf("lost detail %q: %s", word, report)
			}
		}
	}
	if !strings.Contains(report, "CLEANUP EVENTS") || !strings.Contains(strings.Join(strings.Fields(report), " "), "failed to remove a rule") {
		t.Fatal("cleanup warning disappeared with live screen")
	}
	for _, line := range strings.Split(report, "\n") {
		if utf8.RuneCountInString(line) >= 52 {
			t.Fatalf("report wraps: %q", line)
		}
	}
}

func TestCTTerminalCapturesWorkerOutputAndRestoresScreenOnce(t *testing.T) {
	var out bytes.Buffer
	b := &ctBoard{out: &out, title: "preview", tty: true, stop: make(chan struct{}), done: make(chan struct{})}
	go b.loop()
	fmt.Fprint(b, "Preparing GOST ")
	fmt.Fprintln(b, "3...")
	if out.Len() != 0 {
		t.Fatal("worker output printed over the live table")
	}
	b.draw()
	if !strings.Contains(out.String(), "Preparing GOST 3...") {
		t.Fatal("setup event missing from live footer")
	}
	b.stopDrawing()
	b.stopDrawing()
	if strings.Count(out.String(), "\033[?25h\033[?1049l") != 1 {
		t.Fatal("cursor/alternate screen was not restored exactly once")
	}
}

func TestCTTerminalRedirectedOutputHasNoANSIOrRepeatedSnapshots(t *testing.T) {
	var out bytes.Buffer
	b := newCTBoard(&out, "redirected")
	fmt.Fprintln(b, "\033[31mPreparing helper\033[0m")
	row := ConnTestResult{Kind: "reverse", Transport: "tcp", Status: ctOK, Tried: 60, OK: 60, Total: 60, RTTms: 20}
	for range 30 {
		b.setAll([]ConnTestResult{row})
	}
	b.finish([]ConnTestResult{row}, ConnTestBest{})
	if strings.Contains(out.String(), "\033[") {
		t.Fatal("ANSI escapes in redirected output")
	}
	if strings.Count(out.String(), "Preparing helper") != 1 || strings.Count(out.String(), "Works Steadily:") != 1 {
		t.Fatal("redirected transcript duplicates live snapshots")
	}
}

func TestCTTerminalConcurrentSetupOutputAndMeasurements(t *testing.T) {
	var out bytes.Buffer
	b := &ctBoard{out: &out, title: "concurrency", tty: true, stop: make(chan struct{}), done: make(chan struct{})}
	go b.loop()
	var workers sync.WaitGroup
	for i := 0; i < 6; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			for n := 0; n < 25; n++ {
				fmt.Fprintf(b, "Preparing helper %d step %d\n", i, n)
				b.setAll([]ConnTestResult{{Kind: "reverse", Transport: "tcp", Status: ctTesting, Phase: ctPhaseTransportEcho, Tried: n, OK: n, Total: 60}})
				b.draw()
			}
		}(i)
	}
	workers.Wait()
	b.stopDrawing()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.notes) > 4 {
		t.Fatal("unbounded log memory")
	}
}

func TestCTTerminalSanitizesControlSequencesBeforeLayout(t *testing.T) {
	line := ctTerminalClip("bad\033[31merror\033[0m\r\x07\ntext", 80)
	if strings.ContainsAny(line, "\033\r\x07\n") || !strings.Contains(line, "baderror") {
		t.Fatal(line)
	}
}

func TestCTTerminalPTYPreview(t *testing.T) {
	if os.Getenv("BP_CT_TERMINAL_PREVIEW") != "1" {
		t.Skip("explicit terminal presentation preview only; no network measurements")
	}
	board := newCTBoard(os.Stdout, "UI PREVIEW / sample results")
	defer board.stopDrawing()
	fmt.Fprintln(board, "Preparing temporary helpers...")
	rows := []ConnTestResult{
		{Kind: "reverse", Transport: "tcp", Status: ctTesting, Phase: ctPhaseTransportSetup, Total: 60},
		{Kind: "reverse", Transport: "backhaul-xtcpmux", Status: ctTesting, Phase: ctPhaseTransportSetup, Total: 60},
		{Kind: "direct", Transport: "gre", Status: ctTesting, Phase: ctPhaseTransportSetup, Total: 60},
	}
	board.setAll(rows)
	time.Sleep(600 * time.Millisecond)
	for i := range rows {
		rows[i].Phase = ctPhaseTransportEcho
		rows[i].Tried = 30
		rows[i].OK = 30
		rows[i].RTTms = 42
	}
	fmt.Fprintln(board, "All selected test engines are ready; measuring replies.")
	board.setAll(rows)
	time.Sleep(600 * time.Millisecond)
	for i := range rows {
		rows[i].Status = ctOK
		rows[i].Phase = ""
		rows[i].Tried = 60
		rows[i].OK = 60
	}
	board.finish(rows, ConnTestBest{Transport: "reverse tcp", RTTms: 42, Preset: PresetTurbo})
}

func TestCTTerminalStartupIsPlainWhenRedirected(t *testing.T) {
	var out bytes.Buffer
	ctMenuStage(&out, "1", "Connecting to Iran", "Fetching test settings")
	ctMenuStartup(&out, &ConnTestIran{link: ConnTestLink{Host: "203.0.113.10", Preset: PresetTurbo}})
	if strings.Contains(out.String(), "\033[") {
		t.Fatal("ANSI colours in redirected startup log")
	}
}

func TestCTTerminalPathWriterPreservesModeAndFinalResults(t *testing.T) {
	var out bytes.Buffer
	b := &ctPathBoard{out: &out}
	fmt.Fprintln(b, "Checking IPv4 path")
	b.update(0, ConnTestPath{Family: "IPv4", Host: "203.0.113.10", State: "running"})
	b.configureTest(ConnTestLink{Host: "203.0.113.10", Preset: PresetTurbo, LatencyOnly: true})
	b.mu.Lock()
	title := b.board.title
	b.mu.Unlock()
	if !strings.Contains(title, "Ping only") || !strings.Contains(title, "Turbo") {
		t.Fatal(title)
	}
	rows := []ConnTestResult{{Kind: "reverse", Transport: "tcp", Status: ctOK, OK: 60, Tried: 60, Total: 60}}
	b.update(0, ConnTestPath{Family: "IPv4", Host: "203.0.113.10", State: "done", Rows: rows})
	b.abandon()
	if !strings.Contains(out.String(), "Works Steadily:") || strings.Contains(out.String(), "\033[") {
		t.Fatal(out.String())
	}
}

func TestCTTerminalDoesNotInventRecommendedSettingsWhenNothingPassed(t *testing.T) {
	report := ctTerminalReport("failed path", []ConnTestResult{{Kind: "direct", Transport: "gre", Status: ctDown, Failure: ctFailureTimeout}}, ConnTestBest{}, 80)
	if !strings.Contains(report, "No transport carried traffic steadily") || strings.Contains(report, "Keepalive") || strings.Contains(report, "no loss") {
		t.Fatal(report)
	}
}

func TestCTTerminalRespectsNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	var out bytes.Buffer
	b := &ctBoard{out: &out, tty: true, title: "no color"}
	b.setAll([]ConnTestResult{{Kind: "direct", Transport: "gre", Status: ctDown, Failure: ctFailureTimeout}})
	b.draw()
	b.stopDrawing()
	if strings.Contains(out.String(), "\033[38;") || strings.Contains(out.String(), "\033[48;") {
		t.Fatal("NO_COLOR was ignored")
	}
	if !strings.Contains(out.String(), "Timeout") {
		t.Fatal("status disappeared without color")
	}
}

func TestCTTerminalInputConsumesFragmentedWheelAndNavigation(t *testing.T) {
	tests := []struct {
		name   string
		chunks []string
		want   int
	}{
		{"SGR wheel down", []string{"\033[<65;12;9M"}, 1},
		{"fragmented wheel up", []string{"\033[", "<6", "4;12;9", "M"}, -1},
		{"modified wheel", []string{"\033[<81;12;9M"}, 1},
		{"X10 wheel", []string{"\033[M", string([]byte{97, 42, 42})}, 1},
		{"keyboard", []string{"\033[B\033[6~\033[A\033[5~\033OB"}, 1},
		{"clicks releases horizontal ignored", []string{"\033[<0;1;1M\033[<65;1;1m\033[<66;1;1M"}, 0},
		{"typed commands ignored", []string{"hello\nrm -rf\n"}, 0},
		{"bounded malformed sequence", []string{"\033[<" + strings.Repeat("9", 1000), "\033[B"}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var d ctTerminalInput
			got := 0
			for _, chunk := range tt.chunks {
				got += d.feed([]byte(chunk))
			}
			if got != tt.want || len(d.pending) > 64 {
				t.Fatalf("delta=%d pending=%q", got, d.pending)
			}
		})
	}
}

func TestCTTerminalWheelSelectsPageAndKeepsFooterStable(t *testing.T) {
	var out bytes.Buffer
	b := &ctBoard{out: &out, title: "wheel", started: time.Now()}
	for i := 0; i < 35; i++ {
		b.rows = append(b.rows, ConnTestResult{Kind: "direct", Transport: fmt.Sprintf("tr%02d", i), Status: ctTesting})
	}
	b.scrollPage(1)
	frame := strings.Join(b.lines(), "\n")
	if !strings.Contains(frame, "Page 2/3") || !strings.Contains(frame, "manual page") || !strings.Contains(frame, "TR13") {
		t.Fatal(frame)
	}
	b.scrollPage(999)
	if !strings.Contains(strings.Join(b.lines(), "\n"), "Page 3/3") {
		t.Fatal("scroll past last page")
	}
	b.scrollPage(-999)
	if !strings.Contains(strings.Join(b.lines(), "\n"), "Page 1/3") {
		t.Fatal("scroll past first page")
	}
	b.mu.Lock()
	b.manualUntil = time.Now().Add(-time.Second)
	b.started = time.Now().Add(-7 * time.Second)
	b.mu.Unlock()
	if !strings.Contains(strings.Join(b.lines(), "\n"), "rotates every 6s") {
		t.Fatal("automatic rotation did not resume")
	}
	b.stopDrawing()
}

func TestCTTerminalPaletteDoesNotChangeEmulatorDefaults(t *testing.T) {
	line := "Held Unstable Testing Timeout"
	colored := ctTerminalColor(line)
	if ansiEscape.ReplaceAllString(colored, "") != line || strings.Contains(colored, "\033[0m") {
		t.Fatal(colored)
	}
	for _, rgb := range []string{"78;154;6", "196;160;0", "6;152;154", "204;0;0"} {
		if !strings.Contains(colored, "\033[38;2;"+rgb+"m") {
			t.Fatal("missing preview colour", rgb)
		}
	}
	report := ctTerminalColorReport("BackPack / Connection Test\n" + line + "\n")
	if !strings.HasSuffix(report, "\033[0m\n") || strings.Contains(report, "\033]") || !strings.Contains(report, "\033[48;2;16;18;21m") {
		t.Fatal(report)
	}
}

func TestCTTerminalScrollPTYPreview(t *testing.T) {
	if os.Getenv("BP_CT_TERMINAL_SCROLL_PREVIEW") != "1" {
		t.Skip("explicit mouse/PTY presentation fixture; no network measurements")
	}
	ctx, cancel := connTestContext()
	defer cancel()
	board := newCTBoard(os.Stdout, "UI PREVIEW / wheel and palette")
	defer board.stopDrawing()
	var rows []ConnTestResult
	for i := 0; i < 39; i++ {
		rows = append(rows, ConnTestResult{Kind: "direct", Transport: fmt.Sprintf("sample%02d", i), Status: ctTesting, Phase: ctPhaseTransportEcho, Tried: 30, OK: 30, Total: 60, RTTms: 42})
	}
	rows[0].Transport = "gre"
	rows[1].Status = ctOK
	rows[1].Phase = ""
	rows[2].Status = ctUnstable
	rows[2].Phase = ""
	rows[3].Status = ctDown
	rows[3].Phase = ""
	rows[3].Failure = ctFailureTimeout
	board.setAll(rows)
	select {
	case <-ctx.Done():
	case <-time.After(20 * time.Second):
	}
	board.finish(rows, ConnTestBest{})
}

func TestCTTerminalFullFramesNeverScrollAndRecoverFromReflow(t *testing.T) {
	var out bytes.Buffer
	b := &ctBoard{out: &out, tty: true, title: "dense selection", started: time.Now()}
	for i := 0; i < 120; i++ {
		b.rows = append(b.rows, ConnTestResult{Kind: ctTestKinds[i%3], Transport: fmt.Sprintf("tr%d", i), Status: ctTesting})
	}
	b.draw()
	if strings.ContainsAny(out.String(), "\r\n") {
		t.Fatal("live frame depends on line feed/output translation")
	}
	if strings.Count(out.String(), "BackPack / Connection Test") != 1 {
		t.Fatal("duplicate live heading")
	}
	out.Reset()
	b.draw()
	if out.Len() != 0 {
		t.Fatal("unchanged frame was repeated")
	}
	b.mu.Lock()
	b.manualPage = 1
	b.manualUntil = time.Now().Add(time.Minute)
	b.mu.Unlock()
	b.draw()
	if !strings.Contains(out.String(), "\033[2J") || strings.Count(out.String(), "BackPack / Connection Test") != 1 {
		t.Fatal("page change did not replace the screen")
	}
	out.Reset()
	b.lastFullDraw = time.Now().Add(-2 * time.Second)
	b.draw()
	if !strings.Contains(out.String(), "\033[2J") {
		t.Fatal("no recovery refresh after terminal reflow")
	}
	out.Reset()
	b.shownWidth--
	b.draw()
	if !strings.Contains(out.String(), "\033[2J") {
		t.Fatal("width-only resize did not reset the screen")
	}
	b.stopDrawing()
	out.Reset()
	b.draw()
	if out.Len() != 0 {
		t.Fatal("a delayed render reopened the stopped live screen")
	}
}

func TestCTTerminalDensePTYPreview(t *testing.T) {
	if os.Getenv("BP_CT_TERMINAL_DENSE_PREVIEW") != "1" {
		t.Skip("explicit full-catalog presentation simulation; no network measurements")
	}
	ctx, cancel := connTestContext()
	defer cancel()
	board := newCTBoard(os.Stdout, "UI SIMULATION / full transport catalog")
	defer board.stopDrawing()
	var rows []ConnTestResult
	for _, kind := range ctTestKinds {
		for _, tr := range ConnTestTransportOptions(kind) {
			rows = append(rows, ConnTestResult{Kind: kind, Transport: tr.ID, Status: ctTesting, Phase: ctPhaseTransportSetup, Total: 60})
		}
	}
	if len(rows) < 60 {
		t.Fatal("fixture does not exercise a full selection")
	}
	updates := time.NewTicker(80 * time.Millisecond)
	defer updates.Stop()
	until := time.NewTimer(25 * time.Second)
	defer until.Stop()
	board.setAll(rows)
	n := 0
	for {
		select {
		case <-ctx.Done():
			board.stopDrawing()
			return
		case <-until.C:
			board.stopDrawing()
			return
		case <-updates.C:
			n++
			for i := range rows {
				if n > 10 {
					rows[i].Phase = ctPhaseTransportEcho
					rows[i].Tried = min(n, 60)
					rows[i].OK = min(n, 60)
					rows[i].RTTms = 42 + i%7
				}
				if n > 25 && i%9 == 0 {
					rows[i].Status = ctDown
					rows[i].Phase = ""
					rows[i].Failure = ctFailureSetup
					rows[i].Detail = "SIMULATION: helper setup error with a long diagnostic message"
				}
			}
			board.setAll(rows)
			fmt.Fprintf(board, "SIMULATION: preparing helper %d with a bounded log event\n", n)
		}
	}
}
