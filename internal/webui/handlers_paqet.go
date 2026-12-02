package webui

import (
	"context"
	"net/http"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/paqetcore"
)

func (s *server) handlePaqet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var f manage.PaqetForm
	if err := decodeJSON(w, r, &f); err != nil {
		http.Error(w, "invalid Paqet form", http.StatusBadRequest)
		return
	}
	out, err := manage.StartPaqet(r.Context(), s.ctx, f)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, out)
}

var paqetCore = releaseCore{name: paqetcore.Label, repo: paqetcore.Repository, jobKind: "paqet-core", command: paqetcore.UpdateCommand, install: paqetcore.InstallUpdate,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := paqetcore.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
	}}

func (s *server) handlePaqetUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, paqetCore)
}
func (s *server) handlePaqetCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, paqetCore)
}
