package webui

import (
	"context"
	"net/http"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/udp2rawcore"
)

func (s *server) handleUDP2Raw(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if !udp2rawcore.Supported() {
			writeJSON(w, []udp2rawcore.Option{})
			return
		}
		writeJSON(w, udp2rawcore.Options())
	case http.MethodPost:
		var f manage.UDP2RawForm
		if err := decodeJSON(w, r, &f); err != nil {
			http.Error(w, "invalid udp2raw form", http.StatusBadRequest)
			return
		}
		out, err := manage.CreateUDP2Raw(r.Context(), s.ctx, f)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, out)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

var udp2rawCore = releaseCore{name: udp2rawcore.Label, repo: udp2rawcore.Repository, jobKind: "udp2raw-core",
	command: udp2rawcore.UpdateCommand, install: udp2rawcore.InstallUpdate,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := udp2rawcore.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset}, err
	},
}

func (s *server) handleUDP2RawUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, udp2rawCore)
}

func (s *server) handleUDP2RawCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, udp2rawCore)
}
