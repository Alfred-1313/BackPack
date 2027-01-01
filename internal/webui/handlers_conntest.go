package webui

// The Connection Test, from the browser.
//
// The menu's Connection Test (main menu → 0) is the one tool that says which
// transports survive the path between two particular servers, and it only
// existed in a terminal. The panel runs on the Iran server, which is the side
// that starts a test and judges it, so this is that side: start the test
// tunnels, hand the operator the one line to paste on the kharej, wait for it
// to check in, and show the rows filling as each tunnel is tried.
//
// It is the menu's own sequence — StartConnTestIran, Joined, Run, Fetched,
// Close — run in the background and read back by polling, because a test
// takes minutes and a request must not.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/manage"
)

// conntestState is where a test is.
const (
	ctIdle      = "idle"
	ctStarting  = "starting"
	ctWaiting   = "waiting" // for the kharej to check in
	ctRunning   = "running"
	ctFinishing = "finishing" // measurements ended, waiting for the result acknowledgement
	ctStopping  = "stopping"
	ctFinished  = "done"
	ctFailed    = "failed"
	ctStopped   = "stopped"
)

// conntestRow is one tunnel under test, as the browser draws it.
type conntestRow struct {
	Gaming     bool    `json:"gaming,omitempty"`
	JitterMs   int     `json:"jitter,omitempty"`
	WorstMs    int     `json:"worst,omitempty"`
	Core       string  `json:"core,omitempty"`
	Kind       string  `json:"kind"`
	Tr         string  `json:"tr"`
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	Failure    string  `json:"failure,omitempty"`
	Detail     string  `json:"detail,omitempty"`
	OK         int     `json:"ok"`
	Tried      int     `json:"tried"`
	Total      int     `json:"total"`
	RTTms      int     `json:"rtt,omitempty"`
	Mbps       float64 `json:"mbps,omitempty"`
	UploadMbps float64 `json:"uploadMbps,omitempty"`
	// The best second of either direction; see manage.ConnTestResult.
	PeakMbps       float64 `json:"peakMbps,omitempty"`
	UploadPeakMbps float64 `json:"uploadPeakMbps,omitempty"`
	Phase          string  `json:"phase,omitempty"`
	Connect        float64 `json:"connect,omitempty"`
}

// conntestView is the whole state, as GET /api/conntest answers it.
type conntestPath struct {
	BatchSize int                 `json:"batchSize,omitempty"`
	Batch     int                 `json:"batch,omitempty"`
	Batches   int                 `json:"batches,omitempty"`
	Host      string              `json:"host"`
	Family    string              `json:"family"`
	State     string              `json:"state"`
	Error     string              `json:"error,omitempty"`
	Kharej    string              `json:"kharej,omitempty"`
	Rows      []conntestRow       `json:"rows,omitempty"`
	Best      manage.ConnTestBest `json:"best"`
	Started   int64               `json:"started,omitempty"`
}

type conntestView struct {
	HistoryWarning string                      `json:"historyWarning,omitempty"`
	BatchSize      int                         `json:"batchSize,omitempty"`
	Batch          int                         `json:"batch,omitempty"`
	Batches        int                         `json:"batches,omitempty"`
	Addresses      []manage.ConnTestAddress    `json:"addresses"`
	SourceIPv4s    []string                    `json:"sourceIPv4s,omitempty"`
	SpoofProfiles  []manage.SpoofProfileOption `json:"spoofProfiles,omitempty"`
	DirectOptions  []manage.ConnTestTransport  `json:"directOptions,omitempty"`
	ReverseOptions []manage.ConnTestTransport  `json:"reverseOptions,omitempty"`
	Paths          []conntestPath              `json:"paths,omitempty"`
	State          string                      `json:"state"`
	Host           string                      `json:"host,omitempty"`
	Preset         string                      `json:"preset,omitempty"`
	Scope          string                      `json:"scope,omitempty"`
	Measurement    string                      `json:"measurement,omitempty"`
	Link           string                      `json:"link,omitempty"`
	Command        string                      `json:"command,omitempty"`
	Install        string                      `json:"install,omitempty"`
	Kharej         string                      `json:"kharej,omitempty"`
	Error          string                      `json:"error,omitempty"`
	Started        int64                       `json:"started,omitempty"`
	Deadline       int64                       `json:"deadline,omitempty"` // unix: when waiting gives up
	Ran            int64                       `json:"ran,omitempty"`      // unix: when the kharej joined and the test began
	Ends           int64                       `json:"ends,omitempty"`     // unix: about when the running test is judged
	Finished       int64                       `json:"finished,omitempty"`
	Rows           []conntestRow               `json:"rows,omitempty"`
	Best           *manage.ConnTestBest        `json:"best,omitempty"`
	// What the form starts from.
	DefaultHost string `json:"defaultHost,omitempty"`
	Root        bool   `json:"root"`
}

// conntestRunner holds the one test this panel can run at a time. Two at once
// would measure each other, which is the reason the menu runs one too.
type conntestRunner struct {
	mu     sync.Mutex
	v      conntestView
	cancel context.CancelFunc
}

func (c *conntestRunner) view() conntestView {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.v
	v.Rows = append([]conntestRow(nil), c.v.Rows...)
	v.Paths = append([]conntestPath(nil), c.v.Paths...)
	for i := range v.Paths {
		v.Paths[i].Rows = append([]conntestRow(nil), v.Paths[i].Rows...)
	}
	if v.State == "" {
		v.State = ctIdle
	}
	v.Root = os.Geteuid() == 0
	return v
}

func (c *conntestRunner) update(f func(v *conntestView)) {
	c.mu.Lock()
	f(&c.v)
	c.mu.Unlock()
}

func (c *conntestRunner) busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return conntestBusy(c.v.State)
}

func conntestBusy(state string) bool {
	switch state {
	case ctStarting, ctWaiting, ctRunning, ctFinishing, ctStopping:
		return true
	}
	return false
}

func (c *conntestRunner) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if conntestBusy(c.v.State) && c.v.State != ctStopping {
		c.v.State = ctStopping
		for i := range c.v.Paths {
			if state := c.v.Paths[i].State; state == ctRunning || state == ctWaiting {
				c.v.Paths[i].State = ctStopping
			}
		}
		c.cancel()
	}
}

func (c *conntestRunner) finish(ctx context.Context, failure string, best *manage.ConnTestBest) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancel = nil
	c.v.State, c.v.Finished = ctFinished, time.Now().Unix()
	c.v.Best = best
	if ctx.Err() != nil {
		c.v.State = ctStopped
		return true
	}
	if failure != "" {
		c.v.State, c.v.Error = ctFailed, failure
	}
	return false
}

func rowOf(r manage.ConnTestResult) conntestRow {
	return conntestRow{
		Core: manage.ConnTestCoreName(r.Transport), Kind: r.Kind, Tr: r.Transport, Name: manage.ConnTestNameOf(r.Kind, r.Transport),
		Status: r.Status, Failure: r.Failure, Detail: r.Detail, OK: r.OK, Tried: r.Tried, Total: r.Total,
		RTTms: r.RTTms, Mbps: r.Mbps, Connect: r.Connect, Gaming: r.Gaming, JitterMs: r.JitterMs, WorstMs: r.WorstMs,
		UploadMbps: r.UploadMbps, Phase: r.Phase,
		PeakMbps: r.PeakMbps, UploadPeakMbps: r.UploadPeakMbps,
	}
}

func (v *conntestView) applyPaths(paths []manage.ConnTestPath, estimate time.Duration, latencyOnly bool) {
	v.Paths = make([]conntestPath, 0, len(paths))
	active := -1
	waiting := false
	for i, p := range paths {
		item := conntestPath{Host: p.Host, Family: p.Family, State: p.State, Error: p.Error, Kharej: p.Kharej, Best: p.Best, Started: p.Started, BatchSize: p.BatchSize, Batch: p.Batch, Batches: p.Batches}
		if v.State == ctStopping && (p.State == ctRunning || p.State == ctWaiting) {
			item.State = ctStopping
		}
		for _, r := range p.Rows {
			item.Rows = append(item.Rows, rowOf(r))
		}
		v.Paths = append(v.Paths, item)
		if p.State == ctRunning {
			active = i
		}
		waiting = waiting || p.State == ctWaiting
	}
	if active >= 0 {
		p := v.Paths[active]
		v.Host, v.Kharej, v.Rows = p.Host, p.Kharej, append([]conntestRow(nil), p.Rows...)
		v.BatchSize, v.Batch, v.Batches = p.BatchSize, p.Batch, p.Batches
		if v.State == ctStopping {
			return
		}
		v.State, v.Deadline = ctRunning, 0
		v.Ran = p.Started
		v.Ends = time.Unix(p.Started, 0).Add(estimate).Unix()
		if !latencyOnly {
			if left := manage.ConnTestTimeLeft(paths[active].Rows); left > 0 {
				v.Ends = time.Now().Add(left + 15*time.Second).Unix()
			}
		}
	} else if v.State != ctStopping {
		if waiting {
			if v.State != ctWaiting || v.Deadline == 0 {
				v.Deadline = time.Now().Add(manage.ConnTestJoinWait()).Unix()
			}
			v.State = ctWaiting
			return
		}
		v.State, v.Deadline = ctFinishing, 0
	}
}

// start begins a test in the background and returns once the test tunnels are
// up and the link exists, or they could not be started.
func (c *conntestRunner) start(parent context.Context, hosts []string, scope string, options manage.ConnTestOptions) error {
	ctx, cancel := context.WithCancel(parent)
	c.mu.Lock()
	if conntestBusy(c.v.State) {
		c.mu.Unlock()
		cancel()
		return fmt.Errorf("a connection test is already running — stop it first")
	}
	c.cancel = cancel
	measurement := "bandwidth"
	if options.LatencyOnly {
		measurement = "latency"
	}
	if options.Gaming {
		measurement = "gaming"
	}
	c.v = conntestView{State: ctStarting, Host: hosts[0], Preset: options.Preset, Scope: scope, Measurement: measurement, BatchSize: options.BatchSize, Started: time.Now().Unix()}
	c.mu.Unlock()
	options.Context = ctx
	suite, link, err := manage.StartConnTestSuite(options, hosts)
	if err != nil {
		stopped := c.finish(ctx, err.Error(), nil)
		cancel()
		if stopped {
			return nil
		}
		return err
	}
	c.update(func(v *conntestView) {
		if v.State == ctStopping {
			return
		}
		v.State, v.Link = ctWaiting, link
		v.Command = "sudo backpack link apply '" + link + "'"
		v.Install = manage.InstallCommand(link)
		v.Deadline = time.Now().Add(manage.ConnTestJoinWait()).Unix()
	})
	estimate := manage.ConnTestEstimate(options)
	go func() {
		defer cancel()
		paths := suite.Run(ctx, func(paths []manage.ConnTestPath) {
			c.update(func(v *conntestView) {
				v.applyPaths(paths, estimate, options.LatencyOnly)
			})
		})
		suite.Close()
		best := manage.ConnTestSuiteBest(paths)
		var recommendation *manage.ConnTestBest
		if best.Transport != "" {
			recommendation = &best
		}
		failure := "No selected path completed; inspect each path's coordinator or preparation error. Tunnel protocols were not measured on unavailable paths."
		for _, p := range paths {
			if p.State == "done" {
				failure = ""
				break
			}
		}
		if manage.ConnTestPathsStopped(paths) {
			cancel()
		}
		// Save before revealing the terminal state, so the browser can refresh
		// history immediately when the current test finishes.
		if err := manage.SaveConnTestHistory(options.Preset, measurement, paths, ctx.Err() == nil && failure == ""); err != nil {
			c.update(func(v *conntestView) { v.HistoryWarning = "Could not save this Connection Test." })
		}
		c.finish(ctx, failure, recommendation)
	}()
	return nil
}

// handleConnTest is GET for the state, POST action=start|stop.
func (s *server) handleConnTest(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		v := s.conntest.view()
		v.Addresses = manage.ConnTestAddresses()
		if !conntestBusy(v.State) {
			v.ReverseOptions = manage.ConnTestTransportOptions("reverse")
			if v.Root {
				v.DirectOptions = manage.ConnTestTransportOptions("direct")
				v.SourceIPv4s = manage.PanelSourceIPv4s()
				v.SpoofProfiles = manage.SpoofProfiles()
			}
		}
		if len(v.Addresses) > 0 {
			v.DefaultHost = v.Addresses[0].Host
		}
		writeJSON(w, v)
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			http.Error(w, "could not read the request", http.StatusBadRequest)
			return
		}
		switch r.FormValue("action") {
		case "start":
			if s.conntest.busy() {
				http.Error(w, "a connection test is already running — stop it first", http.StatusConflict)
				return
			}
			// Preparing cores, kernel modules, or REALITY cover probes can exceed
			// the panel's 30s default write timeout on first run.
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(4 * time.Minute))
			scope := r.PostForm.Get("scope")
			protocols := manage.ConnTestProtocols{Reverse: r.PostForm["reverse"], Direct: r.PostForm["direct"]}
			options, err := manage.ConnTestSelection(scope, r.PostForm.Get("measurement"), protocols, os.Geteuid() == 0)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if err := options.SetPairedTestOptions(r.PostForm.Get("sniDomain"), r.PostForm.Get("directProfile"), r.PostForm.Get("directSource")); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			options.BatchSize, err = manage.ConnTestBatchSize(r.PostForm.Get("batchSize"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			host := strings.TrimSpace(r.FormValue("host"))
			mode := r.FormValue("path")
			v4, v6 := r.FormValue("ipv4"), r.FormValue("ipv6")
			resolveCtx := r.Context()
			hosts, err := manage.ConnTestHosts(resolveCtx, mode, host, v4, v6)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			preset := strings.ToLower(strings.TrimSpace(r.FormValue("preset")))
			ctx := s.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			license := strings.TrimSpace(r.PostForm.Get("daggerLicense"))
			if len(license) > 4096 || strings.ContainsAny(license, "\x00\r\n") {
				http.Error(w, "invalid DaggerConnect license PSK", http.StatusBadRequest)
				return
			}
			options.Preset, options.DaggerLicense = preset, license
			if err := s.conntest.start(ctx, hosts, scope, options); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			writeJSON(w, s.conntest.view())
		case "stop":
			s.conntest.stop()
			writeJSON(w, s.conntest.view())
		default:
			http.Error(w, "action must be start or stop", http.StatusBadRequest)
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) handleConnTestHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, manage.ConnTestHistory())
}
