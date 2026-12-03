package webui

import (
	"context"
	"net/http"

	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/manage"
)

func (s *server) handleEZTunnel(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if !eztunnelcore.Supported() {
			writeJSON(w, []eztunnelcore.Option{})
			return
		}
		writeJSON(w, eztunnelcore.Options())
	case http.MethodPost:
		var f manage.EZTunnelForm
		if err := decodeJSON(w, r, &f); err != nil {
			http.Error(w, "invalid EZTunnel form", http.StatusBadRequest)
			return
		}
		out, err := manage.CreateEZTunnel(r.Context(), s.ctx, f)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, out)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

var ezTunnelCore = releaseCore{name: eztunnelcore.Label, repo: eztunnelcore.Repository, jobKind: "eztunnel-core",
	command: eztunnelcore.UpdateCommand, install: eztunnelcore.InstallUpdate, installTimeout: eztunnelcore.InstallTimeout,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := eztunnelcore.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset}, err
	},
}

func (s *server) handleEZTunnelUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, ezTunnelCore)
}

func (s *server) handleEZTunnelCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, ezTunnelCore)
}
