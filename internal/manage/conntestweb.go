package manage

import (
	"strings"
	"time"

	"github.com/backpack/backpack/internal/gostdirect"
)

// What the web panel's Connection Test section needs from the test that the
// menu runs. The panel drives the same StartConnTestIran → Joined → Run →
// Fetched sequence connTestIranMenu does; these are the few facts it would
// otherwise have to copy.

// ConnTestJoinWait is how long the Iran side waits for the kharej to check in.
func ConnTestJoinWait() time.Duration { return connTestJoinWait }

// ConnTestRunTime is about how long the tunnels take to be judged once the
// kharej has joined, including helper setup and the serial speed runs.
// It is what the panel counts down from, so it errs a little long rather than
// reaching zero with rows still filling.
func ConnTestRunTime() time.Duration {
	soak := time.Duration(connTestSoak) * time.Second
	return connTestConnectWait + soak + 80*time.Second +
		ConnTestSpeedTime(len(connTestReverse)-1+len(connTestDirect)) +
		time.Duration(len(ctExtraCases()))*ctExtraTime()
}

func ConnTestEstimate(o ConnTestOptions) time.Duration {
	if o.BatchSize > 0 {
		if groups, err := ctBatchPlan(o); err == nil && len(groups) > 1 {
			var total time.Duration
			for _, group := range groups {
				total += ConnTestEstimate(ctBatchOptions(o, group))
			}
			return total
		}
	}
	if o.scope == "spoof" {
		return time.Duration(connTestSoak)*time.Second + 30*time.Second
	}
	count := 0
	for _, tr := range connTestReverse {
		if o.selected("reverse", tr) && tr != "udp" && tr != "udp-padder" {
			count++
		}
	}
	for _, tr := range connTestDirect {
		if o.Direct && o.selected("direct", tr) {
			count++
		}
	}
	estimate := connTestConnectWait + time.Duration(connTestSoak)*time.Second + 80*time.Second
	extraTime := ctExtraTime()
	if o.LatencyOnly {
		extraTime -= ConnTestSpeedTime(1)
	} else {
		estimate += ConnTestSpeedTime(count)
	}
	if o.ExtraTransports {
		for _, c := range append(ctExtraCases(), ctDaggerCases()...) {
			if o.selected(c.kind, c.tr) {
				estimate += extraTime
			}
		}
	}
	return estimate
}

// ConnTestSpeedTime estimates one measurement in each direction, counted at one
// stage past the ones that always run so fast paths do not push countdowns far
// behind.
func ConnTestSpeedTime(tunnels int) time.Duration {
	return time.Duration(tunnels) * (time.Duration(2*(ctSpeedAlways+1))*(ctSpeedWarmup+ctSpeedMaximum) + time.Second)
}

// ConnTestSpeedLeft estimates what is left of the speed phase from the rows'
// phases, or 0 when it has not started.
func ConnTestSpeedLeft(phases []string) time.Duration {
	var left time.Duration
	started := false
	for _, p := range phases {
		switch p {
		case "speed-queued":
			left += ConnTestSpeedTime(1)
		case "speed":
			started = true
			left += ConnTestSpeedTime(1)
		}
	}
	if !started {
		return 0
	}
	return left
}

func ctExtraTime() time.Duration {
	return connTestConnectWait + time.Duration(connTestSoak)*time.Second + ConnTestSpeedTime(1) + 70*time.Second
}

// ConnTestTimeLeft estimates the serial work that remains once speed tests or
// one of the helper transports has started. While parallel echoes are still
// running, the caller keeps the overall estimate.
func ConnTestTimeLeft(rows []ConnTestResult) time.Duration {
	var native []string
	var helpers time.Duration
	active, nativeProbing := false, false
	for _, row := range rows {
		if row.Phase == ctPhaseStageQueued || row.Phase == ctPhaseBatchQueued {
			return 0
		}
		if gostdirect.ModeVersion(row.Transport) == 0 && !strings.HasPrefix(row.Transport, ctOmniPrefix) {
			native = append(native, row.Phase)
			nativeProbing = nativeProbing || (row.Status == ctTesting && !ctSpeedPhase(row.Phase))
			continue
		}
		switch row.Phase {
		case ctPhaseTransportQueued:
			helpers += ctExtraTime()
		case ctPhaseStabilityReady, ctPhaseTransportSetup, ctPhaseTransportConnect:
			helpers += ctExtraTime()
			active = true
		case "speed":
			helpers += ConnTestSpeedTime(1)
			active = true
		case ctPhaseTransportCleanup:
			helpers += 40 * time.Second
			active = true
		case ctPhaseTransportEcho:
			remaining := max(0, row.Total-row.Tried)
			helpers += time.Duration(remaining)*time.Second + ConnTestSpeedTime(1)
			active = true
		case "speed-queued":
			helpers += ConnTestSpeedTime(1)
			active = true
		}
	}
	left := ConnTestSpeedLeft(native)
	if nativeProbing || (left == 0 && !active) {
		return 0
	}
	if left == 0 {
		// A helper can be active while all native speed tests are still queued.
		for _, phase := range native {
			if phase == "speed-queued" {
				left += ConnTestSpeedTime(1)
			}
		}
	}
	return left + helpers
}

// ConnTestName is a tested transport's name as the menus print it: "TCP MUX",
// "KCP FEC", "Iran→Kharej".
func ConnTestName(tr string) string { return ctName(tr) }

// ConnTestNameOf is ConnTestName for a row of the given kind: "xDiRvs" for
// the reverse xdi, "xDi" for the direct one.
func ConnTestNameOf(kind, tr string) string { return ctNameOf(kind, tr) }

// ConnTestCoreName keeps the engine label consistent across the panel and CLI.
func ConnTestCoreName(id string) string { return ctTerminalCore(id) }
