package manage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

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
	"github.com/backpack/backpack/internal/tunnel/naive"
	"github.com/backpack/backpack/internal/udp2rawcore"
	"github.com/backpack/backpack/internal/udppadder"
	"github.com/backpack/backpack/internal/vortexl2"
	"github.com/backpack/backpack/internal/waterwall"
	"github.com/backpack/backpack/internal/wattunnelcore"
	"github.com/backpack/backpack/internal/xraycore"
)

type coreUpdater struct {
	id, name  string
	supported func() bool
	update    func(context.Context, func(string)) error
}

// Keep BackPack last so its automatic restarts can pick up the new cores.
var coreUpdaters = []coreUpdater{
	{"backhaul", "Backhaul", backhaulpremium.ForkUpdatesSupported, latestCoreUpdate(backhaulpremium.CheckUpdate, func(r backhaulpremium.UpdateCheck) string { return r.Latest }, backhaulpremium.InstallUpdate)},
	{"waterwall", waterwall.Label, waterwall.UpdatesSupported, waterwall.InstallLatest},
	{"daggerconnect", "DaggerConnect", daggerconnect.ForkUpdatesSupported, latestCoreUpdate(daggerconnect.CheckUpdate, func(r daggerconnect.UpdateCheck) string { return r.Latest }, daggerconnect.InstallUpdate)},
	{"pengutunnel", pengutunnel.Label, pengutunnel.ForkUpdatesSupported, latestCoreUpdate(pengutunnel.CheckUpdate, func(r pengutunnel.UpdateCheck) string { return r.Latest }, pengutunnel.InstallUpdate)},
	{"pahlavi", pahlavi.Label, pahlavi.UpdatesSupported, latestCoreUpdate(pahlavi.CheckUpdate, func(r pahlavi.UpdateCheck) string { return r.Latest }, pahlavi.InstallUpdate)},
	{"paqet", paqetcore.Label, paqetcore.UpdatesSupported, latestCoreUpdate(paqetcore.CheckUpdate, func(r paqetcore.UpdateCheck) string { return r.Latest }, paqetcore.InstallUpdate)},
	{"udp-padder", udppadder.Label, udppadder.UpdatesSupported, latestCoreUpdate(udppadder.CheckUpdate, func(r udppadder.UpdateCheck) string { return r.Latest }, udppadder.InstallUpdate)},
	{"omni", "OmniTunnel", omni.ForkUpdatesSupported, latestCoreUpdate(omni.CheckUpdate, func(r omni.UpdateCheck) string { return r.Latest }, omni.InstallUpdate)},
	{"gost-3", gostcore.V3.Label(), gostcore.UpdatesSupported, latestCoreUpdate(gostcore.V3.CheckUpdate, func(r gostcore.UpdateCheck) string { return r.Latest }, gostcore.V3.InstallUpdate)},
	{"gost-2", gostcore.V2.Label(), gostcore.UpdatesSupported, latestCoreUpdate(gostcore.V2.CheckUpdate, func(r gostcore.UpdateCheck) string { return r.Latest }, gostcore.V2.InstallUpdate)},
	{"xray", "Xray", xraycore.UpdatesSupported, xraycore.InstallLatest},
	{"sing-box", singboxcore.Label, singboxcore.UpdatesSupported, updateLatestSingBox},
	{"naive", "NaiveProxy", naive.InstallationSupported, naive.InstallLatest},
	{"matrix", matrix.Label, matrix.UpdatesSupported, latestCoreUpdate(matrix.CheckUpdate, func(r matrix.UpdateCheck) string { return r.Latest }, matrix.InstallUpdate)},
	{"easy-mesh", easytier.Label, easytier.UpdatesSupported, latestCoreUpdate(easytier.CheckUpdate, func(r easytier.UpdateCheck) string { return r.Latest }, easytier.InstallUpdate)},
	{"ctunnel", ctunnelcore.Label, ctunnelcore.Supported, latestCoreUpdate(ctunnelcore.CheckUpdate, func(r ctunnelcore.Release) string { return r.Latest }, ctunnelcore.InstallUpdate)},
	{"cptunnel", cptunnelcore.Label, cptunnelcore.Supported, latestCoreUpdate(cptunnelcore.CheckUpdate, func(r cptunnelcore.Release) string { return r.Latest }, cptunnelcore.InstallUpdate)},
	{"wattunnel", wattunnelcore.Label, wattunnelcore.Supported, latestCoreUpdate(wattunnelcore.CheckUpdate, func(r wattunnelcore.Release) string { return r.Latest }, wattunnelcore.InstallUpdate)},
	{"udp2raw", udp2rawcore.Label, udp2rawcore.Supported, latestCoreUpdate(udp2rawcore.CheckUpdate, func(r udp2rawcore.Release) string { return r.Latest }, udp2rawcore.InstallUpdate)},
	{"eztunnel", eztunnelcore.Label, eztunnelcore.Supported, latestCoreUpdate(eztunnelcore.CheckUpdate, func(r eztunnelcore.Release) string { return r.Latest }, eztunnelcore.InstallUpdate)},
	{"vortexl2", vortexl2.Label, vortexl2.Supported, func(ctx context.Context, log func(string)) error {
		log("Verified release " + vortexl2.Version)
		return vortexl2.InstallUpdate(ctx, vortexl2.Version)
	}},
	{"gretap", gretapcore.Label, gretapcore.Supported, func(ctx context.Context, log func(string)) error {
		log("Verified release " + gretapcore.Version)
		return gretapcore.InstallUpdate(ctx, gretapcore.Version)
	}},
	{"backpack", "BackPack", nil, func(_ context.Context, log func(string)) error {
		_, err := ApplyUpdate(log)
		return err
	}},
}

type CoreUpdateCommand struct {
	ID, Name string
}

func CoreUpdateCommands() []CoreUpdateCommand {
	commands := make([]CoreUpdateCommand, 0, len(coreUpdaters))
	for _, core := range coreUpdaters {
		commands = append(commands, CoreUpdateCommand{ID: core.id, Name: core.name})
	}
	return commands
}

func latestCoreUpdate[T any](check func(context.Context) (T, error), tag func(T) string,
	install func(context.Context, string) error) func(context.Context, func(string)) error {
	return func(ctx context.Context, log func(string)) error {
		release, err := check(ctx)
		if err != nil {
			return err
		}
		version := tag(release)
		log("Latest stable release " + version)
		return install(ctx, version)
	}
}

func updateLatestSingBox(ctx context.Context, log func(string)) error {
	release, err := singboxcore.CheckUpdate(ctx)
	if err != nil {
		return err
	}
	return singboxcore.Install(ctx, release.Latest, log)
}

func UpdateCores(ctx context.Context, target string, log func(string)) error {
	if os.Geteuid() != 0 {
		return errors.New("updating cores requires root")
	}
	var installed map[string]bool
	if target == "--all" {
		installed = CoreAvailability(ctx)
	}
	return runCoreUpdates(ctx, target, installed, coreUpdaters, log)
}

func runCoreUpdates(ctx context.Context, target string, installed map[string]bool,
	cores []coreUpdater, log func(string)) error {
	var failures []error
	found := false
	for _, core := range cores {
		if target != "--all" && target != core.id {
			continue
		}
		found = true
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if target == "--all" && !installed[core.name] {
			log(core.name + "  Skipped (not installed)")
			continue
		}
		if core.supported != nil && !core.supported() {
			message := core.name + " updates are unavailable on this platform"
			if target == "--all" {
				log(core.name + "  Skipped (unsupported platform)")
				continue
			}
			return errors.New(message)
		}
		log(core.name + "  Checking for updates")
		work, cancel := context.WithTimeout(ctx, 4*time.Minute)
		err := core.update(work, func(line string) { log("  " + line) })
		cancel()
		if err != nil {
			failure := fmt.Errorf("%s: %w", core.name, err)
			failures = append(failures, failure)
			log(core.name + "  Failed")
			continue
		}
		log(core.name + "  Up to date")
	}
	if !found {
		return fmt.Errorf("unknown core %q", target)
	}
	return errors.Join(failures...)
}
