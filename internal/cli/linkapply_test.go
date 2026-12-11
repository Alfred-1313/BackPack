package cli

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/backpack/backpack/internal/gostdirect"
	"github.com/backpack/backpack/internal/manage"
)

// `backpack link apply` is what the one-line install runs on a kharej, so what
// it takes and what it says is the whole of that experience.
func TestLinkApplyTakesTheLinkAndSaysWhetherItConnected(t *testing.T) {
	prevApply, prevAwait, prevRoot := applyLink, awaitLink, isRoot
	t.Cleanup(func() { applyLink, awaitLink, isRoot = prevApply, prevAwait, prevRoot })
	isRoot = func() bool { return true }

	var gotLink string
	var gotOpts manage.LinkApplyOptions
	applyLink = func(raw string, o manage.LinkApplyOptions) (manage.LinkApplied, error) {
		gotLink, gotOpts = raw, o
		return manage.LinkApplied{Name: "client-443", Service: "backpack-client-443.service", Kind: "reverse",
			Transport: "tcp", Dials: "203.0.113.7:443", Backups: []string{"iran.example.com:443"},
			Active: true, RestartHours: 6, RestartMinute: 17}, nil
	}
	awaitLink = func(string, time.Duration) (bool, string) { return true, "" }

	// A link the shell split in two, and both options.
	r := Run([]string{"link", "apply", "--name", "k1", "--host=198.51.100.4", "backpack://abc", "def"})
	if r.Code != CodeOK {
		t.Fatalf("exit %d: %s", r.Code, r.Err)
	}
	if gotLink != "backpack://abcdef" || gotOpts.Name != "k1" || gotOpts.Host != "198.51.100.4" || gotOpts.MovePeer {
		t.Errorf("applied %q with %+v", gotLink, gotOpts)
	}
	for _, want := range []string{`"client-443"`, "203.0.113.7:443", "iran.example.com:443", "every 6 hours at :17 UTC", "Connected"} {
		if !strings.Contains(r.Out, want) {
			t.Errorf("the report does not say %q:\n%s", want, r.Out)
		}
	}
	if r := Run([]string{"link", "apply", "--move-peer", "backpack://abc"}); r.Code != CodeOK || !gotOpts.MovePeer {
		t.Fatalf("--move-peer was not applied: %+v, %+v", r, gotOpts)
	}

	// Not connected within the wait is reported as such, with an exit a
	// script can act on.
	awaitLink = func(string, time.Duration) (bool, string) { return false, "control channel not up" }
	if r := Run([]string{"link", "apply", "backpack://x"}); r.Code != CodeUnhealthy || !strings.Contains(r.Out, "Not connected yet") {
		t.Errorf("an unconnected tunnel: exit %d\n%s", r.Code, r.Out)
	}
}

func TestGostNameConflictHasAShortPrivateFailureReport(t *testing.T) {
	oldApply, oldRoot, oldColor := applyLink, isRoot, Color
	t.Cleanup(func() { applyLink, isRoot, Color = oldApply, oldRoot, oldColor })
	isRoot = func() bool { return true }
	applyLink = func(string, manage.LinkApplyOptions) (manage.LinkApplied, error) {
		return manage.LinkApplied{}, &gostdirect.NameConflictError{Name: "DE-Static"}
	}
	const token = "backpack://p.private-fixture"
	for _, colored := range []bool{false, true} {
		Color = colored
		r := Run([]string{"link", "apply", token})
		if r.Code != CodeFailed || r.Out != "" || strings.Count(r.Err, "\n") != 4 {
			t.Fatalf("expected three short lines on stderr: %+v", r)
		}
		for _, text := range []string{"Backpack · setup link", `GOST tunnel "DE-Static" already exists.`, "Choose another name on Iran or remove the existing tunnel."} {
			if !strings.Contains(r.Err, text) {
				t.Fatalf("missing %q: %s", text, r.Err)
			}
		}
		for _, text := range []string{token, "[Errno", "/etc/backpack", "Connected", "created"} {
			if strings.Contains(r.Err, text) {
				t.Fatalf("leaked or misleading %q: %s", text, r.Err)
			}
		}
		if colored != strings.Contains(r.Err, "\033[31m") {
			t.Fatal("incorrect color fallback")
		}
	}
}

func TestLinkApplyWaitsForDirectPeers(t *testing.T) {
	prevApply, prevAwait, prevRoot := applyLink, awaitLink, isRoot
	t.Cleanup(func() { applyLink, awaitLink, isRoot = prevApply, prevAwait, prevRoot })
	isRoot = func() bool { return true }
	for _, tr := range []string{"gre", "ip6gre", "gretap", "xdi", "pck", "l2tpv3"} {
		t.Run(tr, func(t *testing.T) {
			applyLink = func(string, manage.LinkApplyOptions) (manage.LinkApplied, error) {
				return manage.LinkApplied{Name: "direct-kharej", Service: "backpack-direct-kharej.service", Kind: "direct",
					Transport: tr, Peer: "203.0.113.7", Active: true}, nil
			}
			awaitLink = func(name string, wait time.Duration) (bool, string) {
				if name != "direct-kharej" || wait != linkAwait {
					t.Fatalf("unexpected wait for %s within %v", name, wait)
				}
				return true, "peer connected"
			}
			r := Run([]string{"link", "apply", "backpack://x"})
			for _, want := range []string{"peer      203.0.113.7", "Waiting for the Iran server", "Connected — the tunnel is up.", "link      peer connected"} {
				if r.Code != CodeOK || !strings.Contains(r.Out, want) {
					t.Errorf("exit %d, missing %q:\n%s", r.Code, want, r.Out)
				}
			}
			awaitLink = func(string, time.Duration) (bool, string) { return false, "no reply across the tunnel" }
			r = Run([]string{"link", "apply", "backpack://x"})
			if r.Code != CodeUnhealthy || !strings.Contains(r.Out, "Not connected yet (no reply across the tunnel)") {
				t.Errorf("exit %d:\n%s", r.Code, r.Out)
			}
		})
	}
}

func TestLinkApplyReportsUnverifiedHelpers(t *testing.T) {
	done := manage.LinkApplied{Name: "example", Service: "backpack-example.service", Kind: "direct", Transport: "gost", Active: true, External: true}
	if r := ReportLink(done); r.Code != CodeOK || !strings.Contains(r.Out, "Connection unverified") || strings.Contains(r.Out, "Connected —") {
		t.Fatalf("unexpected helper report: %+v", r)
	}
}

func TestGostSetupReportsListeningWithoutInventingAConnectedPeer(t *testing.T) {
	for _, transport := range []string{"GOST 2", "GOST 3"} {
		done := manage.LinkApplied{Name: "forward", Service: "bp-gost-direct-forward.service",
			Kind: "direct", Transport: transport, Peer: "192.0.2.1", Active: true,
			External: true, StatusUnavailable: true}
		r := ReportLink(done)
		if r.Code != CodeOK || !strings.Contains(r.Out, "Relay listening") ||
			!strings.Contains(r.Out, "peer connectivity unverified") || !strings.Contains(r.Out, "192.0.2.1") ||
			strings.Contains(r.Out, "Connected —") || strings.Contains(r.Out, "Waiting for") {
			t.Fatalf("%s claimed an observed peer: %+v", transport, r)
		}
	}
}

func TestOmniGREReportMatchesTheNativeSetupOutput(t *testing.T) {
	beforeProgress, beforeColor := Progress, Color
	t.Cleanup(func() { Progress, Color = beforeProgress, beforeColor })
	Color = false
	want := "\n  Backpack · setup link\n" + rule +
		"  ✓ Tunnel \"ddd\" created   direct · GRE\n" +
		"    peer      194.107.116.21\n" +
		"  ◌ Waiting for the Iran server …\n" +
		"  ✓ Connected — the tunnel is up.\n" +
		"    link      peer connected\n" + rule
	for _, stream := range []bool{false, true} {
		var live strings.Builder
		Progress = nil
		if stream {
			Progress = func(text string) { live.WriteString(text) }
		}
		got := ReportLink(manage.LinkApplied{Name: "ddd", Kind: "direct", Transport: "GRE (IPv4)",
			Peer: "194.107.116.21", Active: true, External: true,
			AwaitPeer: func(time.Duration) (bool, string) { return true, "peer answered across the tunnel" }})
		if got.Code != CodeOK || live.String()+got.Out != want {
			t.Fatalf("stream=%v, output mismatch:\n%q", stream, live.String()+got.Out)
		}
	}
}

func TestLinkApplyPrintsOnlyTheKnownPeerEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name, peer, dials, want string
	}{
		{"IPv4", "198.51.100.41", "", "peer      198.51.100.41"},
		{"IPv6", "[2001:db8::41]", "", "peer      2001:db8::41"},
		{"Dialing", "198.51.100.41", "198.51.100.41:443", "dials     198.51.100.41:443"},
		{"Unknown", "", "", ""},
		{"Wildcard", "0.0.0.0", "", ""},
		{"Terminal control", "198.51.100.41\x1b[2J", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ReportLink(manage.LinkApplied{Name: "qa-kharej", Kind: "direct", Transport: "xdi",
				Service: "qa-kharej.service", Peer: tc.peer, Dials: tc.dials, Active: true,
				AwaitPeer: func(time.Duration) (bool, string) { return true, "peer connected" }})
			if tc.want != "" && !strings.Contains(r.Out, tc.want) {
				t.Fatalf("missing endpoint %q in %q", tc.want, r.Out)
			}
			if !strings.HasPrefix(tc.want, "peer") && strings.Contains(r.Out, "peer      ") {
				t.Fatalf("unexpected peer row: %q", r.Out)
			}
			if r.Code != CodeOK || !strings.Contains(r.Out, "Connected — the tunnel is up.") || !strings.HasSuffix(r.Out, rule) {
				t.Fatalf("incorrect end of report: %+v", r)
			}
		})
	}
}

func TestKharejWaitingReportDoesNotClaimAConnection(t *testing.T) {
	previousColor, previousProgress := Color, Progress
	t.Cleanup(func() { Color, Progress = previousColor, previousProgress })
	Progress = nil
	for _, colored := range []bool{false, true} {
		Color = colored
		result := ReportLink(manage.LinkApplied{Name: "sample", Kind: "direct", Transport: "gre", Peer: "192.0.2.1", Active: true, MovedKharej: true, WaitingKharej: true})
		if result.Code != CodeUnhealthy || !strings.Contains(result.Out, "Iran saved the new Kharej") ||
			!strings.Contains(result.Out, "192.0.2.1") || strings.Contains(result.Out, "confirmed the connection") {
			t.Fatalf("waiting must be a failed connectivity result while retaining the selected peer: %+v", result)
		}
		if colored && !strings.Contains(result.Out, "\033[31;1m!") {
			t.Fatal("waiting result needs the error color")
		}
	}
}

func TestLinkApplyRefusesWhatItCannotDo(t *testing.T) {
	prevApply, prevRoot := applyLink, isRoot
	t.Cleanup(func() { applyLink, isRoot = prevApply, prevRoot })
	applyLink = func(string, manage.LinkApplyOptions) (manage.LinkApplied, error) {
		t.Fatal("nothing should have been applied")
		return manage.LinkApplied{}, nil
	}

	isRoot = func() bool { return false }
	if r := Run([]string{"link", "apply", "backpack://x"}); r.Code != CodeFailed || !strings.Contains(r.Err, "root") {
		t.Errorf("not root: exit %d %q", r.Code, r.Err)
	}
	isRoot = func() bool { return true }
	for _, args := range [][]string{{"link"}, {"link", "apply"}, {"link", "apply", "--name"}, {"link", "apply", "--bogus", "x"}, {"link", "show", "x"}} {
		if r := Run(args); r.Code != CodeUsage {
			t.Errorf("%q: exit %d, want usage", args, r.Code)
		}
	}
	if !IsCommand("link") {
		t.Error("main would not route `backpack link` here")
	}
}

func TestLinkRemoveRequiresRootAndKeepsTheExplicitPeerName(t *testing.T) {
	oldRoot, oldRemove := isRoot, removeLink
	t.Cleanup(func() { isRoot, removeLink = oldRoot, oldRemove })
	called := false
	removeLink = func(link, name string) (string, error) {
		called = true
		if link != "backpack-remove://1.test" || name != "foreign" {
			t.Fatalf("link %q, name %q", link, name)
		}
		return name, nil
	}
	args := []string{"link", "remove", "--name", "foreign", "backpack-remove://1.test"}
	isRoot = func() bool { return false }
	if r := Run(args); r.Code != CodeFailed || called {
		t.Fatal("removal ran without root")
	}
	isRoot = func() bool { return true }
	if r := Run(args); r.Code != CodeOK || !called || !strings.Contains(r.Out, "foreign") {
		t.Fatalf("removal output: %+v", r)
	}
}

func TestLinkRemoveUsesACompactResultAndKeepsFailuresDistinct(t *testing.T) {
	oldRoot, oldRemove, oldColor := isRoot, removeLink, Color
	t.Cleanup(func() { isRoot, removeLink, Color = oldRoot, oldRemove, oldColor })
	isRoot = func() bool { return true }
	const token = "backpack-remove://1.private-test-token"
	for _, colored := range []bool{false, true} {
		Color = colored
		for _, tc := range []struct {
			name, removed, message, marker, color string
		}{
			{name: "removed", removed: "svsv-kharej", message: `Removed "svsv-kharej" from Kharej.`, marker: "✓", color: "32"},
			{name: "not found", message: `No matching Kharej tunnel for "svsv".`, marker: "✕", color: "31"},
			{name: "failed", message: "permission denied", marker: "✕", color: "31"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				removeLink = func(raw, name string) (string, error) {
					if raw != token || name != "" {
						t.Fatal("removal input changed")
					}
					if tc.removed == "" {
						return "", errors.New(tc.message)
					}
					return tc.removed, nil
				}
				r := Run([]string{"link", "remove", token})
				text := r.Out + r.Err
				marker := tc.marker
				if colored {
					marker += "\033[0m"
				}
				if strings.Contains(text, token) || strings.Count(text, "\n") != 3 {
					t.Fatalf("expected a private, two-line report: %q", text)
				}
				if !strings.Contains(text, "Backpack · remove tunnel") || !strings.Contains(text, marker+" "+tc.message) {
					t.Fatalf("missing removal result: %q", text)
				}
				if colored != strings.Contains(text, "\033["+tc.color+"m") {
					t.Fatalf("incorrect color handling: %q", text)
				}
				if tc.removed == "" {
					if r.Code != CodeFailed || r.Out != "" {
						t.Fatalf("failure must stay on stderr with its failing exit code: %+v", r)
					}
				} else if r.Code != CodeOK || r.Err != "" {
					t.Fatalf("success must stay on stdout: %+v", r)
				}
			})
		}
	}
}
