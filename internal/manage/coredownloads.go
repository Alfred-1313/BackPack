package manage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

type CoreDownloadItem struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	Error string `json:"error,omitempty"`
}

type CoreDownloadBatch struct {
	Items []CoreDownloadItem `json:"items"`
}

// DownloadMissingCores uses the same verified installers as individual updates.
// Rechecking between cores also detects dependencies installed by an earlier core.
func DownloadMissingCores(ctx context.Context, progress func(CoreDownloadBatch), log func(string)) (CoreDownloadBatch, error) {
	return DownloadCores(ctx, "--all", progress, log)
}

// DownloadCores installs missing helpers only. BackPack itself is maintained
// by the release updater.
func DownloadCores(ctx context.Context, target string, progress func(CoreDownloadBatch), log func(string)) (CoreDownloadBatch, error) {
	if os.Geteuid() != 0 {
		return CoreDownloadBatch{}, errors.New("installing cores requires root")
	}
	return downloadCores(ctx, target, coreUpdaters, CoreAvailability, progress, log)
}

func downloadCores(ctx context.Context, target string, cores []coreUpdater, inventory func(context.Context) map[string]bool,
	progress func(CoreDownloadBatch), log func(string)) (CoreDownloadBatch, error) {
	if target == "--all" {
		return downloadMissingCores(ctx, cores, inventory, progress, log)
	}
	for _, core := range cores {
		if core.id != target || core.id == "backpack" {
			continue
		}
		if core.supported != nil && !core.supported() {
			return CoreDownloadBatch{}, fmt.Errorf("%s downloads are unavailable on this platform", core.name)
		}
		return downloadMissingCores(ctx, []coreUpdater{core}, inventory, progress, log)
	}
	return CoreDownloadBatch{}, fmt.Errorf("unknown downloadable core %q", target)
}

func downloadMissingCores(ctx context.Context, cores []coreUpdater, inventory func(context.Context) map[string]bool,
	progress func(CoreDownloadBatch), log func(string)) (CoreDownloadBatch, error) {
	batch := CoreDownloadBatch{Items: []CoreDownloadItem{}}
	if err := ctx.Err(); err != nil {
		return batch, err
	}
	installed := inventory(ctx)
	if err := ctx.Err(); err != nil {
		return batch, err
	}
	var selected []coreUpdater
	for _, core := range cores {
		if core.id == "backpack" || installed[core.name] || core.supported != nil && !core.supported() {
			continue
		}
		selected = append(selected, core)
		batch.Items = append(batch.Items, CoreDownloadItem{ID: core.id, Name: core.name, State: "queued"})
	}
	publish := func() {
		progress(CoreDownloadBatch{Items: append([]CoreDownloadItem(nil), batch.Items...)})
	}
	publish()
	var failures []error
	for i, core := range selected {
		if err := ctx.Err(); err != nil {
			return batch, err
		}
		if installed[core.name] {
			batch.Items[i].State = "present"
			publish()
			continue
		}
		batch.Items[i].State = "installing"
		publish()
		log("Preparing " + core.name)
		work, cancel := context.WithTimeout(ctx, 4*time.Minute)
		err := core.update(work, log)
		cancel()
		if ctx.Err() != nil {
			batch.Items[i].State = "stopped"
			publish()
			return batch, ctx.Err()
		}
		installed = inventory(ctx)
		if err == nil && !installed[core.name] {
			err = errors.New("installation finished but the core could not be verified")
		}
		batch.Items[i].State = "installed"
		if err != nil {
			batch.Items[i].State, batch.Items[i].Error = "failed", err.Error()
			failures = append(failures, fmt.Errorf("%s: %w", core.name, err))
		}
		publish()
	}
	return batch, errors.Join(failures...)
}
