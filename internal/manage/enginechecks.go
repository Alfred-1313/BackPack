package manage

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/easytier"
	"github.com/backpack/backpack/internal/gostcore"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/omni"
	"github.com/backpack/backpack/internal/pahlavi"
	"github.com/backpack/backpack/internal/paqetcore"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/singboxcore"
	"github.com/backpack/backpack/internal/udppadder"
	"github.com/backpack/backpack/internal/waterwall"
	"github.com/backpack/backpack/internal/xraycore"
)

// EngineCheck is the installed core inventory shared by CLI and web diagnostics.
type EngineCheck struct {
	Group, Name, Level, Detail, Version, GitHubRepository string
}

func CoreAvailability(ctx context.Context) map[string]bool {
	cores := make(map[string]bool)
	for _, check := range EngineChecks(ctx) {
		cores[check.Name] = check.Level == "ok" || (check.Level == "warn" && check.Version != "")
	}
	return cores
}

// EngineChecks inspects installed versions without downloading or starting cores.
func EngineChecks(parent context.Context) []EngineCheck {
	const group = "Tunnel engines"
	checks := []EngineCheck{
		{Group: group, Name: "BackPack", Level: "ok", Version: app.Version, Detail: "BackPack runtime and web panel"},
	}
	backhaul := EngineCheck{Group: group, Name: "Backhaul", Level: "fail", Detail: "Verified Backhaul core missing"}
	if version, source, err := backhaulpremium.InstalledVersion(); err == nil {
		backhaul.Level, backhaul.Version, backhaul.Detail = "ok", version, source
	} else {
		backhaul.Detail = err.Error()
	}
	checks = append(checks, backhaul)
	water := EngineCheck{Group: group, Name: waterwall.Label, Level: "fail", Detail: "WaterWall core not installed"}
	version, managed := waterwall.InstalledVersionSource(true)
	if version == "" {
		version, managed = waterwall.InstalledVersionSource(false)
	}
	if version != "" {
		water.Level, water.Version, water.Detail = "ok", version, "Verified local core"
		if managed {
			water.Detail = "Installed from " + waterwall.Repository
		}
	}
	if waterwall.Protocol17Installed() {
		if water.Level == "fail" {
			water.Level = "warn"
		}
	} else if water.Level == "ok" {
		water.Level = "warn"
		water.Detail += ". Protocol 17 helper not installed."
	}
	checks = append(checks, water)
	dagger := EngineCheck{Group: group, Name: "DaggerConnect", Level: "ok",
		Version: daggerconnect.CoreVersion,
		Detail:  "Configured core version. Official launcher " + daggerconnect.LauncherVersion + " verified."}
	if version, managed := daggerconnect.InstalledFreeVersion(); version != "" {
		dagger.Version, dagger.Detail = version, "Verified supplied Free core Â· 30 Mbit/s"
		if managed {
			dagger.Detail = "Verified Free core from Alfred-1313/DaggerConnect"
		}
	} else if err := daggerconnect.LauncherStatus(); err != nil {
		dagger.Level, dagger.Version, dagger.Detail = "fail", "", "Official launcher missing or unusable"
		if !os.IsNotExist(err) {
			dagger.Detail += ". " + err.Error()
		}
	}
	checks = append(checks, dagger)
	pengu := EngineCheck{Group: group, Name: pengutunnel.Label, Level: "fail", Detail: "Verified PenguTunnel core missing"}
	if version, source, err := pengutunnel.InstalledVersion(); err == nil {
		pengu.Level, pengu.Version, pengu.Detail = "ok", version, source
	} else if !os.IsNotExist(err) {
		pengu.Detail = err.Error()
	}
	checks = append(checks, pengu)
	pah := EngineCheck{Group: group, Name: pahlavi.Label, Level: "fail", Detail: "Pahlavi core not installed", GitHubRepository: pahlavi.Repository}
	if version, source, err := pahlavi.InstalledVersion(); err == nil {
		pah.Level, pah.Version, pah.Detail = "ok", version, source
	}
	checks = append(checks, pah)
	pq := EngineCheck{Group: group, Name: paqetcore.Label, Level: "fail", Detail: "Paqet core not installed", GitHubRepository: paqetcore.Repository}
	if version, source, err := paqetcore.InstalledVersion(); err == nil {
		pq.Level, pq.Version, pq.Detail = "ok", version, source
	}
	checks = append(checks, pq)
	padding := EngineCheck{Group: group, Name: udppadder.Label, Level: "fail", Detail: "Verified UDP Padder binaries missing"}
	if version, source, err := udppadder.InstalledVersion(); err == nil {
		padding.Level, padding.Version, padding.Detail = "ok", version, source
	} else if !errors.Is(err, os.ErrNotExist) {
		padding.Detail = err.Error()
	}
	checks = append(checks, padding)
	omniRow := EngineCheck{Group: group, Name: "OmniTunnel", Level: "fail", Detail: "Not installed"}
	if version, source := omni.InstalledVersion(); version != "" {
		omniRow.Level, omniRow.Version, omniRow.Detail = "ok", version, source
	}
	checks = append(checks, omniRow)
	easy := EngineCheck{Group: group, Name: easytier.Label, Level: "fail", Detail: "EasyTier core not installed"}
	if version, source, err := easytier.InstalledVersion(); err == nil {
		easy.Level, easy.Version, easy.Detail = "ok", version, source
	} else if !errors.Is(err, os.ErrNotExist) {
		easy.Detail = err.Error()
	}
	checks = append(checks, easy)

	helpers := []struct {
		name string
		tool string
	}{
		{"Xray", "xray"},
		{"NaiveProxy", "naive"},
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	tinc := EngineCheck{Group: group, Name: matrix.Label, Level: "fail", Detail: "Not installed"}
	if version, source, err := matrix.InstalledVersion(ctx); err == nil {
		tinc.Level, tinc.Version, tinc.Detail = "ok", version, source
	} else {
		tinc.Detail = err.Error()
	}
	checks = append(checks, tinc)
	sing := EngineCheck{Group: group, Name: singboxcore.Label, Level: "fail", Detail: "Not installed"}
	if version, source, err := singboxcore.InstalledVersion(ctx); err == nil && version != "" {
		sing.Level, sing.Version, sing.Detail = "ok", version, source
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		sing.Detail = err.Error()
	}
	checks = append(checks, sing)
	for _, engine := range []gostcore.Engine{gostcore.V3, gostcore.V2} {
		row := EngineCheck{Group: group, Name: engine.Label(), Level: "fail", Detail: "Not installed"}
		if version, source, err := engine.InstalledVersion(ctx); err == nil {
			row.Level, row.Version, row.Detail = "ok", version, source
		} else if !errors.Is(err, os.ErrNotExist) {
			row.Detail = err.Error()
		}
		checks = append(checks, row)
	}
	items := make([]EngineCheck, len(helpers))
	var pending sync.WaitGroup
	for i, helper := range helpers {
		pending.Go(func() {
			item := EngineCheck{Group: group, Name: helper.name, Level: "fail", Detail: "Configured helper not installed"}
			if version, installed := EngineHelperStatus(ctx, helper.tool); installed {
				item.Level, item.Version, item.Detail = "ok", version, "Installed"
				if version == "" {
					item.Detail = "Installed. Version unavailable"
				} else if helper.tool == "xray" {
					item.Detail = "Installed from"
					item.GitHubRepository = xraycore.Repository
				}
			}
			items[i] = item
		})
	}
	pending.Wait()
	return append(checks, items...)
}
