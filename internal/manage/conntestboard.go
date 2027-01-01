package manage

import (
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/easytier"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/gostdirect"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/omni"
	"github.com/backpack/backpack/internal/udp2rawcore"
	"github.com/backpack/backpack/internal/waterwall"
	"github.com/backpack/backpack/internal/wattunnelcore"
	"golang.org/x/sys/unix"
)

// The Connection Test's table, drawn while the test runs.
//
// Each tunnel is one row, and a row changes as its echoes come back: STATUS
// reads Testing, ECHOES counts the verified replies, and the progress bar
// fills with the attempts made. When the test ends the table is
// set out once more as the verdict: the rows grouped OK, UNSTABLE, DOWN, each
// bar filled by the echoes that came back, and under it the tunnels that
// carried everything, with their round trip and speed.

// ctBarSegments is how many segments a bar has.
const ctBarSegments = 8

// ctTransportNames are the names the menus use.
var ctTransportNames = map[string]string{
	"paqet-kcp":   "KCP",
	"pahlavi-tcp": "TCP",
	matrix.ID:     matrix.Label, matrix.DirectID: matrix.Label, matrix.ReverseID: matrix.Label,
	"tcp": "TCP", "tcpmux": "TCP MUX", "stealth": "Stealth", "pck": "PCK",
	"ws": "WS", "wss": "WSS", "wsmux": "WS MUX", "wssmux": "WSS MUX",
	"kcp": "KCP FEC", "quic": "QUIC", "udp": "UDP", "udp-padder": "UDP Padder", "xdi": "xDi", ctXdiFEC: "xDi + FEC", "sni": "SNI Spoofing", "spoof": "IP Spoofing", "gre": "GRE",
	"waterwall-packet": fmt.Sprintf("Packet Tunnel / %d", waterwall.TestProtocol), "gretap": "GRETAP", "l2tpv3": "L2TPv3 (IP)", "easytier": easytier.Label + " / TCP",
	"naive": "Naive / HTTP2", "anytls": "AnyTLS", "xhttp": "XHTTP / TLS", "reality": "REALITY / Vision", "gost": "GOST 3",
	"sudoku": "Sudoku", "ledger": "Ledger", "tide": "Tide", "chameleon": "Chameleon", ctStripe: "TCP MUX + Stripe",
	ctSpoofToKharej: "Iran→Kharej", ctSpoofToIran: "Kharej→Iran",
}

// ctNameOf is ctName for a row of the given kind: the reverse xdi is xDiRvs,
// as the setup menu calls it, and the direct carrier stays xDi.
func ctNameOf(kind, tr string) string {
	if kind == "reverse" && tr == "xdi" {
		return "xDiRvs"
	}
	return ctName(tr)
}

func ctName(tr string) string {
	if cptunnelMode(tr) {
		return cptunnelcore.LabelFor(tr)
	}
	if ctunnelMode(tr) {
		return ctunnelcore.LabelFor(tr)
	}
	if udp2rawMode(tr) {
		return udp2rawcore.LabelFor(tr)
	}
	if wattunnelMode(tr) {
		return wattunnelcore.LabelFor(tr)
	}
	if ezTunnelMode(tr) {
		return eztunnelcore.LabelFor(tr)
	}
	if mode, _, ok := ctPenguMode(tr); ok {
		return mode.Label
	}
	if _, scheme, ok := ctEasyTierMode(tr); ok {
		return easytier.Label + " / " + strings.ToUpper(scheme)
	}
	if version := gostdirect.ModeVersion(tr); version != 0 {
		return fmt.Sprintf("GOST %d", version)
	}
	if mode, ok := strings.CutPrefix(tr, ctOmniPrefix); ok {
		return omni.Label(mode)
	}
	if ctBackhaulTransport(tr) {
		return ctBackhaulLabel(tr)
	}
	if label := ctDaggerLabel(tr); label != "" {
		return label
	}
	if n, ok := ctTransportNames[tr]; ok {
		return n
	}
	return strings.ToUpper(tr)
}

func ctKind(kind string) string {
	if kind == "" {
		return ""
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}

// ctBar is a bar filled to share (0–1), with the percentage beside it.
func ctBar(share float64) string {
	share = math.Max(0, math.Min(1, share))
	filled := int(math.Round(share * ctBarSegments))
	return fmt.Sprintf("%s%s %3d%%", strings.Repeat("▰", filled),
		strings.Repeat("▱", ctBarSegments-filled), int(math.Round(share*100)))
}

func ctEmoji(status string) string {
	switch status {
	case ctOK:
		return "🟢"
	case ctDown:
		return "🔴"
	case ctSkipped, ctStopped:
		return "⚪"
	default: // testing, unstable
		return "🟡"
	}
}

const ctRowFormat = "%-7s  %-16s  %-13s  %6s  %s"

func ctTableHeader(meter string) string {
	return fmt.Sprintf(ctRowFormat, "KIND", "TRANSPORT", "STATUS", "ECHOES", meter)
}

// ctRow shows verified replies and, while running, progress through the attempts.
func ctRow(r ConnTestResult) string {
	echoes, progress := "—", ""
	if ctHasEchoCount(r) {
		total := r.Total
		if total <= 0 {
			total = connTestSoak
		}
		done := r.OK
		if r.Status == ctTesting {
			done = r.Tried
		}
		echoes = fmt.Sprintf("%d/%d", r.OK, total)
		progress = ctBar(float64(done) / float64(total))
	}
	return strings.TrimRight(fmt.Sprintf(ctRowFormat, ctKind(r.Kind), ctNameOf(r.Kind, r.Transport),
		ctStatusLabel(r), echoes, progress), " ")
}

func ctHasEchoCount(r ConnTestResult) bool {
	if r.Tried > 0 || r.OK > 0 {
		return true
	}
	switch r.Phase {
	case ctPhaseBatchQueued, ctPhaseStageQueued, ctPhaseTransportQueued, ctPhaseStabilityReady, ctPhaseTransportSetup, ctPhaseTransportConnect,
		ctPhaseInitialEcho, ctPhaseEchoVerified, ctPhaseEchoRetry, ctPhaseTransportCleanup:
		return false
	}
	return r.Status != ctSkipped && r.Status != ctStopped
}

func ctStatusLabel(r ConnTestResult) string {
	switch r.Phase {
	case ctPhaseBatchQueued:
		return "Batch queued"
	case ctPhaseStageQueued:
		return "Waiting"
	case "speed":
		return "Speed test"
	case "speed-queued":
		return "Speed queued"
	case ctPhaseTransportQueued:
		return "Queued"
	case ctPhaseStabilityReady:
		return "Ready"
	case ctPhaseInitialEcho:
		return "First echo"
	case ctPhaseEchoVerified:
		return "First echo OK"
	case ctPhaseEchoRetry:
		return "Retry pending"
	case ctPhaseTransportSetup:
		return "Setting up"
	case ctPhaseTransportConnect:
		return "Connecting"
	case ctPhaseTransportEcho:
		return "Testing"
	case ctPhaseTransportCleanup:
		return "Cleaning up"
	}
	switch r.Failure {
	case ctFailureTimeout:
		return "Timeout"
	case ctFailureCore:
		return "Missing core"
	case ctFailureSetup:
		return "Setup failed"
	}
	if r.Status == ctOK {
		return "OK"
	}
	return ctKind(r.Status)
}

func ctRule() string { return strings.Repeat("─", 63) }

// ConnTestTable is the verdict as text, grouped by transport kind.
func ConnTestTable(results []ConnTestResult) string {
	var b strings.Builder
	for _, kind := range ctTestKinds {
		rows := ctStageRows(results, kind)
		if len(rows) == 0 {
			continue
		}
		fmt.Fprintln(&b, strings.ToUpper(kind))
		fmt.Fprintln(&b, ctTableHeader("STABILITY"))
		for _, group := range ctGroups(rows) {
			for _, r := range group {
				fmt.Fprintln(&b, ctRow(r))
			}
		}
		fmt.Fprintln(&b)
	}
	b.WriteString(ctRule() + "\n\nWorks Steadily:\n\n")
	steady := 0
	for _, group := range ctGroups(results) {
		for _, r := range group {
			if r.Status != ctOK {
				continue
			}
			steady++
			rtt, speed := "-", "-"
			// The spoofing probes carry no reply, so they have no round trip.
			if r.RTTms > 0 {
				rtt = fmt.Sprintf("%dms", r.RTTms)
			} else if r.OK > 0 && r.Kind != "spoof" {
				rtt = "<1ms"
			}
			// The most it carried leads; the sustained rate follows.
			if r.Mbps > 0 {
				speed = fmt.Sprintf("%.1f Mbps", r.Mbps)
				if r.UploadMbps > 0 {
					speed = fmt.Sprintf("↓ %.1f / ↑ %.1f Mbps", r.Mbps, r.UploadMbps)
				}
				if r.PeakMbps > 0 {
					speed = fmt.Sprintf("max ↓ %.1f / ↑ %.1f Mbps · avg ↓ %.1f / ↑ %.1f",
						max(r.PeakMbps, r.Mbps), max(r.UploadPeakMbps, r.UploadMbps), r.Mbps, r.UploadMbps)
				}
			} else if r.UploadMbps > 0 {
				speed = fmt.Sprintf("↑ %.1f Mbps (upload only)", r.UploadMbps)
				if r.UploadPeakMbps > 0 {
					speed = fmt.Sprintf("max ↑ %.1f Mbps · avg ↑ %.1f (upload only)",
						max(r.UploadPeakMbps, r.UploadMbps), r.UploadMbps)
				}
			}
			fmt.Fprintf(&b, "%s %-26s %-7s %s\n", ctEmoji(ctOK), ctKind(r.Kind)+" "+ctNameOf(r.Kind, r.Transport), rtt, speed)
		}
	}
	if steady == 0 {
		b.WriteString("Nothing carried traffic steadily between these two servers. See the\n" +
			"statuses and notes for setup errors, interruption or path failures.\n")
	}
	// Why, where the table alone cannot say: a spoofing check that failed, and
	// anything that was not run.
	var notes []string
	for _, r := range results {
		if r.Detail != "" && r.Status != ctOK {
			notes = append(notes, fmt.Sprintf("%s %s %s: %s", ctEmoji(r.Status), ctKind(r.Kind), ctNameOf(r.Kind, r.Transport), r.Detail))
		}
	}
	if len(notes) > 0 {
		b.WriteString("\nNotes:\n\n" + strings.Join(notes, "\n") + "\n")
	}
	ctHTTPSNotes(&b, results)
	return b.String()
}

func ctStageRows(rows []ConnTestResult, kind string) []ConnTestResult {
	var stage []ConnTestResult
	for _, r := range rows {
		if r.Kind == kind && r.Transport != "" {
			stage = append(stage, r)
		}
	}
	return stage
}

func ctSpeedPhase(phase string) bool {
	return phase == "speed-queued" || phase == "speed"
}

func ctHTTPSNotes(out io.Writer, results []ConnTestResult) {
	shown := false
	for _, r := range results {
		if r.Kind != "reverse" || !managedTransport(r.Transport) || r.Status == ctSkipped || r.TestPort < 1 || r.TestPort > 65535 {
			continue
		}
		if !shown {
			fmt.Fprint(out, "\nHTTPS path checks (separate connections):\n\n")
			shown = true
		}
		label := ctHTTPSProbeLabel(r.HTTPSProbe)
		if r.Transport == "gost" {
			label = strings.ReplaceAll(label, "/HTTP2", "")
		}
		fmt.Fprintf(out, "  %-16s :%-5d %s\n", ctName(r.Transport), r.TestPort, label)
	}
	if shown {
		fmt.Fprintln(out, "  Tunnel status above requires real authenticated, sustained traffic.")
		fmt.Fprintln(out, "  Temporary ports/private test certificates differ from a real HTTPS site.")
		fmt.Fprintln(out, "  Changing SNI alone cannot fix a route that drops established flows.")
	}
}

// ctGroups orders the verdict as the table shows it: what worked, fastest
// first; what dropped, most echoes first; then what never came up, reverse and
// direct apart; then what was not run.
func ctGroups(results []ConnTestResult) [][]ConnTestResult {
	var ok, unstable, downReverse, downDirect, downSpoof, skipped []ConnTestResult
	for _, r := range results {
		switch r.Status {
		case ctOK:
			ok = append(ok, r)
		case ctDown:
			switch r.Kind {
			case "direct":
				downDirect = append(downDirect, r)
			case "spoof":
				downSpoof = append(downSpoof, r)
			default:
				downReverse = append(downReverse, r)
			}
		case ctSkipped, ctStopped:
			skipped = append(skipped, r)
		default:
			unstable = append(unstable, r)
		}
	}
	sort.SliceStable(ok, func(i, j int) bool { return ok[i].Mbps > ok[j].Mbps })
	sort.SliceStable(unstable, func(i, j int) bool { return unstable[i].OK > unstable[j].OK })
	var out [][]ConnTestResult
	for _, g := range [][]ConnTestResult{ok, unstable, downReverse, downDirect, downSpoof, skipped} {
		if len(g) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// ctBoard draws the live table and keeps it current.
type ctBoard struct {
	out             io.Writer
	title           string
	tty             bool
	mu              sync.Mutex
	renderMu        sync.Mutex
	rows            []ConnTestResult
	notes           []string
	pending         string
	started         time.Time
	closed          bool
	reported        bool
	stopping        bool
	stopReason      string
	cleanupKnown    bool
	cleanupWarnings []string
	shown           []string
	shownWidth      int
	shownHeight     int
	shownPage       string
	lastFullDraw    time.Time
	stop            chan struct{}
	done            chan struct{}
	stopOnce        sync.Once
	inputOnce       sync.Once
	restoreInput    func()
	manualPage      int
	manualUntil     time.Time
}

func newCTBoard(out io.Writer, title string) *ctBoard {
	b := &ctBoard{out: out, title: title, tty: ctIsTerminal(out), started: time.Now(), stop: make(chan struct{}), done: make(chan struct{})}
	if b.tty {
		b.restoreInput = ctStartTerminalInput(b)
	}
	go b.loop()
	return b
}

func ctIsTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || os.Getenv("TERM") == "dumb" {
		return false
	}
	_, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

// All setup/worker output is routed through the board. Nothing can print into
// the live table; redirected output stays a plain, chronological transcript.
func (b *ctBoard) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.pending += string(p)
	for {
		line, rest, ok := strings.Cut(b.pending, "\n")
		if !ok {
			break
		}
		b.pending = rest
		b.noteLocked(line)
	}
	if len(b.pending) > 4096 {
		b.noteLocked(b.pending)
		b.pending = ""
	}
	live := b.tty && !b.closed
	b.mu.Unlock()
	if !live {
		b.renderMu.Lock()
		_, err := io.WriteString(b.out, ansiEscape.ReplaceAllString(string(p), ""))
		b.renderMu.Unlock()
		if err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (b *ctBoard) noteLocked(text string) {
	text = ctTerminalClip(strings.TrimSpace(text), 512)
	if text == "" || len(b.notes) > 0 && b.notes[len(b.notes)-1] == text {
		return
	}
	if strings.HasPrefix(text, "Temporary transport cleanup:") {
		b.cleanupWarningLocked(text)
	}
	b.notes = append(b.notes, text)
	if len(b.notes) > 4 {
		b.notes = append([]string(nil), b.notes[len(b.notes)-4:]...)
	}
}

func (b *ctBoard) configureTest(link ConnTestLink) {
	mode := "Ping + bandwidth"
	if link.LatencyOnly {
		mode = "Ping only"
	}
	b.setTitle(ctFamily(link.Host) + " / " + link.Host + " / " + titleWord(link.Preset) + " / " + mode)
}

func (b *ctBoard) setTitle(title string) { b.mu.Lock(); b.title = title; b.mu.Unlock() }

func (b *ctBoard) setAll(rows []ConnTestResult) {
	b.mu.Lock()
	defer b.mu.Unlock()
	old := make(map[string]ConnTestResult, len(b.rows))
	for _, r := range b.rows {
		old[r.Kind+"/"+r.Transport] = r
	}
	for _, r := range rows {
		if strings.Contains(r.Detail, ctCleanupUnconfirmed) {
			b.cleanupWarningLocked(ctKind(r.Kind) + " / " + ctName(r.Transport) + ": " + r.Detail)
		}
		previous := old[r.Kind+"/"+r.Transport]
		if r.Detail != "" && (r.Failure != "" || r.Status == ctDown || r.Status == ctSkipped) &&
			(previous.Detail != r.Detail || previous.Status != r.Status) {
			b.noteLocked(ctKind(r.Kind) + " / " + ctName(r.Transport) + ": " + r.Detail)
		}
	}
	b.rows = append([]ConnTestResult(nil), rows...)
}

func (b *ctBoard) loop() {
	defer close(b.done)
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-b.stop:
			return
		case <-t.C:
			if b.tty {
				b.draw()
			}
		}
	}
}

func (b *ctBoard) dimensions() (int, int) {
	if f, ok := b.out.(*os.File); ok {
		if size, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ); err == nil && size.Row > 0 && size.Col > 0 {
			return int(size.Col), int(size.Row)
		}
	}
	return 100, 24
}

func (b *ctBoard) lines() []string {
	width, height := b.dimensions()
	b.mu.Lock()
	defer b.mu.Unlock()
	var elapsed time.Duration
	if !b.started.IsZero() {
		elapsed = time.Since(b.started)
	}
	rows := b.rows
	if b.stopping {
		rows = ctTerminalStoppedRows(rows)
	}
	var lines []string
	if time.Now().Before(b.manualUntil) {
		lines = ctTerminalFrame(b.title, rows, b.notes, elapsed, width, height, b.manualPage)
	} else {
		lines = ctTerminalFrame(b.title, rows, b.notes, elapsed, width, height)
	}
	if b.stopping && len(lines) > 2 {
		stage := 2
		if height < 13 {
			stage = 1
		}
		lines[stage] = ctTerminalClip("  STOPPING / CLEANUP  |  "+b.stopReason, width-1)
		lines[len(lines)-1] = ctTerminalClip("  Stopping local workers and removing temporary test files...", width-1)
	}
	return lines
}

func (b *ctBoard) draw() {
	// Serialize the snapshot as well as its write. An older concurrent snapshot
	// must never overwrite a newer one or reopen a screen after teardown.
	b.renderMu.Lock()
	defer b.renderMu.Unlock()
	b.mu.Lock()
	closed := b.closed
	b.mu.Unlock()
	if closed {
		return
	}
	width, height := b.dimensions()
	lines := b.lines()
	if len(lines) == 0 {
		return
	}
	if os.Getenv("NO_COLOR") == "" {
		for i := range lines {
			lines[i] = ctTerminalColor(lines[i])
		}
	}
	page := ""
	if len(lines) > 1 {
		plain := ctTerminalClean(lines[len(lines)-2])
		if strings.HasPrefix(strings.TrimSpace(plain), "Page ") {
			page, _, _ = strings.Cut(plain, "|")
		}
	}
	now := time.Now()
	first := len(b.shown) == 0
	full := first || b.shownWidth != width || b.shownHeight != height || b.shownPage != page || len(b.shown) != len(lines) || now.Sub(b.lastFullDraw) >= time.Second
	var w strings.Builder
	if first {
		w.WriteString("\033[?1000;1006;1007s\033[?1049h\033[?1007l\033[?25l\033[r")
		if b.restoreInput != nil {
			w.WriteString("\033[?1000;1006h")
		}
		if os.Getenv("NO_COLOR") == "" {
			w.WriteString(ctTerminalPalette)
		}
	}
	if full {
		// A full refresh also repairs terminal reflow or unsolicited terminal output.
		// Absolute row addressing never depends on ONLCR and never scrolls the view.
		w.WriteString("\033[H\033[2J")
		b.lastFullDraw = now
	}
	for i, line := range lines {
		if full || line != b.shown[i] {
			fmt.Fprintf(&w, "\033[%d;1H\033[2K%s", i+1, line)
		}
	}
	b.shown, b.shownWidth, b.shownHeight, b.shownPage = lines, width, height, page
	if w.Len() > 0 {
		_, _ = io.WriteString(b.out, w.String())
	}
}

func (b *ctBoard) finish(results []ConnTestResult, best ConnTestBest) {
	b.mu.Lock()
	stopping := b.stopping
	b.mu.Unlock()
	for _, r := range results {
		stopping = stopping || r.Status == ctStopped
	}
	if stopping {
		b.setAll(results)
		b.stopped("")
		return
	}
	b.stopDrawing()
	width, _ := b.dimensions()
	b.mu.Lock()
	title := b.title
	notes := append([]string(nil), b.notes...)
	b.mu.Unlock()
	var text string
	if b.tty {
		text = ctTerminalReport(title, results, best, width, notes...)
		if os.Getenv("NO_COLOR") == "" {
			text = ctTerminalColorReport(text)
		}
	} else {
		text = "CONNECTION TEST / " + title + "\n" + ctRule() + "\n\n" + ConnTestTable(results) + "\n" + ConnTestBestTable(best)
	}
	b.renderMu.Lock()
	defer b.renderMu.Unlock()
	_, _ = io.WriteString(b.out, text)
}

func (b *ctBoard) abandon() {
	b.stopDrawing()
	b.mu.Lock()
	if b.reported {
		b.mu.Unlock()
		return
	}
	rows := append([]ConnTestResult(nil), b.rows...)
	title := b.title
	notes := append([]string(nil), b.notes...)
	b.mu.Unlock()
	if len(rows) == 0 && len(notes) == 0 {
		return
	}
	var text string
	if len(rows) > 0 {
		if b.tty {
			width, _ := b.dimensions()
			text = strings.Replace(ctTerminalReport(title, rows, ConnTestBest{}, width, notes...), "RESULTS /", "STOPPED /", 1)
		} else {
			text = ConnTestTable(rows)
		}
	} else {
		text = strings.Join(notes, "\n") + "\n"
	}
	if b.tty && os.Getenv("NO_COLOR") == "" {
		text = ctTerminalColorReport(text)
	}
	b.renderMu.Lock()
	defer b.renderMu.Unlock()
	_, _ = io.WriteString(b.out, text)
}

func (b *ctBoard) stopDrawing() {
	if b.stop != nil {
		b.stopOnce.Do(func() { close(b.stop) })
		<-b.done
	}
	b.mu.Lock()
	if b.pending != "" {
		b.noteLocked(b.pending)
		b.pending = ""
	}
	b.closed = true
	b.mu.Unlock()
	b.inputOnce.Do(func() {
		if b.restoreInput != nil {
			b.restoreInput()
		}
	})
	b.renderMu.Lock()
	defer b.renderMu.Unlock()
	if len(b.shown) > 0 {
		_, _ = io.WriteString(b.out, "\033[?1000;1006l\033[0m\033[?25h\033[?1049l\033[?1000;1006;1007r")
		b.shown = nil
	}
}
