package manage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCTStopReportKeepsPartialRepliesWithoutInventingFailure(t *testing.T) {
	rows := []ConnTestResult{
		{Kind: "reverse", Transport: "tcp", Status: ctTesting, Phase: ctPhaseTransportEcho, OK: 12, Tried: 13, Total: 60, RTTms: 42},
		{Kind: "direct", Transport: "gre", Status: ctOK, Phase: ctPhaseTransportCleanup, OK: 60, Tried: 60, Total: 60, RTTms: 41},
		{Kind: "direct", Transport: "easytier", Status: ctDown, Failure: ctFailureSetup, Detail: "helper could not start"},
		{Kind: "direct", Transport: "sni", Status: ctTesting, Phase: ctPhaseTransportSetup, Total: 60},
	}
	for _, width := range []int{120, 80, 52, 24} {
		report := ctTerminalStopReport("IPv4 / example", "Stopped by the Iran server.", rows, 18*time.Second, true, nil, nil, width)
		compact := strings.Join(strings.Fields(report), " ")
		for _, want := range []string{"STOPPED", "00:18", "4 reported | 2 interrupted", "72 received / 73 probes sent", "Held 1 | Unstable 0 | Failed 1", "Local test processes stopped", "Temporary test files removed", "helper could not start"} {
			// Very narrow screens may wrap inside individual words.
			if !strings.Contains(strings.ReplaceAll(compact, " ", ""), strings.ReplaceAll(want, " ", "")) {
				t.Errorf("width %d: lost %q in %s", width, want, report)
			}
		}
		if strings.Contains(report, "Testing") || strings.Contains(report, "Timeout") || strings.Contains(report, "RECOMMENDED") {
			t.Fatal("interrupted test was treated as a verdict", report)
		}
		for _, line := range strings.Split(report, "\n") {
			if utf8.RuneCountInString(line) >= width {
				t.Fatal("stop report wraps", line)
			}
		}
	}
	if rows[0].Status != ctTesting || rows[1].Phase != ctPhaseTransportCleanup {
		t.Fatal("report mutated measurements")
	}
}

func TestCTStopCleanupWarningsSurviveLaterEventsAndReportOnce(t *testing.T) {
	var out bytes.Buffer
	b := newCTBoard(&out, "cleanup warning")
	b.setAll([]ConnTestResult{{Kind: "reverse", Transport: "tcp", Status: ctTesting, Tried: 1, OK: 1, Total: 60}})
	b.testCleanup(nil)
	fmt.Fprintln(b, "Temporary transport cleanup: failed to remove a firewall rule")
	for i := 0; i < 12; i++ {
		fmt.Fprintf(b, "Later event %d\n", i)
	}
	b.stopped("Stopped from this terminal.")
	b.stopped("again")
	b.abandon()
	text := out.String()
	if strings.Count(text, "STOPPED /") != 1 || !strings.Contains(text, "failed to remove a firewall rule") || !strings.Contains(text, "Cleanup needs attention") {
		t.Fatal(text)
	}
	if strings.Contains(text, "\u2713") || strings.Contains(text, "\033[") {
		t.Fatal("false success or ANSI in redirected stop report", text)
	}
}

func TestCTStopWorkspaceRemovalIsVerifiedBeforeSuccess(t *testing.T) {
	var out bytes.Buffer
	b := newCTBoard(&out, "files")
	w, err := ctNewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.dir, "test.log"), []byte("temporary"), 0600); err != nil {
		t.Fatal(err)
	}
	ctDisplayCleanup(b, w)
	b.mu.Lock()
	warnings := len(b.cleanupWarnings)
	b.mu.Unlock()
	if warnings != 1 {
		t.Fatal("existing workspace was reported as removed")
	}
	w.close()
	clean := newCTBoard(&out, "clean files")
	ctDisplayCleanup(clean, w)
	clean.mu.Lock()
	known, n := clean.cleanupKnown, len(clean.cleanupWarnings)
	clean.mu.Unlock()
	clean.stopDrawing()
	b.stopDrawing()
	if !known || n != 0 {
		t.Fatal("verified removal was not recognized")
	}
}

func TestCTStopSourceAndErrorsAreDistinct(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ctStopReason(ctx, errors.New("coordinator unavailable")) != "Stopped from this terminal." {
		t.Fatal("terminal cancellation lost")
	}
	if ctStopReason(context.Background(), errConnTestStopped) != "Stopped by the Iran server." {
		t.Fatal("panel stop lost")
	}
	if ctStopReason(context.Background(), context.DeadlineExceeded) != "" {
		t.Fatal("timeout was mislabeled as user stop")
	}
}

func TestCTStopBeforeJoiningStillPrintsOneSummary(t *testing.T) {
	var out bytes.Buffer
	b := &ctPathBoard{out: &out}
	b.testStopping("Stopped from this terminal.")
	b.testCleanup(nil)
	b.stopped("Stopped from this terminal.")
	b.stopped("again")
	b.abandon()
	text := out.String()
	if strings.Count(text, "STOPPED /") != 1 || !strings.Contains(text, "No completed measurements") || !strings.Contains(text, "Temporary test files removed") {
		t.Fatal(text)
	}
}

func TestCTStopPresentationPTYPreview(t *testing.T) {
	mode := os.Getenv("BP_CT_STOP_PREVIEW")
	if mode == "" {
		t.Skip("explicit stop-summary presentation fixture; no network measurements")
	}
	b := newCTBoard(os.Stdout, "UI PREVIEW / stop summary")
	defer b.stopDrawing()
	b.setAll([]ConnTestResult{{Kind: "reverse", Transport: "tcp", Status: ctTesting, Phase: ctPhaseTransportEcho, OK: 12, Tried: 12, Total: 60, RTTms: 42}, {Kind: "direct", Transport: "gre", Status: ctTesting, Phase: ctPhaseTransportSetup, Total: 60}})
	time.Sleep(300 * time.Millisecond)
	b.testStopping("Stopped from this terminal.")
	time.Sleep(300 * time.Millisecond)
	b.testCleanup(nil)
	if mode == "warning" {
		fmt.Fprintln(b, "Temporary transport cleanup: could not remove the temporary interface")
	}
	b.stopped("Stopped from this terminal.")
}

func TestCTStopSummaryRespectsNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	var out bytes.Buffer
	b := &ctBoard{out: &out, tty: true, title: "no colour", started: time.Now()}
	b.testCleanup(nil)
	b.stopped("Stopped from this terminal.")
	if strings.Contains(out.String(), "\033[") || !strings.Contains(out.String(), "Temporary test files removed") {
		t.Fatal(out.String())
	}
}

func TestCTStopUnconfirmedPeerCleanupIsNotReportedAsSuccess(t *testing.T) {
	var out bytes.Buffer
	b := newCTBoard(&out, "peer cleanup")
	b.setAll([]ConnTestResult{{Kind: "direct", Transport: "gre", Status: ctStopped, Detail: ctCleanupUnconfirmed}})
	b.testCleanup(nil)
	b.stopped("Stopped from this terminal.")
	if !strings.Contains(out.String(), ctCleanupUnconfirmed) || !strings.Contains(out.String(), "Cleanup needs attention") || strings.Contains(out.String(), "\u2713") {
		t.Fatal(out.String())
	}
}
