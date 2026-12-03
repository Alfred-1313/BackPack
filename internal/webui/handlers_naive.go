package webui

import (
	"context"
	"errors"
	"net/http"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/tunnel/naive"
)

var naiveProxyCore = releaseCore{
	name: "NaiveProxy", repo: "klzgrad/naiveproxy", jobKind: "naive-core", pinnedVersion: naive.ClientVersion,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		if !naive.InstallationSupported() {
			return releaseCoreCheck{}, errors.New("NaiveProxy requires Linux amd64 or arm64")
		}
		version, installed := manage.EngineHelperStatus(ctx, "naive")
		if installed && version == "" {
			version = naive.ClientVersion
		}
		return releaseCoreCheck{Installed: version, Latest: naive.ClientVersion}, nil
	},
	install: func(ctx context.Context, _ string) error {
		return naive.EnsureClient(ctx)
	},
}

func (s *server) handleNaiveUpdateCheck(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, naiveProxyCore)
}

func (s *server) handleNaiveCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, naiveProxyCore)
}
