package webui

import (
	"context"
	"net/http"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/pahlavi"
)

func (s *server) handlePahlavi(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var f manage.PahlaviForm
	if err := decodeJSON(w, r, &f); err != nil {
		http.Error(w, "invalid Pahlavi form", http.StatusBadRequest)
		return
	}
	out, err := manage.CreatePahlavi(r.Context(), f)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, out)
}

var pahlaviCore = releaseCore{name: pahlavi.Label, repo: pahlavi.Repository, jobKind: "pahlavi-core", command: pahlavi.UpdateCommand, install: pahlavi.InstallUpdate,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := pahlavi.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
	}}

func (s *server) handlePahlaviUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, pahlaviCore)
}
func (s *server) handlePahlaviCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, pahlaviCore)
}
