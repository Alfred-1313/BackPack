package manage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// Stop is an expected end to a test, not a failed transport or network timeout.
func ctStopReason(ctx context.Context, err error) string {
	if errors.Is(err, errConnTestStopped) {
		return "Stopped by the Iran server."
	}
	if errors.Is(err, context.Canceled) || ctx != nil && errors.Is(ctx.Err(), context.Canceled) {
		return "Stopped from this terminal."
	}
	return ""
}

func ctDisplayStopping(out io.Writer, reason string) {
	if reason == "" {
		return
	}
	if display, ok := out.(interface{ testStopping(string) }); ok {
		display.testStopping(reason)
	}
}

// Called after worker shutdown and workspace removal have actually finished.
// File removal is verified; peer cleanup is never inferred from local cleanup.
func ctDisplayCleanup(out io.Writer, workspace *ctWorkspace) {
	if workspace == nil {
		return
	}
	var err error
	if _, statErr := os.Lstat(workspace.dir); !errors.Is(statErr, os.ErrNotExist) {
		err = statErr
		if err == nil {
			err = errors.New("temporary test files could not be removed")
		}
	}
	if display, ok := out.(interface{ testCleanup(error) }); ok {
		display.testCleanup(err)
	}
}

func (b *ctBoard) testStopping(reason string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reported {
		return
	}
	b.stopping = true
	if b.stopReason == "" {
		b.stopReason = reason
		b.noteLocked("Stop requested.")
	}
}

func (b *ctBoard) testCleanup(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cleanupKnown = true
	if err != nil {
		b.cleanupWarningLocked(ctExtraError(err))
	}
	if len(b.cleanupWarnings) > 0 {
		b.noteLocked("Local cleanup finished with warnings.")
	} else {
		b.noteLocked("Local cleanup finished.")
	}
}

func (b *ctBoard) cleanupWarningLocked(detail string) {
	detail = ctTerminalClip(detail, 512)
	for _, old := range b.cleanupWarnings {
		if old == detail {
			return
		}
	}
	if len(b.cleanupWarnings) < 8 {
		b.cleanupWarnings = append(b.cleanupWarnings, detail)
	}
}

func ctTerminalStoppedRows(rows []ConnTestResult) []ConnTestResult {
	rows = append([]ConnTestResult(nil), rows...)
	for i := range rows {
		if rows[i].Status == ctTesting || rows[i].Status == "" {
			rows[i].Status, rows[i].Phase = ctStopped, ""
		}
		rows[i].Phase = ""
	}
	return rows
}

func ctTerminalStopReport(title, reason string, rows []ConnTestResult, elapsed time.Duration, cleanupKnown bool, warnings, notes []string, width int) string {
	width = max(12, width-1)
	rows = ctTerminalStoppedRows(rows)
	c := ctTerminalCount(rows)
	stopped, replies, tried := 0, 0, 0
	for _, r := range rows {
		if r.Status == ctStopped {
			stopped++
		}
		replies += r.OK
		tried += r.Tried
	}
	lines := []string{"", "  BackPack / Connection Test", "  STOPPED / " + ctTerminalClean(title), strings.Repeat("\u2500", width)}
	add := func(s string) {
		for _, line := range ctTerminalWrap(s, max(1, width-2)) {
			lines = append(lines, "  "+line)
		}
	}
	if reason == "" {
		reason = "Test stopped before completion."
	}
	add(reason)
	lines = append(lines, "")
	field := func(label, value string) {
		keyWidth := min(11, max(5, width/3))
		for i, line := range ctTerminalWrap(value, max(1, width-keyWidth-4)) {
			key := ""
			if i == 0 {
				key = ctTerminalClip(label, keyWidth)
			}
			lines = append(lines, fmt.Sprintf("  %-*s  %s", keyWidth, key, line))
		}
	}
	field("Elapsed", ctTerminalElapsed(elapsed))
	field("Transports", fmt.Sprintf("%d reported | %d interrupted", len(rows), stopped))
	field("Replies", fmt.Sprintf("%d received / %d probes sent", replies, tried))
	field("Results", fmt.Sprintf("Held %d | Unstable %d | Failed %d | Skipped %d", c.held, c.unstable, c.failed, c.skipped-stopped))
	lines = append(lines, "", "  CLEANUP")
	switch {
	case len(warnings) > 0:
		add("! Cleanup needs attention")
		for _, warning := range warnings {
			add(warning)
		}
	case cleanupKnown:
		add("\u2713 Local test processes stopped")
		add("\u2713 Temporary test files removed")
	default:
		add("Cleanup status was not confirmed")
	}
	lines = append(lines, "", "  PARTIAL RESULTS")
	visible := 0
	for _, r := range rows {
		if r.Tried > 0 || r.Failure != "" || r.Status == ctOK || r.Status == ctUnstable {
			visible++
		}
	}
	if visible > 0 {
		lines = append(lines, ctTerminalColumns(nil, width))
		for _, r := range rows {
			if r.Tried > 0 || r.Failure != "" || r.Status == ctOK || r.Status == ctUnstable {
				lines = append(lines, ctTerminalColumns(&r, width))
			}
		}
	} else {
		add("No completed measurements before the test was stopped.")
	}
	// Keep setup failures inspectable, including when they produced no replies.
	for _, r := range rows {
		if r.Failure != "" && r.Detail != "" {
			add(ctKind(r.Kind) + " / " + ctName(r.Transport) + ": " + r.Detail)
		}
	}
	if len(notes) > 0 {
		lines = append(lines, "", "  LAST EVENT")
		add(notes[len(notes)-1])
	}
	lines = append(lines, strings.Repeat("\u2500", width))
	add("Interrupted transports are not reported as timeouts.")
	for i := range lines {
		lines[i] = ctTerminalClip(lines[i], width)
	}
	return strings.Join(lines, "\n") + "\n"
}

func (b *ctBoard) stopped(reason string) {
	b.testStopping(reason)
	b.stopDrawing()
	b.mu.Lock()
	if b.reported {
		b.mu.Unlock()
		return
	}
	b.reported = true
	title, reason, known := b.title, b.stopReason, b.cleanupKnown
	rows := append([]ConnTestResult(nil), b.rows...)
	warnings := append([]string(nil), b.cleanupWarnings...)
	notes := append([]string(nil), b.notes...)
	elapsed := time.Duration(0)
	if !b.started.IsZero() {
		elapsed = time.Since(b.started)
	}
	b.mu.Unlock()
	width, _ := b.dimensions()
	text := ctTerminalStopReport(title, reason, rows, elapsed, known, warnings, notes, width)
	if b.tty {
		if os.Getenv("NO_COLOR") == "" {
			text = ctTerminalColorReport(text)
		}
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	b.renderMu.Lock()
	defer b.renderMu.Unlock()
	_, _ = io.WriteString(b.out, text)
}

func (b *ctPathBoard) testStopping(reason string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopReported || reason == "" {
		return
	}
	if b.board == nil {
		b.board = newCTBoard(b.output(), "Connection Test")
	}
	b.board.testStopping(reason)
}
func (b *ctPathBoard) testCleanup(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopReported {
		return
	}
	if b.board == nil {
		b.board = newCTBoard(b.output(), "Connection Test")
	}
	b.board.testCleanup(err)
}
func (b *ctPathBoard) stopped(reason string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopReported {
		return
	}
	b.stopReported = true
	if b.board == nil {
		b.board = newCTBoard(b.output(), "Connection Test")
	}
	b.board.stopped(reason)
	b.board = nil
}
