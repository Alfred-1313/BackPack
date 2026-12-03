package manage

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestBulkCoreUpdateSkipsMissingAndContinuesAfterFailure(t *testing.T) {
	var called, output []string
	failed := errors.New("download failed")
	update := func(name string, err error) func(context.Context, func(string)) error {
		return func(context.Context, func(string)) error {
			called = append(called, name)
			return err
		}
	}
	cores := []coreUpdater{
		{"absent", "Not installed", nil, update("absent", nil)},
		{"first", "First", nil, update("first", failed)},
		{"unavailable", "Unavailable", func() bool { return false }, update("unavailable", nil)},
		{"second", "Second", nil, update("second", nil)},
		{"backpack", "BackPack", nil, update("backpack", nil)},
	}
	installed := map[string]bool{"First": true, "Second": true, "Unavailable": true, "BackPack": true}
	err := runCoreUpdates(t.Context(), "--all", installed, cores, func(line string) { output = append(output, line) })
	if !errors.Is(err, failed) || !slices.Equal(called, []string{"first", "second", "backpack"}) {
		t.Fatalf("bulk updates called %v, error %v", called, err)
	}
	report := strings.Join(output, "\n")
	for _, want := range []string{"Not installed  Skipped", "Unavailable  Skipped", "First  Failed", "Second  Up to date"} {
		if !strings.Contains(report, want) {
			t.Errorf("missing %q in update output", want)
		}
	}
}

func TestNamedCoreUpdateDoesNotDependOnInstalledInventory(t *testing.T) {
	called := false
	cores := []coreUpdater{{"eztunnel", "EZTunnel", nil, func(context.Context, func(string)) error {
		called = true
		return nil
	}}}
	if err := runCoreUpdates(t.Context(), "eztunnel", nil, cores, func(string) {}); err != nil || !called {
		t.Fatalf("named update was not run: %v", err)
	}
}
