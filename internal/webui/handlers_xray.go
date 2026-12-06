package webui

import (
	"context"
	"errors"
	"net/http"

	"github.com/backpack/backpack/internal/assetfetch"
	"github.com/backpack/backpack/internal/control"
	"github.com/backpack/backpack/internal/singboxcore"
	"github.com/backpack/backpack/internal/xraycore"
)

type selectableCore struct {
	name, kind string
	normalize  func(string) (string, error)
	install    func(context.Context, string, func(string)) error
	command    func(string) string
}

var xrayCore = selectableCore{
	name: "Xray", kind: "xray-core", normalize: xraycore.NormalizeTag, install: xraycore.Install,
}
var officialSingBoxCore = selectableCore{
	name: singboxcore.Label, kind: "sing-box-core", normalize: singboxcore.NormalizeTag,
	install: singboxcore.Install, command: singboxcore.UpdateCommand,
}

func (core selectableCore) writeJob(w http.ResponseWriter, job control.Job) {
	command := ""
	if job.State == control.Succeeded && core.command != nil {
		command = core.command(job.Target)
	}
	writeCoreJob(w, job, command)
}

func writeCoreJob(w http.ResponseWriter, job control.Job, command string) {
	out := map[string]any{
		"id": job.ID, "target": job.Target, "step": job.Step, "error": job.Err,
		"running": job.State == control.Running, "succeeded": job.State == control.Succeeded,
		"command": command,
	}
	if job.Download.Asset != "" {
		out["download"] = job.Download
	}
	writeJSON(w, out)
}

func (s *server) handleXrayReleases(w http.ResponseWriter, r *http.Request) {
	serveOfficialReleases(w, r, xraycore.Releases)
}

func (s *server) handleSingBoxReleases(w http.ResponseWriter, r *http.Request) {
	serveOfficialReleases(w, r, singboxcore.Releases)
}

func serveOfficialReleases[T any](w http.ResponseWriter, r *http.Request, list func(context.Context) ([]T, error)) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	releases, err := list(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, releases)
}

func (s *server) handleXrayCore(w http.ResponseWriter, r *http.Request) {
	s.serveSelectableCore(w, r, xrayCore)
}

func (s *server) handleSingBoxCore(w http.ResponseWriter, r *http.Request) {
	s.serveSelectableCore(w, r, officialSingBoxCore)
}

func (s *server) serveSelectableCore(w http.ResponseWriter, r *http.Request, core selectableCore) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		id := r.URL.Query().Get("id")
		if id == "" {
			job, ok := s.jobs.Latest(core.kind)
			if ok && job.State == control.Running {
				core.writeJob(w, job)
			} else {
				writeJSON(w, nil)
			}
			return
		}
		job, ok := s.jobs.Get(id)
		if !ok || job.Kind != core.kind {
			http.Error(w, core.name+" update status is no longer available. Check the installed version.", http.StatusNotFound)
			return
		}
		core.writeJob(w, job)
	case http.MethodPost:
		var req struct {
			Version string `json:"version"`
		}
		if err := decodeJSON(w, r, &req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		tag, err := core.normalize(req.Version)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		job, err := s.jobs.StartGrouped(s.jobCtx(), core.kind, tag, coreInstallGroup, func(ctx context.Context, p *control.Progress) (any, error) {
			ctx = assetfetch.WithProgress(ctx, p.Download)
			err := core.install(ctx, tag, func(step string) { p.Step("%s", step) })
			noteJob(err)
			return nil, err
		})
		var busy control.ErrBusy
		if errors.As(err, &busy) {
			http.Error(w, core.name+" update already in progress for "+busy.Running.Target, http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		core.writeJob(w, job)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
