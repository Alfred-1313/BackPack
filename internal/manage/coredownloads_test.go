package manage

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestDownloadMissingCoresSkipsInstalledDependenciesAndRetriesFailures(t *testing.T) {
	installed := map[string]bool{"Existing": true, "BackPack": true}
	var calls []string
	fail := true
	installer := func(name string) func(context.Context, func(string)) error {
		return func(context.Context, func(string)) error {
			calls = append(calls, name)
			if name == "First" {
				installed["Dependency"] = true
			}
			if name == "Broken" && fail {
				return errors.New("download refused")
			}
			if name != "Unverified" {
				installed[name] = true
			}
			return nil
		}
	}
	var cores []coreUpdater
	for _, name := range []string{"Existing", "First", "Dependency", "Broken", "Unverified", "Last", "BackPack"} {
		cores = append(cores, coreUpdater{id: name, name: name, update: installer(name)})
	}
	cores[len(cores)-1].id = "backpack"
	cores = append(cores, coreUpdater{id: "unsupported", name: "Unsupported", supported: func() bool { return false }, update: installer("Unsupported")})
	read := func(context.Context) map[string]bool { return installed }
	var snapshots []CoreDownloadBatch
	report, err := downloadMissingCores(t.Context(), cores, read, func(batch CoreDownloadBatch) { snapshots = append(snapshots, batch) }, func(string) {})
	if err == nil || !slices.Equal(calls, []string{"First", "Broken", "Unverified", "Last"}) {
		t.Fatalf("unexpected installs %v, error %v", calls, err)
	}
	var states []string
	for _, item := range report.Items {
		states = append(states, item.State)
	}
	if !slices.Equal(states, []string{"installed", "present", "failed", "failed", "installed"}) {
		t.Fatalf("unexpected per-core outcomes: %v", states)
	}
	if snapshots[0].Items[0].State != "queued" || report.Items[2].Error != "download refused" {
		t.Fatal("an earlier snapshot changed, or the download error was lost")
	}
	fail, calls = false, nil
	_, _ = downloadMissingCores(t.Context(), cores, read, func(CoreDownloadBatch) {}, func(string) {})
	if !slices.Equal(calls, []string{"Broken", "Unverified"}) {
		t.Fatalf("retry reinstalled existing cores: %v", calls)
	}
}

func TestDownloadMissingCoresCancellationStopsTheQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var called bool
	cores := []coreUpdater{
		{id: "first", name: "First", update: func(ctx context.Context, _ func(string)) error {
			cancel()
			return ctx.Err()
		}},
		{id: "second", name: "Second", update: func(context.Context, func(string)) error { called = true; return nil }},
	}
	report, err := downloadMissingCores(ctx, cores, func(context.Context) map[string]bool { return nil }, func(CoreDownloadBatch) {}, func(string) {})
	if !errors.Is(err, context.Canceled) || called || report.Items[0].State != "stopped" || report.Items[1].State != "queued" {
		t.Fatalf("cancelled queue continued: %+v %v", report, err)
	}
}

func TestDownloadOneCoreDoesNotInstallOthersOrReplaceAnInstalledCore(t *testing.T) {
	installed := make(map[string]bool)
	count := 0
	cores := []coreUpdater{
		{id: "xray", name: "Xray", update: func(context.Context, func(string)) error {
			count++
			installed["Xray"] = true
			return nil
		}},
		{id: "sing-box", name: "sing-box", update: func(context.Context, func(string)) error {
			t.Fatal("a different core was installed")
			return nil
		}},
	}
	run := func(target string) (CoreDownloadBatch, error) {
		return downloadCores(t.Context(), target, cores, func(context.Context) map[string]bool {
			return installed
		}, func(CoreDownloadBatch) {}, func(string) {})
	}
	if batch, err := run("xray"); err != nil || len(batch.Items) != 1 || batch.Items[0].State != "installed" {
		t.Fatalf("install: %+v %v", batch, err)
	}
	if batch, err := run("xray"); err != nil || len(batch.Items) != 0 || count != 1 {
		t.Fatalf("repeat: %+v %v, installer called %d times", batch, err, count)
	}
	if _, err := run("backpack"); err == nil {
		t.Fatal("BackPack was accepted as a downloadable helper")
	}
}
