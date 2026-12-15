package manage

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Terminal presentation is independent of the measurement and coordinator.
// Every count comes from a real result; a ready engine is not a successful test.
func ctTerminalClean(text string) string {
	text = ansiEscape.ReplaceAllString(text, "")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}

func ctTerminalClip(text string, width int) string {
	if width <= 0 {
		return ""
	}
	text = ctTerminalClean(text)
	r := []rune(text)
	if len(r) <= width {
		return text
	}
	if width < 4 {
		return string(r[:width])
	}
	return string(r[:width-3]) + "..."
}

func ctTerminalCore(tr string) string {
	switch {
	case tr == "paqet-kcp":
		return "Paqet"
	case tr == "pahlavi-tcp":
		return "Pahlavi"
	case strings.HasPrefix(tr, ctOmniPrefix):
		return "OmniTunnel"
	case strings.HasPrefix(tr, ctDaggerPrefix):
		return "DaggerConnect"
	case strings.HasPrefix(tr, "native-dagger-"):
		return "BackPack"
	case ctBackhaulTransport(tr):
		return "Backhaul"
	}
	if _, _, ok := ctPenguMode(tr); ok {
		return "PenguTunnel"
	}
	if _, _, ok := ctEasyTierMode(tr); ok {
		return "EasyTier"
	}
	switch id := ctCoreID(tr); id {
	case "udp2raw":
		return "udp2raw"
	case "wattunnel":
		return "WatTunnel"
	case "eztunnel":
		return "EZTunnel"
	case "gretap":
		return "Gretap"
	case "vortexl2":
		return "VortexL2"
	case "matrix":
		return "Tinc"
	case "gost-2":
		return "GOST 2"
	case "gost-3":
		return "GOST 3"
	case "xray":
		return "Xray"
	case "sing-box":
		return "sing-box"
	case "udp-padder":
		return "UDP Padder"
	}
	if tr == "waterwall-packet" {
		return "WaterWall"
	}
	return "BackPack"
}

func ctTerminalCells(r ConnTestResult) (string, string, string) {
	echoes, rtt, loss := "-", "-", "-"
	if ctHasEchoCount(r) && r.Failure != ctFailureSetup && r.Failure != ctFailureCore {
		total := r.Total
		if total < 1 {
			total = connTestSoak
		}
		echoes = fmt.Sprintf("%d/%d", r.OK, total)
	}
	if r.RTTms > 0 {
		rtt = fmt.Sprintf("%d ms", r.RTTms)
	} else if r.OK > 0 && r.Kind != "spoof" {
		rtt = "<1 ms"
	}
	if r.Tried > 0 {
		loss = fmt.Sprintf("%.0f%%", 100*float64(max(0, r.Tried-r.OK))/float64(r.Tried))
	}
	return echoes, rtt, loss
}

func ctTerminalColumns(r *ConnTestResult, width int) string {
	kind, name, core, status, echoes, rtt, loss, speed := "TYPE", "TRANSPORT", "CORE", "STATUS", "REPLIES", "RTT", "LOSS", "DL / UL Mbps"
	if r != nil {
		kind, name, core, status = ctKind(r.Kind), ctName(r.Transport), ctTerminalCore(r.Transport), ctStatusLabel(*r)
		if r.Status == ctOK && r.Phase == "" {
			status = "Held"
		}
		echoes, rtt, loss = ctTerminalCells(*r)
		speed = "-"
		if r.Mbps > 0 {
			speed = fmt.Sprintf("%.1f / %.1f", r.Mbps, r.UploadMbps)
		} else if r.UploadMbps > 0 {
			speed = fmt.Sprintf("- / %.1f", r.UploadMbps)
		}
	}
	cell := func(value string, n int) string { return fmt.Sprintf("%-*s", n, ctTerminalClip(value, n)) }
	switch {
	case width >= 90:
		row := "  " + cell(kind, 7) + "  " + cell(name, 24) + "  " + cell(core, 11) + "  " + cell(status, 13) + "  " + cell(echoes, 7) + "  " + cell(rtt, 7) + "  " + cell(loss, 5)
		if width >= 108 {
			row += "  " + cell(speed, 15)
		}
		return strings.TrimRight(row, " ")
	case width >= 70:
		return strings.TrimRight("  "+cell(kind, 7)+"  "+cell(name, 24)+"  "+cell(status, 13)+"  "+cell(echoes, 7)+"  "+cell(rtt, 7), " ")
	case width >= 40:
		return strings.TrimRight(" "+cell(kind, 1)+" "+cell(name, max(8, width-36))+"  "+cell(status, 12)+"  "+cell(echoes, 5)+"  "+cell(rtt, 5), " ")
	default:
		return ctTerminalClip(kind, 1) + " " + ctTerminalClip(name, max(4, width-18)) + "  " + status
	}
}

type ctTerminalCounts struct{ ready, setup, waiting, testing, speed, held, unstable, failed, skipped, done, queued int }

func ctTerminalCount(rows []ConnTestResult) ctTerminalCounts {
	var c ctTerminalCounts
	for _, r := range rows {
		switch {
		case r.Status == ctSkipped || r.Status == ctStopped:
			c.skipped++
			c.done++
		case r.Failure == ctFailureSetup || r.Failure == ctFailureCore:
			c.failed++
			c.done++
		case r.Status == ctOK:
			c.held++
			c.ready++
			c.done++
		case r.Status == ctUnstable:
			c.unstable++
			c.ready++
			c.done++
		case r.Status == ctDown:
			c.failed++
			c.ready++
			c.done++
		case r.Phase == ctPhaseBatchQueued:
			c.queued++
		case r.Phase == ctPhaseStabilityReady:
			c.ready++
			c.waiting++
		case ctSpeedPhase(r.Phase):
			c.ready++
			c.speed++
		case r.Phase == ctPhaseTransportSetup || r.Phase == ctPhaseTransportQueued || r.Phase == ctPhaseStageQueued:
			c.setup++
		default:
			c.ready++
			c.testing++
		}
	}
	return c
}

func ctTerminalStage(c ctTerminalCounts, total int) string {
	switch {
	case total == 0:
		return "CONNECT / SETUP"
	case c.setup > 0:
		return "SETUP"
	case c.speed > 0:
		return "BANDWIDTH"
	case c.testing > 0:
		return "PING / STABILITY"
	case c.waiting > 0:
		return "READY / WAITING"
	case c.queued > 0:
		return "NEXT BATCH"
	default:
		return "RESULTS"
	}
}

func ctTerminalElapsed(elapsed time.Duration) string {
	seconds := max(0, int(elapsed.Seconds()))
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

// Fixed-height pages keep the footer still. All rows get a turn, including
// failed transports at the end of a long list. Manual navigation briefly pauses
// automatic rotation so the selected page stays readable.
func ctTerminalFrame(title string, rows []ConnTestResult, notes []string, elapsed time.Duration, width, height int, manualPage ...int) []string {
	width, height = max(1, width-1), max(1, height-1)
	c := ctTerminalCount(rows)
	var ordered []ConnTestResult
	var kinds []string
	for _, kind := range ctTestKinds {
		group := ctStageRows(rows, kind)
		if len(group) > 0 {
			kinds = append(kinds, fmt.Sprintf("%s %d", ctKind(kind), len(group)))
			ordered = append(ordered, group...)
		}
	}
	heading := []string{
		"  BackPack / Connection Test",
		"  " + title + "  |  Elapsed " + ctTerminalElapsed(elapsed),
		"  " + ctTerminalStage(c, len(rows)) + fmt.Sprintf("  |  Ready %d/%d  |  Finished %d/%d", c.ready, len(rows)-c.skipped, c.done, len(rows)),
		"  " + strings.Join(kinds, "   ") + fmt.Sprintf("  |  Held %d  Unstable %d  Failed %d", c.held, c.unstable, c.failed),
		strings.Repeat("─", width),
		ctTerminalColumns(nil, width),
	}
	if len(rows) == 0 {
		heading[2] = "  CONNECT / SETUP  |  Waiting for the coordinator"
	}
	if height < 12 {
		heading = []string{heading[0], heading[2], ctTerminalColumns(nil, width)}
	}
	footerSize := 4
	if height < 10 {
		footerSize = 2
	}
	budget := ctTerminalPageSize(height + 1)
	pages := max(1, (len(ordered)+budget-1)/budget)
	page := int(max(0, elapsed.Seconds())/6) % pages
	if len(manualPage) > 0 {
		page = max(0, min(manualPage[0], pages-1))
	}
	start := min(page*budget, len(ordered))
	end := min(start+budget, len(ordered))
	out := append([]string(nil), heading...)
	if len(ordered) == 0 {
		out = append(out, "  Waiting for test settings and setup progress...")
	} else {
		for _, r := range ordered[start:end] {
			out = append(out, ctTerminalColumns(&r, width))
		}
	}
	for len(out) < height-footerSize {
		out = append(out, "")
	}
	if footerSize == 4 {
		out = append(out, strings.Repeat("─", width))
		note := "  Setup and failure details appear here."
		if len(notes) > 0 {
			note = "  " + notes[len(notes)-1]
		}
		out = append(out, note)
	}
	counts := fmt.Sprintf("  Held %d   Unstable %d   Failed %d   Skipped/stopped %d", c.held, c.unstable, c.failed, c.skipped)
	if pages > 1 {
		counts = fmt.Sprintf("  Page %d/%d  |  Rows %d-%d of %d  |  rotates every 6s", page+1, pages, start+1, end, len(ordered))
		if len(manualPage) > 0 {
			counts = strings.Replace(counts, "rotates every 6s", "manual page", 1)
		}
	}
	hint := "  Ctrl+C stops the test and removes temporary tunnels."
	if pages > 1 {
		hint = "  Wheel / PgUp / PgDn: pages  |  Ctrl+C: stop and clean up"
	}
	out = append(out, counts, hint)
	if len(out) > height {
		out = out[:height]
	}
	for i := range out {
		out[i] = ctTerminalClip(out[i], width)
	}
	return out
}

func ctTerminalWrap(text string, width int) []string {
	width = max(1, width)
	var lines []string
	line := ""
	for _, word := range strings.Fields(ctTerminalClean(text)) {
		for utf8.RuneCountInString(word) > width {
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			runes := []rune(word)
			lines = append(lines, string(runes[:width]))
			word = string(runes[width:])
		}
		if line != "" && utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func ctTerminalReport(title string, rows []ConnTestResult, best ConnTestBest, width int, notes ...string) string {
	width = max(20, width-1)
	var lines []string
	c := ctTerminalCount(rows)
	lines = append(lines, "", "  BackPack / Connection Test", "  RESULTS / "+title, strings.Repeat("─", width),
		fmt.Sprintf("  Held %d   Unstable %d   Failed %d   Skipped/stopped %d", c.held, c.unstable, c.failed, c.skipped), "")
	for _, kind := range ctTestKinds {
		group := ctStageRows(rows, kind)
		if len(group) == 0 {
			continue
		}
		lines = append(lines, "  "+strings.ToUpper(kind), ctTerminalColumns(nil, width))
		for _, r := range group {
			lines = append(lines, ctTerminalColumns(&r, width))
		}
		lines = append(lines, "")
	}
	details := false
	for _, r := range rows {
		if r.Detail == "" || r.Status == ctOK {
			continue
		}
		if !details {
			lines = append(lines, "  SETUP / FAILURE DETAILS")
			details = true
		}
		lines = append(lines, ctTerminalWrap(ctKind(r.Kind)+" / "+ctName(r.Transport)+": "+r.Detail, width)...)
	}
	if len(notes) > 0 {
		lines = append(lines, "", "  RECENT SETUP / CLEANUP EVENTS")
		for _, note := range notes {
			lines = append(lines, ctTerminalWrap(note, width)...)
		}
	}
	lines = append(lines, "", "  RECOMMENDED SETTINGS")
	lines = append(lines, ctTerminalBest(best, width)...)
	for i := range lines {
		lines[i] = ctTerminalClip(lines[i], width)
	}
	return strings.Join(lines, "\n") + "\n"
}

func ctTerminalBest(best ConnTestBest, width int) []string {
	if best.Transport == "" {
		return ctTerminalWrap("No transport carried traffic steadily. See the setup and failure details above.", width)
	}
	var lines []string
	keyWidth := min(14, max(5, width/3))
	row := func(key, value string) {
		wrapped := ctTerminalWrap(value, max(1, width-keyWidth-4))
		for i, line := range wrapped {
			label := ""
			if i == 0 {
				label = key
			}
			lines = append(lines, fmt.Sprintf("  %-*s  %s", keyWidth, ctTerminalClip(label, keyWidth), line))
		}
	}
	kind, tr, _ := strings.Cut(best.Transport, " ")
	row("Transport", ctKind(kind)+" / "+ctName(tr))
	row("RTT", fmt.Sprintf("%d ms | jitter %d ms", best.RTTms, best.JitterMs))
	row("Loss", fmt.Sprintf("%.1f%%", best.LossPct))
	if best.Mbps > 0 {
		row("Bandwidth", fmt.Sprintf("down %.1f / up %.1f Mb/s", best.Mbps, best.UploadMbps))
	} else if best.UploadMbps > 0 {
		row("Bandwidth", fmt.Sprintf("up %.1f Mb/s (upload only)", best.UploadMbps))
	} else {
		row("Bandwidth", "Not measured")
	}
	if best.PeakMbps > 0 {
		row("Peak", fmt.Sprintf("down %.1f / up %.1f Mb/s", best.PeakMbps, best.UploadPeakMbps))
	} else if best.UploadPeakMbps > 0 {
		row("Peak", fmt.Sprintf("up %.1f Mb/s (upload only)", best.UploadPeakMbps))
	}
	if best.Preset != "" {
		row("Preset", titleWord(best.Preset))
	}
	if best.PathMTU > 0 {
		row("Path MTU", fmt.Sprint(best.PathMTU))
	} else {
		row("Path MTU", "Not measured")
	}
	if best.DirectMTU > 0 {
		row("Tunnel MTU", fmt.Sprint(best.DirectMTU))
	}
	if best.MSS > 0 {
		row("TCP MSS", fmt.Sprint(best.MSS))
	}
	if best.KeepAlive > 0 {
		row("Keepalive", fmt.Sprintf("%d s", best.KeepAlive))
	}
	if best.Heartbeat > 0 {
		row("Heartbeat", fmt.Sprintf("%d s", best.Heartbeat))
	}
	if best.FECData > 0 {
		row("FEC", fmt.Sprintf("%d:%d", best.FECData, best.FECParity))
	}
	return lines
}

// These RGB colours match the Connection Test preview without changing the
// terminal emulator's default theme. Only this view uses the dark background.
const (
	ctTerminalForeground = "\033[38;2;226;229;233m"
	ctTerminalPalette    = "\033[48;2;16;18;21m" + ctTerminalForeground
)

func ctTerminalColor(line string) string {
	// Apply colours only after layout so escapes never affect column widths.
	for _, s := range []struct{ label, rgb string }{
		{"Missing core", "204;0;0"}, {"Setup failed", "204;0;0"}, {"Timeout", "204;0;0"}, {"Down", "204;0;0"}, {"Failed", "204;0;0"},
		{"Unstable", "196;160;0"}, {"Setting up", "196;160;0"}, {"Connecting", "196;160;0"},
		{"Held", "78;154;6"}, {"Testing", "6;152;154"}, {"Speed test", "6;152;154"},
		{"\u2713", "78;154;6"}, {"STOPPED", "196;160;0"}, {"STOPPING / CLEANUP", "196;160;0"},
		{"Cleanup needs attention", "204;0;0"}, {"Skipped", "85;87;83"}, {"Stopped", "85;87;83"},
	} {
		line = strings.ReplaceAll(line, s.label, "\033[38;2;"+s.rgb+"m"+s.label+ctTerminalForeground)
	}
	if strings.Contains(line, "BackPack / Connection Test") {
		line = "\033[1m" + line + "\033[22m"
	}
	return line
}

func ctTerminalColorReport(text string) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i, line := range lines {
		// Fill the current line only, then restore the caller's colours before its
		// next prompt. A report must not recolour the rest of the shell.
		lines[i] = ctTerminalPalette + ctTerminalColor(line) + "\033[K\033[0m"
	}
	return strings.Join(lines, "\n") + "\n"
}

func ctTerminalPageSize(height int) int {
	height = max(1, height-1)
	heading, footer := 6, 4
	if height < 12 {
		heading = 3
	}
	if height < 10 {
		footer = 2
	}
	return max(1, height-heading-footer)
}

func (b *ctBoard) scrollPage(delta int) {
	_, height := b.dimensions()
	now := time.Now()
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	pages := max(1, (len(b.rows)+ctTerminalPageSize(height)-1)/ctTerminalPageSize(height))
	page := b.manualPage
	if !now.Before(b.manualUntil) {
		page = int(max(0, now.Sub(b.started).Seconds())/6) % pages
	}
	b.manualPage = max(0, min(page+delta, pages-1))
	b.manualUntil = now.Add(15 * time.Second)
	b.mu.Unlock()
	// The render loop picks this up on its next tick. Input never draws while
	// terminal ownership is still being initialized or restored.
}
