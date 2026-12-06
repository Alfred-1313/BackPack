package webui

import (
	"context"
	"errors"
	"net/http"

	"github.com/backpack/backpack/internal/assetfetch"
	"github.com/backpack/backpack/internal/control"
	"github.com/backpack/backpack/internal/manage"
)

const coreInstallGroup = "core-install"
const coreDownloadsKind = "core-downloads"

func (s *server) handleCoreDownloads(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet, http.MethodDelete:
		id := r.URL.Query().Get("id")
		job, ok := s.jobs.Latest(coreDownloadsKind)
		if id != "" {
			job, ok = s.jobs.Get(id)
		}
		if !ok || job.Kind != coreDownloadsKind {
			if id == "" && r.Method == http.MethodGet {
				writeJSON(w, nil)
				return
			}
			http.Error(w, "core download status expired", http.StatusNotFound)
			return
		}
		if r.Method == http.MethodDelete {
			s.jobs.Cancel(job.ID)
		}
		writeJSON(w, job)
	case http.MethodPost:
		job, err := s.jobs.StartGrouped(s.jobCtx(), coreDownloadsKind, "Missing cores", coreInstallGroup,
			func(ctx context.Context, p *control.Progress) (any, error) {
				ctx = assetfetch.WithProgress(ctx, p.Download)
				return manage.DownloadMissingCores(ctx, func(batch manage.CoreDownloadBatch) {
					p.Download("", 0, 0)
					p.Snapshot(batch)
				}, func(step string) { p.Step("%s", step) })
			})
		var busy control.ErrBusy
		if errors.As(err, &busy) {
			http.Error(w, "A core installation is already running. Wait for it to finish.", http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, job)
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
