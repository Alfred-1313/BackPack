package gretapcore

import (
	"strings"
	"testing"
)

func TestCheckedSourceRejectsTamperedScript(t *testing.T) {
	if _, err := checkedSource(strings.NewReader("#!/bin/bash\n"), scriptDigest); err == nil {
		t.Fatal("tampered Gretap script must be rejected")
	}
}

func TestUpdateCommandMatchesPinnedVersion(t *testing.T) {
	if got := UpdateCommand(Version); got != "sudo backpack gretap update "+Version {
		t.Fatalf("unexpected update command: %q", got)
	}
	if got := UpdateCommand("v9.9.9"); got != "" {
		t.Fatalf("unexpected command for unverified tag: %q", got)
	}
}
