package webui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/pengutunnel"
)

type rebuildRequest struct {
	Name     string
	Revision string
	Kind     string
	Form     json.RawMessage
}

type rebuildResponse struct {
	Active bool                  `json:"active"`
	Saved  bool                  `json:"saved,omitempty"`
	Setup  *manage.SetupLinkInfo `json:"setup,omitempty"`
}

// A local restart and managed-peer update can outlast the panel's default
// write deadline. Leave time to report which ends were updated.
func allowTunnelEditResponse(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(90 * time.Second))
}

func (s *server) handleTunnelRebuild(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		info, err := manage.ReadRebuild(r.URL.Query().Get("name"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, info)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req rebuildRequest
	var destination struct{ Name string }
	if decodeJSON(w, r, &req) != nil || json.Unmarshal(req.Form, &destination) != nil ||
		req.Name == "" || req.Name != strings.TrimSpace(destination.Name) {
		http.Error(w, "invalid replacement form", http.StatusBadRequest)
		return
	}
	plan, err := manage.PrepareRebuild(req.Name, req.Revision)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	allowTunnelEditResponse(w)
	out, err := s.rebuildDestination(r, req, plan)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, out)
}

func rebuildForm[F any](raw json.RawMessage, save func(F) (manage.SetupLinkInfo, error)) (manage.SetupLinkInfo, error) {
	var form F
	if err := json.Unmarshal(raw, &form); err != nil {
		return manage.SetupLinkInfo{}, errors.New("invalid settings for the selected transport")
	}
	return save(form)
}

func (s *server) rebuildDestination(r *http.Request, req rebuildRequest, plan manage.RebuildPlan) (rebuildResponse, error) {
	lifetime := plan.WithPeerJoin(s.ctx, req.Kind == "routed")
	ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
	defer cancel()
	host := panelHost(r)
	commit := func(create func() (manage.SetupLinkInfo, error)) (manage.SetupLinkInfo, error) {
		var info manage.SetupLinkInfo
		err := plan.Apply(func() error {
			setup, err := create()
			if err == nil {
				info, err = plan.SetupCommand(setup)
			}
			return err
		})
		return info, err
	}

	var setup manage.SetupLinkInfo
	var err error
	switch req.Kind {
	case "reverse":
		setup, err = rebuildForm(req.Form, func(f manage.NewTunnel) (manage.SetupLinkInfo, error) {
			f.Role, f.Host, f.CheckControlPort = "server", host, true
			return commit(func() (manage.SetupLinkInfo, error) {
				if _, _, err := manage.CreateTunnel(f); err != nil {
					return manage.SetupLinkInfo{}, err
				}
				return manage.SetupLinkFor(req.Name, host)
			})
		})
	case "direct":
		setup, err = rebuildForm(req.Form, func(f manage.NewDirectTunnel) (manage.SetupLinkInfo, error) {
			f.Side = "iran"
			return commit(func() (manage.SetupLinkInfo, error) {
				if _, _, err := manage.CreateDirectTunnel(f); err != nil {
					return manage.SetupLinkInfo{}, err
				}
				return manage.SetupLinkFor(req.Name, host)
			})
		})
	case "direct-peer":
		var f manage.NewDirectTunnel
		if err := json.Unmarshal(req.Form, &f); err != nil {
			return rebuildResponse{}, errors.New("invalid settings for the selected transport")
		}
		if saved, peer, err := plan.EditGRE(f, host); saved || err != nil {
			return rebuildResponse{Saved: saved, Setup: peer}, err
		}
		setup, err = manage.StartDirectPeerSetup(lifetime, f)
	case "routed":
		setup, err = rebuildForm(req.Form, func(f manage.RoutedPeerForm) (manage.SetupLinkInfo, error) {
			return manage.StartRoutedPeerSetup(lifetime, f)
		})
	case "matrix":
		setup, err = rebuildForm(req.Form, func(f manage.MatrixForm) (manage.SetupLinkInfo, error) {
			return manage.StartMatrixSetup(ctx, lifetime, f)
		})
	case "dagger":
		setup, err = rebuildForm(req.Form, func(f manage.DaggerForm) (manage.SetupLinkInfo, error) {
			create := func() (manage.SetupLinkInfo, error) {
				out, err := manage.CreateDaggerWithSetup(ctx, lifetime, f)
				return out.Setup, err
			}
			if f.Transport == "tun" && f.KharejIP == "" {
				return create()
			}
			return commit(create)
		})
	case "backhaul":
		setup, err = rebuildForm(req.Form, func(f manage.BackhaulForm) (manage.SetupLinkInfo, error) {
			if f.Mode == "tun-ipx" {
				out, err := manage.StartBackhaulIPX(ctx, lifetime, f)
				return out.Setup, err
			}
			return commit(func() (manage.SetupLinkInfo, error) {
				out, err := manage.CreateBackhaul(ctx, f)
				return out.Setup, err
			})
		})
	case "paqet":
		setup, err = rebuildForm(req.Form, func(f manage.PaqetForm) (manage.SetupLinkInfo, error) {
			out, err := manage.StartPaqet(ctx, lifetime, f)
			return out.Setup, err
		})
	case "pahlavi":
		setup, err = rebuildForm(req.Form, func(f manage.PahlaviForm) (manage.SetupLinkInfo, error) {
			return commit(func() (manage.SetupLinkInfo, error) { out, err := manage.CreatePahlavi(ctx, f); return out.Setup, err })
		})
	case "ctunnel":
		setup, err = rebuildForm(req.Form, func(f manage.CTunnelForm) (manage.SetupLinkInfo, error) {
			if f.Direction == "direct" {
				return manage.CreateCTunnel(ctx, lifetime, f)
			}
			return commit(func() (manage.SetupLinkInfo, error) { return manage.CreateCTunnel(ctx, lifetime, f) })
		})
	case "udp2raw":
		setup, err = rebuildForm(req.Form, func(f manage.UDP2RawForm) (manage.SetupLinkInfo, error) {
			return manage.CreateUDP2Raw(ctx, lifetime, f)
		})
	case "wattunnel":
		setup, err = rebuildForm(req.Form, func(f manage.WatTunnelForm) (manage.SetupLinkInfo, error) {
			if f.Direction == "direct" {
				return manage.CreateWatTunnel(ctx, lifetime, f)
			}
			return commit(func() (manage.SetupLinkInfo, error) { return manage.CreateWatTunnel(ctx, lifetime, f) })
		})
	case "eztunnel":
		setup, err = rebuildForm(req.Form, func(f manage.EZTunnelForm) (manage.SetupLinkInfo, error) {
			if f.Direction == "direct" {
				return manage.CreateEZTunnel(ctx, lifetime, f)
			}
			return commit(func() (manage.SetupLinkInfo, error) { return manage.CreateEZTunnel(ctx, lifetime, f) })
		})
	case "pengu":
		setup, err = rebuildForm(req.Form, func(f manage.PenguForm) (manage.SetupLinkInfo, error) {
			if err := manage.RequireInstalledCore(ctx, pengutunnel.Label); err != nil {
				return manage.SetupLinkInfo{}, err
			}
			if f.Direction == "direct" {
				out, err := manage.CreatePenguWithSetup(ctx, lifetime, f)
				return out.Setup, err
			}
			return commit(func() (manage.SetupLinkInfo, error) {
				out, err := manage.CreatePengu(ctx, f)
				return out.Setup, err
			})
		})
	default:
		err = errors.New("unknown replacement transport")
	}
	if err == nil && setup.Pending {
		setup, err = plan.SetupCommand(setup)
	}
	return rebuildResponse{Active: err == nil && !setup.Pending, Setup: &setup}, err
}
