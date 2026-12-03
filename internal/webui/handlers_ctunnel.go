package webui

import (
	"context"
	"net/http"

	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/manage"
)

func (s *server) handleCTunnel(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if !ctunnelcore.Supported() {
			writeJSON(w, []ctunnelcore.Option{})
			return
		}
		writeJSON(w, ctunnelcore.Options())
	case http.MethodPost:
		var f manage.CTunnelForm
		if err := decodeJSON(w, r, &f); err != nil {
			http.Error(w, "invalid C-Tunnel form", http.StatusBadRequest)
			return
		}
		out, err := manage.CreateCTunnel(r.Context(), s.ctx, f)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, out)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

var cTunnelCore = releaseCore{name: ctunnelcore.Label, repo: ctunnelcore.Repository, jobKind: "ctunnel-core",
	command: ctunnelcore.UpdateCommand, install: ctunnelcore.InstallUpdate,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := ctunnelcore.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset}, err
	},
}

func (s *server) handleCTunnelUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, cTunnelCore)
}

func (s *server) handleCTunnelCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, cTunnelCore)
}
