package webui

import (
	"context"
	"net/http"

	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/manage"
)

func (s *server) handleCPTunnel(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if !cptunnelcore.Supported() {
			writeJSON(w, []cptunnelcore.Option{})
			return
		}
		writeJSON(w, cptunnelcore.Options())
	case http.MethodPost:
		var f manage.CPTunnelForm
		if err := decodeJSON(w, r, &f); err != nil {
			http.Error(w, "invalid CP-Tunnel form", http.StatusBadRequest)
			return
		}
		out, err := manage.CreateCPTunnel(r.Context(), s.ctx, f)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, out)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

var cpTunnelCore = releaseCore{
	name:    cptunnelcore.Label,
	repo:    cptunnelcore.Repository,
	jobKind: "cptunnel-core",
	command: cptunnelcore.UpdateCommand,
	install: cptunnelcore.InstallUpdate,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := cptunnelcore.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset}, err
	},
}

func (s *server) handleCPTunnelUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, cpTunnelCore)
}

func (s *server) handleCPTunnelCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, cpTunnelCore)
}
