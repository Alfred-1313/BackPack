package manage

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/easytier"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/gostcore"
	"github.com/backpack/backpack/internal/gretapcore"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/omni"
	"github.com/backpack/backpack/internal/pahlavi"
	"github.com/backpack/backpack/internal/paqetcore"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/singboxcore"
	"github.com/backpack/backpack/internal/udp2rawcore"
	"github.com/backpack/backpack/internal/udppadder"
	"github.com/backpack/backpack/internal/vortexl2"
	"github.com/backpack/backpack/internal/waterwall"
	"github.com/backpack/backpack/internal/wattunnelcore"
	"github.com/backpack/backpack/internal/xraycore"
)

// EngineCheck is the installed core inventory shared by CLI and web diagnostics.
type EngineCheck struct {
	Group, Name, Level, Detail, Version, GitHubRepository string
}

func (check EngineCheck) Installed() bool {
	return check.Level == "ok" || (check.Level == "warn" && check.Version != "")
}

func CoreAvailability(ctx context.Context) map[string]bool {
	cores := make(map[string]bool)
	for _, check := range EngineChecks(ctx) {
		cores[check.Name] = check.Installed()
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
	if water.Installed() && !waterwall.Protocol17Installed() {
		water.Detail += ". Protocol 17 helper not installed."
	}
	checks = append(checks, water)
	dagger := EngineCheck{Group: group, Name: "DaggerConnect", Level: "fail", Detail: "DaggerConnect core not installed", GitHubRepository: daggerconnect.Repository}
	if version, managed := daggerconnect.InstalledFreeVersion(); version != "" {
		dagger.Level, dagger.Version, dagger.Detail = "ok", version, "Verified supplied Free core · 30 Mbit/s"
		if managed {
			dagger.Detail = "Verified core from " + daggerconnect.Repository
		}
	} else if err := daggerconnect.LauncherStatus(); err == nil {
		dagger.Level, dagger.Version, dagger.Detail = "ok", daggerconnect.CoreVersion,
			"Configured core version. Launcher "+daggerconnect.LauncherVersion+" from "+daggerconnect.Repository+" verified."
	} else if !os.IsNotExist(err) {
		dagger.Detail += ". " + err.Error()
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
	ct := EngineCheck{Group: group, Name: ctunnelcore.Label, Level: "fail", Detail: "C-Tunnel core not installed", GitHubRepository: ctunnelcore.Repository}
	if version, err := ctunnelcore.InstalledVersion(); err == nil {
		ct.Level, ct.Version, ct.Detail = "ok", version, "Installed from "+ctunnelcore.Repository
	} else if !errors.Is(err, os.ErrNotExist) {
		ct.Detail = err.Error()
	}
	checks = append(checks, ct)
	cp := EngineCheck{Group: group, Name: cptunnelcore.Label, Level: "fail", Detail: "CP-Tunnel core not installed", GitHubRepository: cptunnelcore.Repository}
	if version, err := cptunnelcore.InstalledVersion(); err == nil {
		cp.Level, cp.Version, cp.Detail = "ok", version, "Installed from "+cptunnelcore.Repository
	} else if !errors.Is(err, os.ErrNotExist) {
		cp.Detail = err.Error()
	}
	checks = append(checks, cp)
	wt := EngineCheck{Group: group, Name: wattunnelcore.Label, Level: "fail", Detail: "WatTunnel core not installed", GitHubRepository: wattunnelcore.Repository}
	if version, err := wattunnelcore.InstalledVersion(); err == nil {
		wt.Level, wt.Version, wt.Detail = "ok", version, "Installed from "+wattunnelcore.Repository
	} else if !errors.Is(err, os.ErrNotExist) {
		wt.Detail = err.Error()
	}
	ez := EngineCheck{Group: group, Name: eztunnelcore.Label, Level: "fail", Detail: "EZTunnel core not installed", GitHubRepository: eztunnelcore.Repository}
	if version, err := eztunnelcore.InstalledVersion(); err == nil {
		ez.Level, ez.Version, ez.Detail = "ok", version, "Installed from "+eztunnelcore.Repository
	} else if !errors.Is(err, os.ErrNotExist) {
		ez.Detail = err.Error()
	}
	raw := EngineCheck{Group: group, Name: udp2rawcore.Label, Level: "fail", Detail: "udp2raw core not installed", GitHubRepository: udp2rawcore.Repository}
	if version, err := udp2rawcore.InstalledVersion(); err == nil {
		raw.Level, raw.Version, raw.Detail = "ok", version, "Installed from "+udp2rawcore.Repository
	}
	vortex := EngineCheck{Group: group, Name: vortexl2.Label, Level: "fail", Detail: "VortexL2 core not installed", GitHubRepository: vortexl2.Repository}
	if version, err := vortexl2.InstalledVersion(); err == nil {
		vortex.Level, vortex.Version, vortex.Detail = "ok", version, "Verified source from "+vortexl2.Repository
	} else if !errors.Is(err, os.ErrNotExist) {
		vortex.Detail = err.Error()
	}
	gretap := EngineCheck{Group: group, Name: gretapcore.Label, Level: "fail", Detail: "Gretap core not installed", GitHubRepository: gretapcore.Repository}
	if version, err := gretapcore.InstalledVersion(); err == nil {
		gretap.Level, gretap.Version, gretap.Detail = "ok", version, "Verified source from "+gretapcore.Repository
	} else if !errors.Is(err, os.ErrNotExist) {
		gretap.Detail = err.Error()
	}
	checks = append(checks, wt, raw, ez, vortex, gretap)
	padding := EngineCheck{Group: group, Name: udppadder.Label, Level: "fail", Detail: "Verified UDP Padder binaries missing", GitHubRepository: udppadder.Repository}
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

	probes := []struct {
		name, missing string
		read          func(context.Context) (string, string, error)
	}{
		{matrix.Label, "Not installed", matrix.InstalledVersion},
		{singboxcore.Label, "Not installed", singboxcore.InstalledVersion},
		{gostcore.V3.Label(), "Not installed", gostcore.V3.InstalledVersion},
		{gostcore.V2.Label(), "Not installed", gostcore.V2.InstalledVersion},
		{"Xray", "Configured helper not installed", executableCoreProbe("xray")},
		{"NaiveProxy", "Configured helper not installed", executableCoreProbe("naive")},
	}
	items := make([]EngineCheck, len(probes))
	var pending sync.WaitGroup
	for i, probe := range probes {
		pending.Go(func() {
			ctx, cancel := context.WithTimeout(parent, 2*time.Second)
			defer cancel()
			item := EngineCheck{Group: group, Name: probe.name, Level: "fail", Detail: probe.missing}
			version, detail, err := probe.read(ctx)
			if err == nil {
				item.Level, item.Version, item.Detail = "ok", version, detail
				if probe.name == "Xray" && version != "" {
					item.Detail, item.GitHubRepository = "Installed from", xraycore.Repository
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				item.Detail = err.Error()
			}
			items[i] = item
		})
	}
	pending.Wait()
	return append(checks, items...)
}

func executableCoreProbe(tool string) func(context.Context) (string, string, error) {
	return func(ctx context.Context) (string, string, error) {
		version, installed := EngineHelperStatus(ctx, tool)
		if !installed {
			return "", "", os.ErrNotExist
		}
		if version == "" {
			return "", "Installed. Version unavailable", nil
		}
		return version, "Installed", nil
	}
}
