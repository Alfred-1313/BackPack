package manage

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/backpack/backpack/internal/transportprobe"
	"github.com/backpack/backpack/internal/tui"
)

// ConnectionTest is main-menu option 0, Connection Test: which transports work between
// this server and another. See conntest.go.
func ConnectionTest() {
	tui.Clear()
	tui.Title("Connection Test")
	fmt.Println()
	switch tui.ChooseOpt("This Server Is", []tui.Option{
		{Title: "Iran", Desc: "start here, get the link"},
		{Title: "Kharej", Desc: "paste the Iran server's link"},
		{Title: "Configured tunnel", Desc: "verify an existing OmniTunnel or GOST path with a temporary TCP listener"},
	}) {
	case 0:
		connTestIranMenu()
	case 1:
		raw := strings.TrimSpace(tui.Prompt("Test Link: "))
		if raw == "" {
			return
		}
		RunConnTestKharejTUI(raw)
		tui.PressEnter()
	case 2:
		ctx, stop := connTestContext()
		defer stop()
		switch tui.ChooseOpt("Configured Tunnel", []tui.Option{
			{Title: "Iran", Desc: "probe a local forward or Kharej tunnel IP"},
			{Title: "Kharej", Desc: "start the temporary target listener"},
		}) {
		case 0:
			address := tui.Prompt("Forwarded or tunnel address:port: ")
			code := tui.Prompt("Kharej test code: ")
			if err := transportprobe.Command(ctx, []string{"probe", address}, strings.NewReader(code), os.Stdout); err != nil {
				tui.Error(err.Error())
			}
		case 1:
			address := tui.Prompt("Listen address:port: ")
			if err := transportprobe.Command(ctx, []string{"listen", address}, os.Stdin, os.Stdout); err != nil {
				tui.Error(err.Error())
			}
		}
		tui.PressEnter()
	}
}

// connTestContext ends on Ctrl+C, so a test can be stopped and still clean up.
func connTestContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func connTestIranMenu() {
	root := os.Geteuid() == 0
	kinds := []string{"all", "reverse", "direct", "spoof"}
	choices := []tui.Option{{Title: "All"}, {Title: "Reverse only"}, {Title: "Direct only"}, {Title: "Spoof only"}}
	if !root {
		kinds, choices = kinds[1:2], choices[1:2]
		tui.Warn("Run as root to include Direct, Spoof, and PCK.")
	}
	pick := tui.ChooseOpt("Tests to run", choices)
	if pick < 0 {
		return
	}
	scope := kinds[pick]
	var protocols ConnTestProtocols
	if scope == "all" || scope == "reverse" {
		var ok bool
		protocols.Reverse, ok = ctChooseTransports("Reverse", ConnTestTransportOptions("reverse"))
		if !ok {
			return
		}
	}
	if root && (scope == "all" || scope == "direct") {
		var ok bool
		protocols.Direct, ok = ctChooseTransports("Direct", ConnTestTransportOptions("direct"))
		if !ok {
			return
		}
	}
	measurement := "latency"
	if scope != "spoof" {
		switch tui.ChooseOpt("Measurement", []tui.Option{
			{Title: "Ping and bandwidth", Desc: "round trip, loss, download and upload"},
			{Title: "Ping only", Desc: "round trip and loss"},
			{Title: "Gaming", Desc: "300 small echoes, RTT, jitter and loss"},
		}) {
		case 0:
			measurement = "bandwidth"
		case 1:
		case 2:
			measurement = "gaming"
		default:
			return
		}
	}
	options, err := ConnTestSelection(scope, measurement, protocols, root)
	if err != nil {
		tui.Error(err.Error())
		return
	}
	if scope != "spoof" {
		for {
			raw, ok := tui.PromptOrEnd("Transports per batch (Enter for all at once): ")
			if !ok {
				return
			}
			n, err := ConnTestBatchSize(raw)
			if err == nil {
				options.BatchSize = n
				break
			}
			tui.Error(err.Error())
		}
	}
	hosts := ctChooseHosts()
	if len(hosts) == 0 {
		return
	}
	presets := []string{PresetBalance, PresetTurbo, PresetAggressive}
	pick = tui.ChooseOpt("Preset", []tui.Option{
		{Title: "Balance", Desc: "least memory"},
		{Title: "Turbo", Desc: "default"},
		{Title: "Aggressive", Desc: "fast links"},
	})
	if pick < 0 {
		return
	}
	tui.StopIfInputGone()

	ctx, stop := connTestContext()
	defer stop()
	options.Context, options.Preset = ctx, presets[pick]
	options.DaggerLicense = strings.TrimSpace(os.Getenv("BACKPACK_DAGGER_TEST_PSK"))
	_ = os.Unsetenv("BACKPACK_DAGGER_TEST_PSK")
	ctMenuStage(os.Stdout, "1", "Preparing test tunnels", "Checking listeners, helpers and REALITY cover compatibility.")
	suite, link, err := StartConnTestSuite(options, hosts)
	if err != nil {
		tui.Error(err.Error())
		tui.PressEnter()
		return
	}
	defer suite.Close()
	for _, test := range suite.tests {
		if test != nil {
			ctMenuStartup(os.Stdout, test)
		}
	}
	fmt.Println()
	ctMenuStage(os.Stdout, "2", "Connect the Kharej", "Paste this one link on Kharej. Selected IP paths run one after another.")
	fmt.Println(tui.Color(tui.Bold+tui.White, link))
	tui.Warn("Leave this test open while connecting the other server. Ctrl+C stops all paths.")
	board := &ctPathBoard{}
	defer board.abandon()
	stopDisplay := context.AfterFunc(ctx, func() { board.testStopping(ctStopReason(ctx, ctx.Err())) })
	defer stopDisplay()
	paths := suite.Run(ctx, func(paths []ConnTestPath) {
		for i, p := range paths {
			board.update(i, p)
		}
	})
	suite.Close()
	measurement = "bandwidth"
	if options.LatencyOnly {
		measurement = "latency"
	}
	if options.Gaming {
		measurement = "gaming"
	}
	if err := SaveConnTestHistory(options.Preset, measurement, paths, ctx.Err() == nil && !ConnTestPathsStopped(paths)); err != nil {
		tui.Warn("Could not save the test history.")
	}
	if ctx.Err() != nil || ConnTestPathsStopped(paths) {
		for _, test := range suite.tests {
			if test != nil {
				ctDisplayCleanup(board, test.workspace)
			}
		}
		reason := ctStopReason(ctx, ctx.Err())
		if reason == "" {
			reason = "Stopped from Kharej."
		}
		board.stopped(reason)
	} else {
		board.abandon()
		ctSuiteSummary(os.Stdout, paths)
	}
	tui.PressEnter()

}

func ctChooseTransports(direction string, options []ConnTestTransport) ([]string, bool) {
	tui.Info(direction + " protocols")
	for i, option := range options {
		fmt.Printf("  %2d) %s\n", i+1, option.Name)
	}
	for {
		answer, ok := tui.PromptOrEnd("Protocol numbers (e.g. 1,5). Enter for all, 0 to go back: ")
		if !ok || answer == "0" {
			return nil, false
		}
		if answer == "" {
			return nil, true
		}
		nums := strings.Fields(strings.ReplaceAll(answer, ",", " "))
		selected := make([]string, 0, len(nums))
		for _, raw := range nums {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > len(options) {
				break
			}
			selected = append(selected, options[n-1].ID)
		}
		if len(selected) > 0 && len(selected) == len(nums) {
			return selected, true
		}
		tui.Error("Enter one or more protocol numbers from the list.")
	}
}

// RunConnTestKharejTUI runs the kharej side and prints the verdict.
func RunConnTestKharejTUI(raw string) bool {
	if a, err := parseConnTestLink(raw); err == nil && a.Batch {
		ctx, stop := connTestContext()
		defer stop()
		board := &ctPathBoard{}
		defer board.abandon()
		paths, err := runConnTestBatchesKharej(ctx, a, board, board.update)
		if reason := ctStopReason(ctx, err); reason != "" {
			board.stopped(reason)
			return false
		}
		board.abandon()
		ctSuiteSummary(os.Stdout, paths)
		if err != nil {
			tui.Error(err.Error())
			return false
		}
		return true
	}
	if a, err := parseConnTestLink(raw); err == nil && len(a.Routes) > 0 {
		ctx, stop := connTestContext()
		defer stop()
		board := &ctPathBoard{}
		defer board.abandon()
		paths, err := runConnTestSuiteKharej(ctx, a.Routes, board, board.update)
		if reason := ctStopReason(ctx, err); reason != "" {
			board.stopped(reason)
			return false
		}
		board.abandon()
		ctSuiteSummary(os.Stdout, paths)
		if err != nil {
			tui.Error(err.Error())
			return false
		}
		return true
	}

	ctx, stop := connTestContext()
	defer stop()
	fmt.Println()
	title := ""
	if a, err := parseConnTestLink(raw); err == nil {
		title = a.Host
	}
	ctMenuStage(os.Stdout, "1", "Connecting to Iran", "Fetching the test settings and starting this side's tunnels.")
	board := newCTBoard(os.Stdout, title)
	defer board.stopDrawing()
	results, best, err := RunConnTestKharej(ctx, raw, board, board.setAll)
	if err != nil {
		if reason := ctStopReason(ctx, err); reason != "" {
			board.stopped(reason)
			return false
		}
		board.abandon()
		tui.Error(err.Error())
		return false
	}
	board.finish(results, best)
	return true
}
