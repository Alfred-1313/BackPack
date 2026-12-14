package webui

import (
	"context"
	"net/http"

	"github.com/backpack/backpack/internal/gretapcore"
)

var gretapCore = releaseCore{
	name: gretapcore.Label, repo: gretapcore.Repository, jobKind: "gretap-core",
	pinnedVersion: gretapcore.Version, installTimeout: gretapcore.InstallTimeout,
	command: gretapcore.UpdateCommand, install: gretapcore.InstallUpdate,
	check: func(context.Context) (releaseCoreCheck, error) {
		installed, _ := gretapcore.InstalledVersion()
		return releaseCoreCheck{Installed: installed, Latest: gretapcore.Version, Asset: "gretap"}, nil
	},
}

func (s *server) handleGretapUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, gretapCore)
}

func (s *server) handleGretapCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, gretapCore)
}
