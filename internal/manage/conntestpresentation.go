package manage

import (
	"fmt"
	"io"
	"net"
	"os"
	"strings"

	"github.com/backpack/backpack/internal/tui"
)

func ctMenuColor(out io.Writer, style, text string) string {
	if !ctIsTerminal(out) || os.Getenv("NO_COLOR") != "" {
		return text
	}
	return tui.Color(style, text)
}

func ctMenuCheck(out io.Writer, level CheckLevel) string {
	mark := checkMark(level)
	if !ctIsTerminal(out) || os.Getenv("NO_COLOR") != "" {
		return ansiEscape.ReplaceAllString(mark, "")
	}
	return mark
}

func ctMenuStage(out io.Writer, number, title, detail string) {
	fmt.Fprintf(out, "%s\n  %s %s\n  %s\n",
		ctMenuColor(out, tui.Gray, strings.Repeat("─", 55)),
		ctMenuColor(out, tui.Bold+tui.Red, number+"."), ctMenuColor(out, tui.Bold+tui.White, title),
		ctMenuColor(out, tui.Gray, detail))
}

func ctMenuStartup(out io.Writer, s *ConnTestIran) {
	fmt.Fprintln(out)
	row := func(mark, label, value string) {
		fmt.Fprintf(out, "  %s %s %s\n", mark, ctMenuColor(out, tui.Gray, fmt.Sprintf("%-16s", label)), ctMenuColor(out, tui.White, value))
	}
	ready, skipped := 0, 0
	for _, c := range s.cases {
		if c.skip != "" {
			skipped++
		} else {
			ready++
		}
	}
	row(ctMenuCheck(out, CheckOK), "Iran", s.link.Host)
	row(ctMenuCheck(out, CheckOK), "Preset", titleWord(s.link.Preset))
	level := CheckOK
	if skipped > 0 {
		level = CheckWarn
	}
	if ready == 0 {
		level = CheckFail
	}
	row(ctMenuCheck(out, level), "Test cases", fmt.Sprintf("%d configured · %d skipped", ready, skipped))
	for _, c := range s.cases {
		if c.skip == "" && (c.tr == "naive" || c.tr == "xhttp") {
			row(ctMenuCheck(out, CheckWarn), "HTTPS test", "Temporary ports · private certificates")
			fmt.Fprintln(out, ctMenuColor(out, tui.Gray, "    XHTTP uses a synthetic SNI; Naive connects by IP. These are not real-site/CDN tests."))
			break
		}
	}
	if s.realityTarget != "" {
		row(ctMenuCheck(out, CheckOK), "REALITY cover", s.realityTarget+" · verified")
		fmt.Fprintln(out, ctMenuColor(out, tui.Gray, "    Cover check passed here; the two-server test starts after Kharej joins."))
		host, _, _ := net.SplitHostPort(s.realityTarget)
		if host == "www.apple.com" {
			row(ctMenuCheck(out, CheckWarn), "Cover note", "Apple fallback selected")
			fmt.Fprintln(out, ctMenuColor(out, tui.Gray, "    Xray cautions against Apple/iCloud targets for permanent tunnels."))
		}
		fmt.Fprintln(out, ctMenuColor(out, tui.Gray, "    Test listeners use temporary ports. Prefer port 443 for a permanent REALITY tunnel."))
	}
	coverSkipped := false
	for _, c := range s.cases {
		if c.skip != "" && managedTransport(c.tr) {
			coverSkipped = coverSkipped || c.tr == "reality"
			row(ctMenuCheck(out, CheckWarn), ctNameOf(c.kind, c.tr), "Skipped")
			fmt.Fprintln(out, ctMenuColor(out, tui.Gray, "    "+c.skip))
		}
	}
	if s.realityLog != "" && coverSkipped {
		fmt.Fprintln(out, ctMenuColor(out, tui.Gray, "    Probe details while this test is open: "+s.realityLog))
	}
}
