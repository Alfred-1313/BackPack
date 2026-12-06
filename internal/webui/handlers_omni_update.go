package webui

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/backpack/backpack/internal/assetfetch"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/control"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/easytier"
	"github.com/backpack/backpack/internal/gostcore"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/omni"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/singboxcore"
	"github.com/backpack/backpack/internal/udppadder"
)

type releaseCoreCheck struct {
	Installed           string   `json:"installed"`
	Latest              string   `json:"latest"`
	Asset               string   `json:"asset"`
	NeedsInstall        bool     `json:"needsInstall,omitempty"`
	Command             string   `json:"command,omitempty"`
	Versions            []string `json:"versions,omitempty"`
	VersionsUnavailable bool     `json:"versionsUnavailable,omitempty"`
}

type releaseCore struct {
	name             string
	repo             string
	jobKind          string
	check            func(context.Context) (releaseCoreCheck, error)
	command          func(string) string
	pinnedVersion    string
	install          func(context.Context, string) error
	installWithSteps func(context.Context, string, func(string)) error
	installTimeout   time.Duration
}

var omniCore = releaseCore{
	name: "OmniTunnel", repo: "Alfred-1313/OmniTunnel", jobKind: "omni-core",
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := omni.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset}, err
	},
	command: omni.UpdateCommand,
	install: omni.InstallUpdate,
}

var daggerCore = releaseCore{
	name: "DaggerConnect", repo: "Alfred-1313/DaggerConnect", jobKind: "dagger-core",
	installTimeout: 5 * time.Minute,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := daggerconnect.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
	},
	command: daggerconnect.UpdateCommand,
	install: daggerconnect.InstallUpdate,
}

func (s *server) handleOmniUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, omniCore)
}

func (s *server) handleOmniCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, omniCore)
}

func (s *server) handleDaggerUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, daggerCore)
}

func (s *server) handleDaggerCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, daggerCore)
}

var backhaulCore = releaseCore{
	name: "Backhaul", repo: backhaulpremium.Repository, jobKind: "backhaul-core",
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := backhaulpremium.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
	},
	command: backhaulpremium.UpdateCommand,
	install: backhaulpremium.InstallUpdate,
}

func (s *server) handleBackhaulUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, backhaulCore)
}

func (s *server) handleBackhaulCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, backhaulCore)
}

var penguCore = releaseCore{
	name: pengutunnel.Label, repo: pengutunnel.Repository, jobKind: "pengu-core",
	installTimeout: 3 * time.Minute,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := pengutunnel.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
	},
	command: pengutunnel.UpdateCommand,
	install: pengutunnel.InstallUpdate,
}

func (s *server) handlePenguUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, penguCore)
}

func (s *server) handlePenguCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, penguCore)
}

var udpPadderCore = releaseCore{
	name: udppadder.Label, repo: udppadder.Repository, jobKind: "udp-padder-core",
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := udppadder.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
	},
	command: udppadder.UpdateCommand,
	install: udppadder.InstallUpdate,
}

func (s *server) handleUDPPadderUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, udpPadderCore)
}

func (s *server) handleUDPPadderCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, udpPadderCore)
}

var easyMeshCore = releaseCore{
	name: easytier.Label, repo: easytier.Repository, jobKind: "easy-mesh-core",
	installTimeout: 3 * time.Minute,
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := easytier.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
	},
	command: easytier.UpdateCommand,
	install: easytier.InstallUpdate,
}

func (s *server) handleEasyMeshUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, easyMeshCore)
}

func (s *server) handleEasyMeshCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, easyMeshCore)
}

var matrixCore = releaseCore{
	name: matrix.Label, repo: matrix.Repository, jobKind: "matrix-core",
	check: func(ctx context.Context) (releaseCoreCheck, error) {
		c, err := matrix.CheckUpdate(ctx)
		return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
	},
	command: matrix.UpdateCommand,
	install: matrix.InstallUpdate,
}

func (s *server) handleMatrixUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, matrixCore)
}

func (s *server) handleMatrixCore(w http.ResponseWriter, r *http.Request) {
	s.serveReleaseCore(w, r, matrixCore)
}

func (s *server) registerGostCore(mux *http.ServeMux, engine gostcore.Engine) {
	core := releaseCore{
		name: engine.Label(), repo: engine.Repository(), jobKind: engine.ID() + "-core",
		installTimeout: 3 * time.Minute,
		check: func(ctx context.Context) (releaseCoreCheck, error) {
			c, err := engine.CheckUpdate(ctx)
			return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
		},
		command: engine.UpdateCommand,
		install: engine.InstallUpdate,
	}
	base := "/api/" + engine.ID()
	mux.HandleFunc(base+"/update", s.requireAdmin(func(w http.ResponseWriter, r *http.Request) {
		serveReleaseCoreCheck(w, r, core)
	}))
	mux.HandleFunc(base+"/core", s.requireAdmin(func(w http.ResponseWriter, r *http.Request) {
		s.serveReleaseCore(w, r, core)
	}))
}

func (s *server) handleSingBoxUpdate(w http.ResponseWriter, r *http.Request) {
	serveReleaseCoreCheck(w, r, releaseCore{
		check: func(ctx context.Context) (releaseCoreCheck, error) {
			c, err := singboxcore.CheckUpdate(ctx)
			return releaseCoreCheck{Installed: c.Installed, Latest: c.Latest, Asset: c.Asset, NeedsInstall: c.NeedsInstall}, err
		},
		command: singboxcore.UpdateCommand,
	})
}

func serveReleaseCoreCheck(w http.ResponseWriter, r *http.Request, core releaseCore) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	check, err := core.check(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if core.command != nil && check.Installed == check.Latest && !check.NeedsInstall {
		check.Command = core.command(check.Latest)
	}
	if core.pinnedVersion == "" {
		check.Versions, err = core.availableVersions(ctx, check)
		check.VersionsUnavailable = err != nil
	}
	writeJSON(w, check)
}

func (core releaseCore) writeJob(w http.ResponseWriter, job control.Job) {
	command := ""
	if core.command != nil && job.State == control.Succeeded {
		command = core.command(job.Target)
	}
	writeCoreJob(w, job, command)
}

func (s *server) serveReleaseCore(w http.ResponseWriter, r *http.Request, core releaseCore) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		id := r.URL.Query().Get("id")
		if id == "" {
			job, ok := s.jobs.Latest(core.jobKind)
			if ok && job.State == control.Running {
				core.writeJob(w, job)
			} else {
				writeJSON(w, nil)
			}
			return
		}
		job, ok := s.jobs.Get(id)
		if !ok || job.Kind != core.jobKind {
			http.Error(w, core.name+" update status expired", http.StatusNotFound)
			return
		}
		core.writeJob(w, job)
	case http.MethodPost:
		var req struct {
			Version string `json:"version"`
		}
		if err := decodeJSON(w, r, &req); err != nil || !core.allowsVersion(req.Version) {
			http.Error(w, "invalid "+core.name+" release tag", http.StatusBadRequest)
			return
		}
		job, err := s.jobs.StartGrouped(s.jobCtx(), core.jobKind, req.Version, coreInstallGroup, func(ctx context.Context, p *control.Progress) (any, error) {
			timeout := core.installTimeout
			if timeout == 0 {
				timeout = 2 * time.Minute
			}
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			ctx = assetfetch.WithProgress(ctx, p.Download)
			p.Step("Preparing %s %s from %s", core.name, req.Version, core.repo)
			if core.installWithSteps != nil {
				return nil, core.installWithSteps(ctx, req.Version, func(step string) { p.Step("%s", step) })
			}
			return nil, core.install(ctx, req.Version)
		})
		var busy control.ErrBusy
		if errors.As(err, &busy) {
			http.Error(w, core.name+" "+busy.Running.Target+" is already being installed", http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		core.writeJob(w, job)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (core releaseCore) allowsVersion(tag string) bool {
	if core.command != nil {
		return core.command(tag) != ""
	}
	return tag != "" && tag == core.pinnedVersion
}
