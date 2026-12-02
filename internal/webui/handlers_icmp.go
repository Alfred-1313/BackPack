package webui

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/backpack/backpack/internal/manage/host"
)

type icmpState struct {
	Enabled  bool `json:"enabled"`
	Commands struct {
		Enable  string `json:"enable"`
		Disable string `json:"disable"`
	} `json:"commands"`
}

func (s *server) handleICMPEcho(w http.ResponseWriter, r *http.Request) {
	serveICMPEcho(w, r, host.ICMPEchoReplies, host.SetICMPEchoReplies)
}
func serveICMPEcho(w http.ResponseWriter, r *http.Request, read func() (bool, error), set func(bool) (bool, error)) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var enabled bool
	var err error
	if r.Method == http.MethodPost {
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || body.Enabled == nil {
			http.Error(w, "enabled must be true or false", http.StatusBadRequest)
			return
		}
		if dec.Decode(new(any)) != io.EOF {
			http.Error(w, "send one JSON object", http.StatusBadRequest)
			return
		}
		enabled, err = set(*body.Enabled)
	} else {
		enabled, err = read()
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	state := icmpState{Enabled: enabled}
	state.Commands.Enable = host.ICMPEchoCommand(true)
	state.Commands.Disable = host.ICMPEchoCommand(false)
	writeJSON(w, state)
}
