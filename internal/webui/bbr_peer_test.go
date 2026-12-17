package webui

import (
	"encoding/base64"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestBBRChoicesRequireARegisteredWorkingAlgorithm(t *testing.T) {
	var attempted []string
	got := currentBBRChoices([]string{"reno", "cubic", "bbr", "tsunami", "bbrplus", "bbr", "other"}, func(name string) bool {
		attempted = append(attempted, name)
		return name != "tsunami"
	})
	if !slices.Equal(got, []string{"4", "7"}) || !slices.Equal(attempted, []string{"bbr", "bbrplus", "tsunami"}) {
		t.Fatalf("choices %v, attempted %v", got, attempted)
	}
	if got := currentBBRChoices([]string{"reno", "cubic"}, probeTCP); len(got) != 0 {
		t.Fatal(got)
	}
	for _, id := range bbrOrder {
		if got := currentBBRChoices([]string{netSpeedAlgorithms[id]}, func(string) bool { return true }); !slices.Equal(got, []string{id}) {
			t.Fatalf("missing %s", id)
		}
	}
}

func TestBBRSelectionIsExactAndBounded(t *testing.T) {
	for _, id := range bbrOrder {
		p := bbrSelection{"amd64", "6.8.0-155-generic", id, ""}
		if got, err := parseBBRSelection(p.token()); err != nil || p != got {
			t.Fatal(p, got, err)
		}
	}
	for _, raw := range []string{"", "amd64:../../kernel:4:", "amd64:6;reboot:4:", "amd64:6.8.0-generic:9:", "amd64:6.8.0-generic:4:3:more", "amd64:6.8.0-generic:4:4", "amd64:6.8.0-generic:5:3", "other:6.8.0:4:", strings.Repeat("x", 130)} {
		if _, err := parseBBRSelection(bbrPeerPrefix + base64.RawURLEncoding.EncodeToString([]byte(raw))); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, token := range []string{"", netSpeedRestoreToken, bbrPeerPrefix + "AQ!", bbrPeerPrefix + "AQQ"} {
		if _, err := parseBBRSelection(token); err == nil {
			t.Fatal(token)
		}
	}
}

func TestBBRPeerCommandRequiresVerifiedState(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("no peer kernel support")
	}
	s := netSpeedState{Kernel: "6.8.0-155-generic", BBRChoices: []string{"4", "7"}, Congestion: "cubic"}
	if len(verifiedPeerCommands(s)) != 0 {
		t.Fatal("not active")
	}
	s.Congestion = "bbr"
	for _, phase := range []string{"downloading", "running", "stopping", "rebooting", "stopped", "failed", "reboot-required"} {
		s.Phase = phase
		if len(verifiedPeerCommands(s)) != 0 {
			t.Fatal(phase)
		}
	}
	check := func(id string, want bbrSelection) {
		t.Helper()
		commands := verifiedPeerCommands(s)
		parts := strings.Split(commands[id], "'")
		if len(parts) != 3 || parts[0] != "sudo backpack network netspeed apply " || parts[2] != "" {
			t.Fatal(commands)
		}
		if got, err := parseBBRSelection(parts[1]); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	s.Phase = "finished"
	check("4", bbrSelection{runtime.GOARCH, s.Kernel, "4", ""})
	s.Congestion = "bbrplus"
	check("7", bbrSelection{runtime.GOARCH, s.Kernel, "7", ""})
	if len(verifiedPeerCommands(s)) != 1 {
		t.Fatal("offered an inactive algorithm")
	}
	s.Choice = bbr3Action
	s.Phase, s.RebootRequired, s.TargetKernel = "reboot-required", true, "7.3.9-x64v2-xanmod1"
	check(bbr3Action, bbrSelection{runtime.GOARCH, s.TargetKernel, "4", "3"})
	if len(verifiedPeerCommands(s)) != 1 {
		t.Fatal("included previous settings")
	}
	s.TargetKernel = "6.8.0-155-generic"
	if len(verifiedPeerCommands(s)) != 0 {
		t.Fatal("not a verified XanMod target")
	}
	s.Kernel, s.Phase, s.RebootRequired = "7.3.9-x64v2-xanmod1", "finished", false
	s.BBRVersion, s.Congestion = "3", "bbr"
	check(bbr3Action, bbrSelection{runtime.GOARCH, s.Kernel, "4", "3"})
	s.BBRChoices = nil
	if len(verifiedPeerCommands(s)) != 0 {
		t.Fatal("socket check failed")
	}
}
