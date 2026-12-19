package cli

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/manage"
)

func TestCommandGuideAndCoreUpdatesAreRegistered(t *testing.T) {
	for _, name := range []string{"commands", "cores"} {
		if !IsCommand(name) {
			t.Errorf("%q is not a command entry point", name)
		}
	}
	guide := Run([]string{"commands"})
	for _, command := range []string{"sudo backpack -update", "sudo backpack cores update --all",
		"sudo backpack cores download --all", "sudo backpack cores download eztunnel", "sudo backpack cores download sing-box",
		"sudo backpack cores update eztunnel", "sudo backpack cores update sing-box", "backpack tunnel list"} {
		if guide.Code != CodeOK || !strings.Contains(guide.Out, command) {
			t.Errorf("command guide is missing %q", command)
		}
	}
	if got := Run([]string{"cores", "update", "unknown"}); got.Code != CodeUsage || !strings.Contains(got.Err, "Unknown core") {
		t.Fatalf("unknown update target: %+v", got)
	}
}

func TestCoreDownloadRejectsInvalidTargets(t *testing.T) {
	for _, args := range [][]string{
		{"cores", "download"}, {"cores", "download", "unknown"},
		{"cores", "download", "backpack"}, {"cores", "download", "sing-box", "xray"},
	} {
		if got := Run(args); got.Code != CodeUsage {
			t.Errorf("Run(%v) = %+v, want usage error", args, got)
		}
	}
	if got := Run([]string{"cores", "--help"}); got.Code != CodeOK ||
		!strings.Contains(got.Out, "sudo backpack cores download --all | <core>") {
		t.Fatalf("core help: %+v", got)
	}
}

func TestCoreDownloadReportsProgressAndErrors(t *testing.T) {
	var lines []string
	log := func(line string) { lines = append(lines, line) }
	downloadError := errors.New("Xray: download failed")
	err := runCoreDownload(t.Context(), "--all", log, func(ctx context.Context, target string,
		progress func(manage.CoreDownloadBatch), log func(string)) (manage.CoreDownloadBatch, error) {
		if target != "--all" {
			t.Fatal(target)
		}
		batch := manage.CoreDownloadBatch{Items: []manage.CoreDownloadItem{
			{ID: "sing-box", Name: "sing-box", State: "installed"},
			{ID: "xray", Name: "Xray", State: "installing"},
		}}
		progress(batch)
		batch.Items[1].State = "failed"
		progress(batch)
		return batch, downloadError
	})
	if !errors.Is(err, downloadError) || !slices.Equal(lines, []string{
		"[1/2] sing-box  Installed", "[2/2] Xray  Downloading", "[2/2] Xray  Failed",
	}) {
		t.Fatalf("progress = %v, error = %v", lines, err)
	}
}
