package webui

import (
	"context"
	"net/http"
	"time"

	"github.com/backpack/backpack/internal/waterwall"
)

var waterWallCore = releaseCore{
	name: "WaterWall", repo: waterwall.Repository, jobKind: "waterwall-core",
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := waterwall.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
	},
	command: waterwall.UpdateCommand,
	installWithSteps: func(ctx context.Context, tag string, step func(string)) error {
		_, err := waterwall.InstallUpdate(ctx, tag, true, step)
		return err
	},
	installTimeout: 5 * time.Minute,
}

func (s *server) handleWaterWallUpdateCheck(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, waterWallCore)
}

func (s *server) handleWaterWallCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, waterWallCore)
}
