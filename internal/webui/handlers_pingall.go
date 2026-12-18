package webui

import (
	"net/http"
	"sync"
	"time"
)

// Ping All collects the actual per-tunnel readings used by the dashboard,
// including routed and helper-core tunnels. An unmeasured tunnel stays
// unmeasured; an ICMP reply from its public IP is not a tunnel RTT.
type pingAllRow struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
	Core      string `json:"core,omitempty"`
	Peer      string `json:"peer,omitempty"`
	State     string `json:"state"`
	RTT       int    `json:"rtt"`
	Source    string `json:"source,omitempty"`
}
type pingAllView struct {
	Busy bool         `json:"busy"`
	Done bool         `json:"done"`
	At   int64        `json:"at,omitempty"`
	Rows []pingAllRow `json:"rows,omitempty"`
}
type pingAllRunner struct {
	mu sync.Mutex
	v  pingAllView
}

func (p *pingAllRunner) view() pingAllView {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.v
}
func (p *pingAllRunner) start(read func() []TunnelInfo) bool {
	p.mu.Lock()
	if p.v.Busy {
		p.mu.Unlock()
		return false
	}
	p.v = pingAllView{Busy: true}
	p.mu.Unlock()
	go func() {
		tunnels := read()
		rows := make([]pingAllRow, 0, len(tunnels))
		for _, t := range tunnels {
			if t.LatencySource == "Peer TCP port" || !canShowLatency(t.State) {
				t.Ping = -1
				t.LatencySource = ""
			}
			rows = append(rows, pingAllRow{Name: t.Name, Transport: t.Transport, Core: t.Core, Peer: t.PeerIP, State: t.State, RTT: t.Ping, Source: t.LatencySource})
		}
		p.mu.Lock()
		p.v = pingAllView{Done: true, At: time.Now().Unix(), Rows: rows}
		p.mu.Unlock()
	}()
	return true
}
func (s *server) handlePingAll(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, s.pingAll.view())
	case http.MethodPost:
		if !s.pingAll.start(s.readTunnelRows) {
			http.Error(w, "already measuring", http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, pingAllView{Busy: true})
	default:
		http.Error(w, "GET or POST only", http.StatusMethodNotAllowed)
	}
}
