package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/omni"
)

func readRoutedInventory() []routedTunnel {
	return routedInventory(os.DirFS(app.ConfigDir), os.DirFS(app.ServiceDir))
}

func configuredRoutedTunnel(id string) (routedTunnel, bool) {
	if _, ok := routedLogUnit(id); !ok {
		return routedTunnel{}, false
	}
	for _, tunnel := range readRoutedInventory() {
		if tunnel.info.RoutedID == id {
			return tunnel, true
		}
	}
	return routedTunnel{}, false
}

func performRoutedAction(ctx context.Context, tunnel routedTunnel, action string) error {
	if tunnel.unit == omni.ServiceName(tunnel.info.Name) {
		switch action {
		case "start", "restart":
			action = "start"
		case "stop":
			if !tunnel.registered {
				return nil
			}
		default:
			return errors.New("unknown tunnel action")
		}
		var out bytes.Buffer
		if err := omni.RunContext(ctx, []string{action, tunnel.info.Name}, nil, &out, &out); err != nil {
			if message := strings.TrimSpace(out.String()); message != "" {
				return errors.New(message)
			}
			return err
		}
		return nil
	}
	if !tunnel.registered {
		if action == "stop" {
			return nil
		}
		return errors.New("this GOST tunnel has a saved configuration but no installed service")
	}
	switch action {
	case "start", "stop", "restart":
		args := []string{action, "--", tunnel.unit}
		if action == "start" {
			args = []string{"enable", "--now", "--", tunnel.unit}
		}
		if out, err := manage.Systemctl(args...); err != nil {
			return fmt.Errorf("%s %s: %s: %w", action, tunnel.info.Name, out, err)
		}
		return nil
	default:
		return errors.New("unknown tunnel action")
	}
}

func (s *server) handleRoutedAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	tunnel, ok := configuredRoutedTunnel(r.FormValue("name"))
	if !ok {
		http.Error(w, "no such routed tunnel", http.StatusNotFound)
		return
	}
	action := r.FormValue("action")
	if action == "delete" {
		s.handleRoutedDelete(w, r, tunnel, r.FormValue("alsoFarEnd") == "1")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	err := performRoutedAction(ctx, tunnel, action)
	s.tunnelList.invalidate()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]string{"status": "ok"})
}

func (s *server) handleRoutedDelete(w http.ResponseWriter, r *http.Request, tunnel routedTunnel, alsoFar bool) {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	driver := "gost"
	if tunnel.unit == omni.ServiceName(tunnel.info.Name) {
		driver = "omni"
	}
	alsoFar = alsoFar && tunnel.info.Role == "iran"
	link, err := manage.DeleteRoutedTunnel(ctx, driver, tunnel.info.Name, alsoFar)
	s.tunnelList.invalidate()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, tunnelRemovalResponse(alsoFar, link))
}

func (s *server) handleRoutedMove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Name string `json:"name"`
		Host string `json:"host"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		http.Error(w, "invalid transfer request", http.StatusBadRequest)
		return
	}
	tunnel, ok := configuredRoutedTunnel(req.Name)
	if !ok || !strings.HasPrefix(tunnel.info.Transport, "omni-") || tunnel.info.Role != "iran" {
		http.Error(w, "open Move On Iran from the Iran end of an OmniTunnel tunnel", http.StatusBadRequest)
		return
	}
	mode := strings.TrimPrefix(tunnel.info.Transport, "omni-")
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	info, err := manage.PrepareOmniMove(ctx, tunnel.info.Name, mode, strings.TrimSpace(req.Host))
	s.tunnelList.invalidate()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, info)
}

func (s *server) handleRoutedRebuild(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := r.URL.Query().Get("name")
	var request rebuildRequest
	if r.Method == http.MethodPost {
		if err := decodeJSON(w, r, &request); err != nil {
			http.Error(w, "invalid GRE settings", http.StatusBadRequest)
			return
		}
		id = request.Name
	} else if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tunnel, ok := configuredRoutedTunnel(id)
	if !ok || tunnel.info.Transport != "omni-gre" || tunnel.info.Role != "iran" {
		http.Error(w, "edit this tunnel from its engine settings", http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodGet {
		info, err := manage.ReadOmniGRE(tunnel.info.Name)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, info)
		return
	}
	var destination struct{ Name, Transport, PeerAddr string }
	if json.Unmarshal(request.Form, &destination) != nil {
		http.Error(w, "invalid GRE settings", http.StatusBadRequest)
		return
	}
	if destination.Name != tunnel.info.Name {
		http.Error(w, "the replacement must keep the current tunnel name", http.StatusBadRequest)
		return
	}
	current, err := manage.ReadOmniGRE(tunnel.info.Name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	samePeer := destination.PeerAddr == "" || destination.PeerAddr == current.OmniGRE.PeerAddr
	if request.Kind != "routed" || destination.Transport != "gre" || !samePeer {
		plan, err := manage.PrepareOmniGRERebuild(tunnel.info.Name, request.Revision)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		request.Name = tunnel.info.Name
		out, err := s.rebuildDestination(r, request, plan)
		s.tunnelList.invalidate()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, out)
		return
	}
	var form manage.RoutedPeerForm
	if json.Unmarshal(request.Form, &form) != nil {
		http.Error(w, "invalid GRE settings", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 65*time.Second)
	defer cancel()
	setup, err := manage.SaveOmniGRE(ctx, tunnel.info.Name, request.Revision, form)
	s.tunnelList.invalidate()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, rebuildResponse{Saved: true, Setup: &setup})
}
