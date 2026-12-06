package webui

import (
	"context"
	"net/http"

	"github.com/backpack/backpack/internal/vortexl2"
)

var vortexL2Core = releaseCore{
	name: vortexl2.Label, repo: vortexl2.Repository, jobKind: "vortexl2-core",
	pinnedVersion: vortexl2.Version, installTimeout: vortexl2.InstallTimeout,
	command: vortexl2.UpdateCommand, install: vortexl2.InstallUpdate,
	check: func(context.Context) (releaseCoreCheck, error) {
		installed, _ := vortexl2.InstalledVersion()
		return releaseCoreCheck{Installed: installed, Latest: vortexl2.Version, Asset: "vortexl2/tunnel.py"}, nil
	},
}

func (s *server) handleVortexL2Update(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, vortexL2Core)
}

func (s *server) handleVortexL2Core(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, vortexL2Core)
}
