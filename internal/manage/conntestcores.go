package manage

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/easytier"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/gostcore"
	"github.com/backpack/backpack/internal/gostdirect"
	"github.com/backpack/backpack/internal/gretapcore"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/pahlavi"
	"github.com/backpack/backpack/internal/paqetcore"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/singboxcore"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/tunnel/naive"
	"github.com/backpack/backpack/internal/udp2rawcore"
	"github.com/backpack/backpack/internal/udppadder"
	"github.com/backpack/backpack/internal/vortexl2"
	"github.com/backpack/backpack/internal/wattunnelcore"
	"github.com/backpack/backpack/internal/xraycore"
)

// Exchange the installed managed release, including official Xray and sing-box
// versions. Both ends use the selected release instead of a stale helper pin.
func ctCoreID(tr string) string {
	switch {
	case cptunnelMode(tr):
		return "cptunnel"
	case ctunnelMode(tr):
		return "ctunnel"
	case udp2rawMode(tr):
		return "udp2raw"
	case wattunnelMode(tr):
		return "wattunnel"
	case ezTunnelMode(tr):
		return "eztunnel"
	case tr == paqetcore.Transport:
		return "paqet"
	case tr == pahlavi.Transport:
		return "pahlavi"
	case tr == "naive" || tr == "anytls":
		return "sing-box"
	case tr == "xhttp" || tr == "reality":
		return "xray"
	case tr == "udp-padder":
		return "udp-padder"
	case tr == l3.CarrierGRETAP:
		return "gretap"
	case tr == l3.CarrierL2TPv3:
		return "vortexl2"
	case tr == l3.CarrierEasyTier:
		return "easy-mesh"
	case matrix.IsDirectionalMode(tr):
		return "matrix"
	case gostdirect.ModeVersion(tr) != 0:
		return fmt.Sprintf("gost-%d", gostdirect.ModeVersion(tr))
	}
	if _, _, ok := ctEasyTierMode(tr); ok {
		return "easy-mesh"
	}
	if _, _, ok := ctPenguMode(tr); ok {
		return "pengutunnel"
	}
	if _, native, ok := ctBackhaulMode(tr); ok && !native {
		return "backhaul"
	}
	if len(tr) >= len(ctDaggerPrefix) && tr[:len(ctDaggerPrefix)] == ctDaggerPrefix {
		return "dagger-free"
	}
	return ""
}

func ctInstalledTestCore(ctx context.Context, id string) string {
	switch id {
	case "gretap":
		v, _ := gretapcore.InstalledVersion()
		return v
	case "vortexl2":
		v, _ := vortexl2.InstalledVersion()
		return v
	case "cptunnel":
		v, _ := cptunnelcore.InstalledVersion()
		return v
	case "ctunnel":
		v, _ := ctunnelcore.InstalledVersion()
		return v
	case "udp2raw":
		v, _ := udp2rawcore.InstalledVersion()
		return v
	case "wattunnel":
		v, _ := wattunnelcore.InstalledVersion()
		return v
	case "eztunnel":
		v, _ := eztunnelcore.InstalledVersion()
		return v
	case "paqet":
		v, _, err := paqetcore.InstalledVersion()
		if err == nil {
			return v
		}
	case "pahlavi":
		v, _, err := pahlavi.InstalledVersion()
		if err == nil {
			return v
		}
	case "xray":
		v, err := xraycore.InstalledVersion(ctx)
		if err == nil {
			return v
		}
	case "sing-box":
		v, _, err := singboxcore.InstalledVersion(ctx)
		if err == nil {
			return v
		}
	case "udp-padder":
		v, _, err := udppadder.InstalledVersion()
		if err == nil && udppadder.RepositoryInstalled() {
			return v
		}
	case "easy-mesh":
		v, _, err := easytier.InstalledVersion()
		if err == nil && easytier.RepositoryInstalled() {
			return v
		}
	case "matrix":
		v, _, err := matrix.InstalledVersion(ctx)
		if err == nil && matrix.RepositoryInstalled() {
			return v
		}
	case "pengutunnel":
		v, _, err := pengutunnel.InstalledVersion()
		if err == nil && pengutunnel.RepositoryInstalled() {
			return v
		}
	case "backhaul":
		v, _, err := backhaulpremium.InstalledVersion()
		if err == nil && backhaulpremium.RepositoryInstalled() {
			return v
		}
	case "dagger-free":
		v, managed := daggerconnect.InstalledFreeVersion()
		if managed && daggerconnect.FreeStatus() == nil {
			return v
		}
	case "gost-2", "gost-3":
		g := gostcore.V3
		if id == "gost-2" {
			g = gostcore.V2
		}
		v, _, err := g.InstalledVersion(ctx)
		if err == nil && g.RepositoryInstalled() {
			return v
		}
	}
	return ""
}

func ctInstallTestCore(ctx context.Context, id, version string) error {
	step := func(string) {}
	switch id {
	case "cptunnel":
		if version != "" {
			if err := cptunnelcore.InstallUpdate(ctx, version); err != nil {
				return err
			}
			return cptunnelcore.Ensure(ctx)
		}
		return cptunnelcore.Ensure(ctx)
	case "ctunnel":
		if version != "" {
			return ctunnelcore.InstallUpdate(ctx, version)
		}
		return ctunnelcore.Ensure(ctx)
	case "udp2raw":
		if version != "" {
			return udp2rawcore.InstallUpdate(ctx, version)
		}
		return udp2rawcore.Ensure(ctx)
	case "wattunnel":
		if version != "" {
			return wattunnelcore.InstallUpdate(ctx, version)
		}
		return wattunnelcore.Ensure(ctx)
	case "gretap":
		if version == "" {
			version = gretapcore.Version
		}
		if err := gretapcore.InstallUpdate(ctx, version); err != nil {
			return err
		}
		return ensureRoutedKernelModules(ctx, l3.CarrierGRETAP)
	case "vortexl2":
		if version == "" {
			version = vortexl2.Version
		}
		if err := vortexl2.InstallUpdate(ctx, version); err != nil {
			return err
		}
		return ensureRoutedKernelModules(ctx, l3.CarrierL2TPv3)
	case "eztunnel":
		if version != "" {
			return eztunnelcore.InstallUpdate(ctx, version)
		}
		return eztunnelcore.Ensure(ctx)
	case "paqet":
		if version != "" {
			return paqetcore.InstallUpdate(ctx, version)
		}
		return paqetcore.Ensure(ctx)
	case "pahlavi":
		if version != "" {
			return pahlavi.InstallUpdate(ctx, version)
		}
		return pahlavi.Ensure(ctx)
	case "naive":
		return naive.EnsureClient(ctx)
	case "xray":
		if version != "" {
			return xraycore.Install(ctx, version, step)
		}
		if _, err := xraycore.InstalledVersion(ctx); err == nil {
			return nil
		}
		return xraycore.InstallLatest(ctx, step)
	case "sing-box":
		if version == "" {
			if v, _, err := singboxcore.InstalledVersion(ctx); err == nil && v != "" {
				return nil
			}
			release, err := singboxcore.CheckUpdate(ctx)
			if err != nil {
				return err
			}
			version = release.Latest
		}
		return singboxcore.Install(ctx, version, step)
	case "udp-padder":
		if version == "" {
			if udppadder.RepositoryInstalled() {
				return udppadder.EnsureRuntime(ctx)
			}
			release, err := udppadder.CheckUpdate(ctx)
			if err != nil {
				return err
			}
			version = release.Latest
		}
		return udppadder.InstallUpdate(ctx, version)
	case "easy-mesh":
		if version != "" {
			return easytier.InstallUpdate(ctx, version)
		}
		return easytier.Ensure(ctx)
	case "matrix":
		if version != "" {
			return matrix.InstallUpdate(ctx, version)
		}
		return matrix.Ensure(ctx)
	case "pengutunnel":
		if version != "" {
			return pengutunnel.InstallUpdate(ctx, version)
		}
		return pengutunnel.Ensure(ctx)
	case "backhaul":
		if version != "" {
			return backhaulpremium.InstallUpdate(ctx, version)
		}
		return backhaulpremium.Ensure(ctx)
	case "dagger-free":
		// An older coordinator with no version request may use the licensed launcher.
		if version != "" {
			return daggerconnect.InstallUpdate(ctx, version)
		}
		return nil
	case "gost-2", "gost-3":
		g := gostcore.V3
		if id == "gost-2" {
			g = gostcore.V2
		}
		if version == "" {
			if v, _, err := g.InstalledVersion(ctx); err == nil && v != "" {
				return nil
			}
			release, err := g.CheckUpdate(ctx)
			if err != nil {
				return err
			}
			version = release.Latest
		}
		return g.InstallUpdate(ctx, version)
	}
	return nil
}

// Injectable to verify preparation without downloading releases in unit tests.
var connTestInstallCore = ctInstallTestCore

func ctCoreLabel(id string) string {
	switch id {
	case "gretap":
		return "Gretap"
	case "vortexl2":
		return "VortexL2"
	case "cptunnel":
		return "CP-Tunnel"
	case "ctunnel":
		return "C-Tunnel"
	case "udp2raw":
		return "udp2raw"
	case "wattunnel":
		return "WatTunnel"
	case "eztunnel":
		return "EZTunnel"
	case "paqet":
		return "Paqet"
	case "pahlavi":
		return "Pahlavi"
	case "xray":
		return "Xray"
	case "sing-box":
		return "sing-box"
	case "naive":
		return "NaiveProxy"
	case "udp-padder":
		return "UDP Padder"
	case "easy-mesh":
		return "Easy-Mesh v2"
	case "matrix":
		return "Matrix (Tinc)"
	case "pengutunnel":
		return "PenguTunnel"
	case "backhaul":
		return "Backhaul"
	case "dagger-free":
		return "DaggerConnect"
	case "gost-2":
		return "GOST 2"
	case "gost-3", "gost":
		return "GOST 3"
	case "waterwall":
		return "WaterWall"
	case "omnitunnel":
		return "OmniTunnel"
	default:
		return id
	}
}

type ctMissingCoreError struct {
	Core   string
	Reason error
}

func (e *ctMissingCoreError) Error() string {
	if e.Reason == nil {
		return fmt.Sprintf("%s core is not installed (auto-download failed)", e.Core)
	}
	return fmt.Sprintf("%s core is not installed (auto-download failed: %v)", e.Core, e.Reason)
}

func (e *ctMissingCoreError) Unwrap() error { return e.Reason }

func ctIsMissingCoreDetail(detail string) bool {
	return strings.Contains(strings.ToLower(detail), "core is not installed")
}

func ctSetupFailureCode(detail string) string {
	if ctIsMissingCoreDetail(detail) {
		return ctFailureCore
	}
	return ctFailureSetup
}

func ctCoreFailureDetail(side, detail string) string {
	if !ctIsMissingCoreDetail(detail) {
		return detail
	}
	if strings.HasPrefix(detail, "Iran:") || strings.HasPrefix(detail, "Kharej:") || strings.HasPrefix(detail, "Kharej setup:") {
		return detail
	}
	return side + ": " + detail
}

func ctCorePresent(ctx context.Context, id string) bool {
	switch id {
	case "xray", "sing-box", "naive", "gost":
		_, err := connTestHelperBinary(id)
		return err == nil
	}
	return ctInstalledTestCore(ctx, id) != ""
}

// A present helper is kept unless the coordinator explicitly selected a release.
func ctPreparedHelper(ctx context.Context, cores *ctCorePreparation, tool string, versions map[string]string) (string, error) {
	if versions[tool] == "" {
		if binary, err := connTestHelperBinary(tool); err == nil {
			return binary, nil
		}
	}
	switch tool {
	case "xray", "sing-box", "naive":
		if err := cores.prepareCore(ctx, tool, versions); err != nil {
			return "", err
		}
	}
	binary, err := connTestHelperBinary(tool)
	if err != nil {
		return "", &ctMissingCoreError{Core: ctCoreLabel(tool), Reason: err}
	}
	return binary, nil
}

type ctCorePreparation struct {
	mu   sync.Mutex
	jobs map[string]*ctCoreReady
}
type ctCoreReady struct {
	done chan struct{}
	err  error
}

// Shared by all setup lanes in one test. An unavailable core is tried once,
// rather than downloading again for every carrier or consuming setup workers.
func (p *ctCorePreparation) prepare(ctx context.Context, tr string, versions map[string]string) error {
	id := ctCoreID(tr)
	if id == "" {
		return nil
	}
	return p.prepareCore(ctx, id, versions)
}

func (p *ctCorePreparation) prepareCore(ctx context.Context, id string, versions map[string]string) error {
	return p.once(ctx, id, func() error {
		ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
		defer cancel()
		version := versions[id]
		if version != "" && ctInstalledTestCore(ctx, id) == version {
			switch id {
			case "udp-padder":
				return udppadder.EnsureRuntime(ctx)
			case "gretap":
				return ensureRoutedKernelModules(ctx, l3.CarrierGRETAP)
			case "vortexl2":
				return ensureRoutedKernelModules(ctx, l3.CarrierL2TPv3)
			}
			return nil
		}
		if err := connTestInstallCore(ctx, id, version); err != nil {
			if !ctCorePresent(ctx, id) {
				return &ctMissingCoreError{Core: ctCoreLabel(id), Reason: err}
			}
			return fmt.Errorf("prepare %s core: %w", id, err)
		}
		return nil
	})
}

func (p *ctCorePreparation) once(ctx context.Context, id string, install func() error) error {
	p.mu.Lock()
	if p.jobs == nil {
		p.jobs = make(map[string]*ctCoreReady)
	}
	job, exists := p.jobs[id]
	if !exists {
		job = &ctCoreReady{done: make(chan struct{})}
		p.jobs[id] = job
	}
	p.mu.Unlock()
	if !exists {
		job.err = install()
		close(job.done)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-job.done:
		return job.err
	}
}
