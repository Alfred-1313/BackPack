package webui

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/transportprobe"
)

func (s *server) handleTransportProbe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var form struct {
		Address string `json:"address"`
		Code    string `json:"code"`
		Listen  bool   `json:"listen"`
	}
	if err := decodeJSON(w, r, &form); err != nil {
		http.Error(w, "invalid test form", http.StatusBadRequest)
		return
	}
	if form.Listen {
		code, err := transportprobe.Listen(context.Background(), form.Address)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]string{"code": code})
		return
	}
	elapsed, err := transportprobe.Probe(r.Context(), form.Address, form.Code)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]int64{"ms": elapsed.Milliseconds()})
}

// handlePeerCheck exposes only a one-time paired exchange. The status route
// never returns a challenge or the code, including after a page refresh.
func (s *server) handlePeerCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var code string
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		var f struct {
			Action    string `json:"action"`
			Host      string `json:"host"`
			Protocol  string `json:"protocol"`
			Port      int    `json:"port"`
			Count     int    `json:"count"`
			Timeout   int    `json:"timeout"`
			LossLimit int    `json:"lossLimit"`
			Code      string `json:"code"`
		}
		if decodeJSON(w, r, &f) != nil {
			http.Error(w, "invalid peer test form", http.StatusBadRequest)
			return
		}
		ctx := s.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		var err error
		switch f.Action {
		case "receiver":
			if !slices.Contains(manage.PanelSourceIPv4s(), f.Host) {
				http.Error(w, "choose an IPv4 assigned to this server", http.StatusBadRequest)
				return
			}
			code, err = s.peerCheck.Receive(ctx, f.Protocol, f.Host, f.Port, f.Timeout, f.Count, f.LossLimit)
		case "sender":
			err = s.peerCheck.Send(ctx, strings.TrimSpace(f.Code))
		case "stop":
			s.peerCheck.Stop()
		default:
			http.Error(w, "unknown peer test action", http.StatusBadRequest)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, map[string]any{"result": s.peerCheck.State(), "addresses": manage.PanelSourceIPv4s(), "code": code})
}
