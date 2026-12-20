package manage

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/tui"
	"golang.org/x/sys/unix"
)

// RunTerminalUpdate runs the ordinary updater with terminal progress when stdout
// supports it. Redirected output keeps the existing chronological log.
func RunTerminalUpdate(out *os.File) error {
	return runTerminalUpdate(out, applyUpdate)
}

// RunTerminalRelease applies the same pin generated in the authenticated panel.
func RunTerminalRelease(out *os.File, token string) error {
	pin, err := parseReleaseToken(token)
	if err != nil {
		return err
	}
	var installed releasePin
	return runTerminalUpdate(out, func(report updateReporter) (bool, error) {
		return applyRelease(pin, &installed, report)
	})
}

func runTerminalUpdate(out *os.File, apply func(updateReporter) (bool, error)) error {
	if !ctIsTerminal(out) || os.Getenv("NO_COLOR") != "" {
		_, err := apply(updateReporter{log: func(line string) { fmt.Fprintln(out, line) }})
		return err
	}
	width := func() int {
		size, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
		if err != nil || size.Col == 0 {
			return 68
		}
		return max(1, min(68, int(size.Col)-1))
	}
	return showTerminalUpdate(out, width, apply)
}

type terminalUpdate struct {
	out   io.Writer
	width func() int

	mu       sync.Mutex
	started  time.Time
	step     updateStep
	action   string
	notes    []string
	received int64
	total    int64
}

func showTerminalUpdate(out io.Writer, width func() int, apply func(updateReporter) (bool, error)) error {
	b := &terminalUpdate{out: out, width: width, started: time.Now()}
	fmt.Fprintf(out, "\n  %s◆  BACKPACK / UPDATE%s\n", tui.Bold, tui.Reset)
	fmt.Fprintln(out, "  BackPack and web panel  ·  "+app.Version)
	b.rule()

	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				b.mu.Lock()
				if b.isActive() {
					b.draw()
				}
				b.mu.Unlock()
			}
		}
	}()

	updated, err := apply(updateReporter{log: b.note, phase: b.enter, transfer: b.transfer})
	close(stop)
	<-done
	b.finish(updated, err)
	return err
}

func (b *terminalUpdate) rule() {
	fmt.Fprintln(b.out, tui.Gray+strings.Repeat("─", max(1, b.width()))+tui.Reset)
}

func (b *terminalUpdate) isActive() bool {
	return b.step != "" && b.step != updateComplete && b.step != updateRestored
}

func (b *terminalUpdate) enter(step updateStep, action string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.isActive() && b.step != step {
		status, accent := "Done", tui.Green
		if step == updateRollback {
			status, accent = "Failed", tui.Red
		}
		if step == updateRestored {
			status = "Restored"
		}
		b.completeRow(status, accent)
	}
	b.step, b.action = step, action
	b.notes = nil
	b.received, b.total = 0, 0
	if b.isActive() {
		b.draw()
	}
}

func (b *terminalUpdate) note(message string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.notes = append(b.notes, message)
}

func (b *terminalUpdate) transfer(received, total int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.received, b.total = received, total
}

func (b *terminalUpdate) draw() {
	width := b.width()
	spinner := [...]string{"◐", "◓", "◑", "◒"}
	frame := int(time.Since(b.started)/(250*time.Millisecond)) % len(spinner)
	label := fmt.Sprintf("  %s  %-16s", spinner[frame], b.step)
	detail := "Working  " + ctTerminalElapsed(time.Since(b.started))
	if b.step == updateDownload && b.received > 0 {
		detail = updateTransferDetail(b.received, b.total, width-len([]rune(label))-2)
	}
	text := ctTerminalClip(label+"  "+detail, width)
	fmt.Fprintf(b.out, "\r\033[2K%s%s%s\r", tui.Cyan, text, tui.Reset)
}

func updateTransferDetail(received, total int64, width int) string {
	if total <= 0 {
		return fmt.Sprintf("%.1f MiB received", float64(received)/(1<<20))
	}
	fraction := min(1.0, float64(received)/float64(total))
	percent := fmt.Sprintf("%3d%%", int(fraction*100))
	amount := fmt.Sprintf("%.1f / %.1f MiB", float64(received)/(1<<20), float64(total)/(1<<20))
	if width < len(percent)+len(amount)+2 {
		return percent
	}
	barWidth := min(18, width-len(percent)-len(amount)-4)
	if barWidth < 4 {
		return percent + "  " + amount
	}
	filled := int(fraction * float64(barWidth))
	bar := strings.Repeat("━", filled) + strings.Repeat("─", barWidth-filled)
	return bar + "  " + percent + "  " + amount
}

func (b *terminalUpdate) completeRow(status, accent string) {
	mark := "✓"
	if status == "Failed" {
		mark = "✗"
	}
	fmt.Fprintf(b.out, "\r\033[2K  %s%s%s  %-16s  %s%s%s\n", accent, mark, tui.Reset, b.step, accent, status, tui.Reset)
	if b.step == updateDownload || b.step == updateInstall {
		b.printDetail(b.action)
	}
	if b.step == updateDownload && b.received > 0 {
		b.printDetail(fmt.Sprintf("%.1f MiB received", float64(b.received)/(1<<20)))
	}
	for _, note := range b.notes {
		b.printDetail(note)
	}
}

func (b *terminalUpdate) printDetail(message string) {
	for _, line := range strings.Split(message, "\n") {
		if clean := ctTerminalClean(line); clean != "" {
			fmt.Fprintln(b.out, "     "+clean)
		}
	}
}

func (b *terminalUpdate) finish(updated bool, err error) {
	accent, headline := tui.Green, b.action
	switch {
	case b.step == updateRestored:
		accent, headline = tui.Yellow, string(updateRestored)
	case err != nil:
		b.completeRow("Failed", tui.Red)
		accent, headline = tui.Red, "Update failed"
	case !updated:
		headline = "Already up to date"
		if len(b.notes) > 0 {
			headline = b.notes[len(b.notes)-1]
		}
		b.notes = nil
		b.completeRow("Done", tui.Green)
	}
	b.rule()
	fmt.Fprintf(b.out, "  %s%s%s  ·  %s\n", accent+tui.Bold, ctTerminalClean(headline), tui.Reset, ctTerminalElapsed(time.Since(b.started)))
	if b.step == updateComplete {
		for _, note := range b.notes {
			b.printDetail(note)
		}
	}
	fmt.Fprintln(b.out)
}
