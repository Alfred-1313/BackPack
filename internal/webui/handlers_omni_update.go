package webui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/backpack/backpack/internal/control"
	"github.com/backpack/backpack/internal/omni"
)

const jobOmniCore = "omni-core"

func (s *server) handleOmniUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	check, err := omni.CheckUpdate(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	command := ""
	if check.Installed == check.Latest {
		command = omni.UpdateCommand(check.Latest)
	}
	writeJSON(w, struct {
		omni.UpdateCheck
		Command string `json:"command,omitempty"`
	}{check, command})
}

func writeOmniUpdateJob(w http.ResponseWriter, job control.Job) {
	command := ""
	if job.State == control.Succeeded {
		command = omni.UpdateCommand(job.Target)
	}
	writeJSON(w, map[string]any{
		"id": job.ID, "target": job.Target, "step": job.Step, "error": job.Err,
		"running": job.State == control.Running, "succeeded": job.State == control.Succeeded,
		"command": command,
	})
}

func (s *server) handleOmniCore(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		id := r.URL.Query().Get("id")
		if id == "" {
			job, ok := s.jobs.Latest(jobOmniCore)
			if ok && job.State == control.Running {
				writeOmniUpdateJob(w, job)
			} else {
				writeJSON(w, nil)
			}
			return
		}
		job, ok := s.jobs.Get(id)
		if !ok || job.Kind != jobOmniCore {
			http.Error(w, "OmniTunnel update status expired", http.StatusNotFound)
			return
		}
		writeOmniUpdateJob(w, job)
	case http.MethodPost:
		var req struct {
			Version string `json:"version"`
		}
		if err := decodeJSON(w, r, &req); err != nil || omni.UpdateCommand(req.Version) == "" {
			http.Error(w, "invalid OmniTunnel release tag", http.StatusBadRequest)
			return
		}
		job, err := s.jobs.Start(s.jobCtx(), jobOmniCore, req.Version, func(ctx context.Context, p *control.Progress) (any, error) {
			ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			p.Step("Checking Alfred-1313/OmniTunnel releases…")
			check, err := omni.CheckUpdate(ctx)
			if err != nil {
				return nil, err
			}
			if check.Latest != req.Version {
				return nil, fmt.Errorf("the latest OmniTunnel release is now %s; check again before updating", check.Latest)
			}
			p.Step("Downloading and verifying %s…", check.Asset)
			return nil, omni.InstallUpdate(ctx, req.Version)
		})
		var busy control.ErrBusy
		if errors.As(err, &busy) {
			http.Error(w, "OmniTunnel "+busy.Running.Target+" is already being installed", http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeOmniUpdateJob(w, job)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
