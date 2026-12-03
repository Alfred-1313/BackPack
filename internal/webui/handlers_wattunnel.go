package webui

import (
	"context"
	"net/http"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

func (s *server) handleWatTunnel(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if !wattunnelcore.Supported() {
			writeJSON(w, []wattunnelcore.Option{})
			return
		}
		writeJSON(w, wattunnelcore.Options())
	case http.MethodPost:
		var f manage.WatTunnelForm
		if err := decodeJSON(w, r, &f); err != nil {
			http.Error(w, "invalid WatTunnel form", http.StatusBadRequest)
			return
		}
		out, err := manage.CreateWatTunnel(r.Context(), s.ctx, f)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, out)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

var watTunnelCore = releaseCore{name: wattunnelcore.Label, repo: wattunnelcore.Repository, jobKind: "wattunnel-core",
	command: wattunnelcore.UpdateCommand, install: wattunnelcore.InstallUpdate,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := wattunnelcore.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset}, err
	},
}

func (s *server) handleWatTunnelUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, watTunnelCore)
}

func (s *server) handleWatTunnelCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, watTunnelCore)
}
