package manage

import (
	"net"
	"path/filepath"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/testhistory"
)

var ConnTestHistoryRoot = filepath.Join(app.ConfigDir, "connection-tests")

// SaveConnTestHistory stores measurements only. The setup command, errors,
// tokens, and peer credentials never enter the history.
func SaveConnTestHistory(preset, measurement string, paths []ConnTestPath, complete bool) error {
	if preset == "" {
		preset = "unknown"
	}
	if measurement == "latency" {
		preset += "+ping"
	}
	if measurement == "gaming" {
		preset += "+gaming"
	}
	run := testhistory.Run{Side: "iran", Preset: preset, Complete: complete, At: time.Now().UTC()}
	for _, p := range paths {
		if net.ParseIP(p.Host) == nil {
			continue
		}
		path := testhistory.Path{Host: p.Host, Family: p.Family, State: p.State}
		if net.ParseIP(p.Kharej) != nil {
			path.Peer = p.Kharej
		}
		for _, r := range p.Rows {
			if r.Kind != "direct" && r.Kind != "reverse" {
				continue
			}
			status := r.Status
			if status == ctStopped {
				status = ctSkipped
			}
			path.Rows = append(path.Rows, testhistory.Measurement{Kind: r.Kind, Transport: r.Transport, Status: status, Sent: r.Tried, Received: r.OK, RTTms: float64(max(0, r.RTTms)), Download: r.Mbps, Upload: r.UploadMbps})
		}
		if len(path.Rows) > 0 {
			run.Paths = append(run.Paths, path)
		}
	}
	if len(run.Paths) == 0 {
		return nil
	}
	return (testhistory.Store{Dir: ConnTestHistoryRoot}).Save(run)
}

type ConnTestHistoryRun struct {
	At       time.Time `json:"at"`
	Preset   string    `json:"preset"`
	Complete bool      `json:"complete"`
	Rows     int       `json:"rows"`
}
type ConnTestHistoryGroup struct {
	testhistory.Summary
	Name string `json:"name"`
	Core string `json:"core"`
}
type ConnTestHistoryView struct {
	Total   int                    `json:"total"`
	Runs    []ConnTestHistoryRun   `json:"runs"`
	Compare []ConnTestHistoryGroup `json:"compare"`
	Warning string                 `json:"warning,omitempty"`
}

func ConnTestHistory() ConnTestHistoryView {
	runs, err := (testhistory.Store{Dir: ConnTestHistoryRoot}).Load()
	v := ConnTestHistoryView{Runs: []ConnTestHistoryRun{}, Compare: []ConnTestHistoryGroup{}}
	v.Total = len(runs)
	if err != nil {
		v.Warning = "Some saved Connection Tests could not be read."
	}
	for _, r := range runs[:min(20, len(runs))] {
		n := 0
		for _, p := range r.Paths {
			n += len(p.Rows)
		}
		v.Runs = append(v.Runs, ConnTestHistoryRun{At: r.At, Preset: r.Preset, Complete: r.Complete, Rows: n})
	}
	for _, g := range testhistory.Compare(runs) {
		v.Compare = append(v.Compare, ConnTestHistoryGroup{Summary: g, Name: ctNameOf(g.Kind, g.Transport), Core: ConnTestCoreName(g.Transport)})
	}
	return v
}
