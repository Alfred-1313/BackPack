package cli

import (
	"strings"
	"testing"
)

func TestCommandGuideAndCoreUpdatesAreRegistered(t *testing.T) {
	for _, name := range []string{"commands", "cores"} {
		if !IsCommand(name) {
			t.Errorf("%q is not a command entry point", name)
		}
	}
	guide := Run([]string{"commands"})
	for _, command := range []string{"sudo backpack -update", "sudo backpack cores update --all",
		"sudo backpack cores update eztunnel", "sudo backpack cores update sing-box", "backpack tunnel list"} {
		if guide.Code != CodeOK || !strings.Contains(guide.Out, command) {
			t.Errorf("command guide is missing %q", command)
		}
	}
	if got := Run([]string{"cores", "update", "unknown"}); got.Code != CodeUsage || !strings.Contains(got.Err, "Unknown core") {
		t.Fatalf("unknown update target: %+v", got)
	}
}
