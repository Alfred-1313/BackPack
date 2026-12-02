package webui

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/alerthist"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/control"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/easytier"
	"github.com/backpack/backpack/internal/gostcore"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/node"
	"github.com/backpack/backpack/internal/omni"
	"github.com/backpack/backpack/internal/pahlavi"
	"github.com/backpack/backpack/internal/paqetcore"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/singboxcore"
	"github.com/backpack/backpack/internal/tunhist"
	"github.com/backpack/backpack/internal/udppadder"
	"github.com/backpack/backpack/internal/waterwall"
	"github.com/backpack/backpack/internal/xraycore"
)

// The read-only monitoring endpoints: health checks, alert history and the
// link test. All three surface things the CLI already computes â€” the panel
// adds no judgement of its own, so the two can never disagree.

type healthRow struct {
	Group            string `json:"group"`
	Name             string `json:"name"`
	Level            string `json:"level"`
	Detail           string `json:"detail"`
	Fix              string `json:"fix"`
	Version          string `json:"version,omitempty"`
	GitHubRepository string `json:"githubRepository,omitempty"`
	VersionLabel     string `json:"versionLabel,omitempty"`
	CoreUpdate       bool   `json:"coreUpdate,omitempty"`
	CoreCheckUpdate  bool   `json:"coreCheckUpdate,omitempty"`
	CoreUpdateID     string `json:"coreUpdateId,omitempty"`
}

// handleHealth runs the full diagnostic pass when the Health modal opens.
func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	checks := manage.Diagnose()
	out := make([]healthRow, 0, len(checks))
	for _, c := range checks {
		out = append(out, healthRow{Group: c.Group, Name: c.Name, Level: healthLevel(c.Level), Detail: c.Detail, Fix: c.Fix})
	}
	engines := relayEngineChecks(r.Context())
	if who, ok := s.identify(r); ok && who.Scope >= ScopeAdmin {
		for i := range engines {
			engines[i].CoreUpdate = engines[i].Name == "Xray"
			engines[i].CoreCheckUpdate = engines[i].Name == waterwall.Label && waterwall.UpdatesSupported()
			if engines[i].Name == "BackPack" {
				engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, "backpack"
			}
			if engines[i].Name == "OmniTunnel" && omni.ForkUpdatesSupported() {
				engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, "omni"
			}
			if engines[i].Name == "Backhaul" && backhaulpremium.ForkUpdatesSupported() {
				engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, "backhaul"
			}
			if engines[i].Name == pengutunnel.Label && pengutunnel.ForkUpdatesSupported() {
				engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, "pengu"
			}
			if gostcore.UpdatesSupported() {
				switch engines[i].Name {
				case gostcore.V2.Label():
					engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, gostcore.V2.ID()
				case gostcore.V3.Label():
					engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, gostcore.V3.ID()
				}
			}
			if engines[i].Name == singboxcore.Label && singboxcore.UpdatesSupported() {
				engines[i].CoreUpdate, engines[i].CoreUpdateID = true, "sing-box"
			}
			if engines[i].Name == matrix.Label && matrix.UpdatesSupported() {
				engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, "matrix"
			}
			if engines[i].Name == easytier.Label && easytier.UpdatesSupported() {
				engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, "easy-mesh"
			}
			if engines[i].Name == paqetcore.Label {
				engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, "paqet"
			}
			if engines[i].Name == pahlavi.Label {
				engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, "pahlavi"
			}
			if engines[i].Name == udppadder.Label && udppadder.UpdatesSupported() {
				engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, "udp-padder"
			}
			if engines[i].Name == "DaggerConnect" && daggerconnect.ForkUpdatesSupported() {
				engines[i].CoreCheckUpdate, engines[i].CoreUpdateID = true, "dagger"
			}
		}
	}
	writeJSON(w, append(engines, out...))
}

func relayEngineChecks(parent context.Context) []healthRow {
	const group = "Tunnel engines"
	checks := []healthRow{
		{Group: group, Name: "BackPack", Level: "ok", Version: app.Version, Detail: "BackPack runtime and web panel"},
	}
	backhaul := healthRow{Group: group, Name: "Backhaul", Level: "fail", Detail: "Verified Backhaul core missing"}
	if version, source, err := backhaulpremium.InstalledVersion(); err == nil {
		backhaul.Level, backhaul.Version, backhaul.Detail = "ok", version, source
	} else {
		backhaul.Detail = err.Error()
	}
	checks = append(checks, backhaul)
	water := healthRow{Group: group, Name: waterwall.Label, Level: "fail", Detail: "WaterWall core not installed"}
	version, managed := waterwall.InstalledVersionSource(true)
	if version == "" {
		version, managed = waterwall.InstalledVersionSource(false)
	}
	if version != "" {
		water.Level, water.Version, water.Detail = "ok", version, "Verified local core"
		if managed {
			water.Detail = "Installed from " + waterwall.Repository
		}
	}
	if waterwall.Protocol17Installed() {
		if water.Level == "fail" {
			water.Level = "warn"
		}
	} else if water.Level == "ok" {
		water.Level = "warn"
		water.Detail += ". Protocol 17 helper not installed."
	}
	checks = append(checks, water)
	dagger := healthRow{Group: group, Name: "DaggerConnect", Level: "ok",
		Version: daggerconnect.CoreVersion,
		Detail:  "Configured core version. Official launcher " + daggerconnect.LauncherVersion + " verified."}
	if version, managed := daggerconnect.InstalledFreeVersion(); version != "" {
		dagger.Version, dagger.Detail = version, "Verified supplied Free core Â· 30 Mbit/s"
		if managed {
			dagger.Detail = "Verified Free core from Alfred-1313/DaggerConnect"
		}
	} else if err := daggerconnect.LauncherStatus(); err != nil {
		dagger.Level, dagger.Version, dagger.Detail = "fail", "", "Official launcher missing or unusable"
		if !os.IsNotExist(err) {
			dagger.Detail += ". " + err.Error()
		}
	}
	checks = append(checks, dagger)
	pengu := healthRow{Group: group, Name: pengutunnel.Label, Level: "fail", Detail: "Verified PenguTunnel core missing"}
	if version, source, err := pengutunnel.InstalledVersion(); err == nil {
		pengu.Level, pengu.Version, pengu.Detail = "ok", version, source
	} else if !os.IsNotExist(err) {
		pengu.Detail = err.Error()
	}
	checks = append(checks, pengu)
	pah := healthRow{Group: group, Name: pahlavi.Label, Level: "fail", Detail: "Pahlavi core not installed", GitHubRepository: pahlavi.Repository}
	if version, source, err := pahlavi.InstalledVersion(); err == nil {
		pah.Level, pah.Version, pah.Detail = "ok", version, source
	}
	checks = append(checks, pah)
	pq := healthRow{Group: group, Name: paqetcore.Label, Level: "fail", Detail: "Paqet core not installed", GitHubRepository: paqetcore.Repository}
	if version, source, err := paqetcore.InstalledVersion(); err == nil {
		pq.Level, pq.Version, pq.Detail = "ok", version, source
	}
	checks = append(checks, pq)
	padding := healthRow{Group: group, Name: udppadder.Label, Level: "fail", Detail: "Verified UDP Padder binaries missing"}
	if version, source, err := udppadder.InstalledVersion(); err == nil {
		padding.Level, padding.Version, padding.Detail = "ok", version, source
	} else if !errors.Is(err, os.ErrNotExist) {
		padding.Detail = err.Error()
	}
	checks = append(checks, padding)
	omniRow := healthRow{Group: group, Name: "OmniTunnel", Level: "fail", Detail: "Not installed"}
	if version, source := omni.InstalledVersion(); version != "" {
		omniRow.Level, omniRow.Version, omniRow.Detail = "ok", version, source
	}
	checks = append(checks, omniRow)
	easy := healthRow{Group: group, Name: easytier.Label, Level: "fail", Detail: "EasyTier core not installed"}
	if version, source, err := easytier.InstalledVersion(); err == nil {
		easy.Level, easy.Version, easy.Detail = "ok", version, source
	} else if !errors.Is(err, os.ErrNotExist) {
		easy.Detail = err.Error()
	}
	checks = append(checks, easy)

	helpers := []struct {
		name string
		tool string
	}{
		{"Xray", "xray"},
		{"NaiveProxy", "naive"},
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	tinc := healthRow{Group: group, Name: matrix.Label, Level: "fail", Detail: "Not installed"}
	if version, source, err := matrix.InstalledVersion(ctx); err == nil {
		tinc.Level, tinc.Version, tinc.Detail = "ok", version, source
	} else {
		tinc.Detail = err.Error()
	}
	checks = append(checks, tinc)
	sing := healthRow{Group: group, Name: singboxcore.Label, Level: "fail", Detail: "Not installed"}
	if version, source, err := singboxcore.InstalledVersion(ctx); err == nil {
		sing.Level, sing.Version, sing.Detail = "ok", version, source
	} else if !errors.Is(err, os.ErrNotExist) {
		sing.Detail = err.Error()
	}
	checks = append(checks, sing)
	for _, engine := range []gostcore.Engine{gostcore.V3, gostcore.V2} {
		row := healthRow{Group: group, Name: engine.Label(), Level: "fail", Detail: "Not installed"}
		if version, source, err := engine.InstalledVersion(ctx); err == nil {
			row.Level, row.Version, row.Detail = "ok", version, source
		} else if !errors.Is(err, os.ErrNotExist) {
			row.Detail = err.Error()
		}
		checks = append(checks, row)
	}
	items := make([]healthRow, len(helpers))
	var pending sync.WaitGroup
	for i, helper := range helpers {
		pending.Go(func() {
			item := healthRow{Group: group, Name: helper.name, Level: "fail", Detail: "Configured helper not installed"}
			if version, installed := manage.EngineHelperStatus(ctx, helper.tool); installed {
				item.Level, item.Version, item.Detail = "ok", version, "Installed"
				if version == "" {
					item.Detail = "Installed. Version unavailable"
				} else if helper.tool == "xray" {
					item.Detail = "Installed from"
					item.GitHubRepository = xraycore.Repository
				}
			}
			items[i] = item
		})
	}
	pending.Wait()
	return append(checks, items...)
}

func healthLevel(l manage.CheckLevel) string {
	switch l {
	case manage.CheckOK:
		return "ok"
	case manage.CheckWarn:
		return "warn"
	case manage.CheckFail:
		return "fail"
	default:
		return "info"
	}
}

// handleAlerts returns what the monitor's alert watcher has recorded: the
// conditions active right now and the recent messages. The panel only reads;
// the watcher in backpack-monitor writes.
func (s *server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, alerthist.Load())
}

// --- link test ---------------------------------------------------------------

// A probe takes ~10 seconds against a live server and up to a minute against a
// dead one â€” longer than the HTTP write timeout. So the test runs as a job:
// POST starts it, GET polls for the outcome. One at a time is plenty; the
// numbers are only meaningful when the probes are not competing.

// linkTestResult is manage's, so a measurement taken here and one taken on a
// managed server are the same shape all the way to the browser.
type linkTestResult = manage.LinkTestResult

// jobLinkTest is the kind this runs under. One at a time, because two path
// measurements at once measure each other â€” which is what control.Jobs gives
// for free and what the mutex, bool and pointer that used to live here gave by
// hand, without progress, cancellation or any memory of the last one.
const jobLinkTest = "linktest"

func (s *server) handleLinkTest(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// "What is happening, or what just happened" â€” the shape the old
		// struct could not express, because it kept one result and forgot it
		// the moment the next test started.
		job, ok := s.jobs.Latest(jobLinkTest)
		if !ok {
			writeJSON(w, map[string]any{"running": false})
			return
		}
		out := map[string]any{"running": job.State == control.Running, "name": job.Target}
		if res, isResult := control.ResultOf[*linkTestResult](job); isResult {
			out["result"] = res
		}
		if job.Err != "" {
			out["error"] = job.Err
		}
		writeJSON(w, out)

	case http.MethodPost:
		name := r.URL.Query().Get("name")
		t, ok := findTunnel(name)
		if !ok {
			http.Error(w, "unknown tunnel", http.StatusBadRequest)
			return
		}
		// The measurement is taken where the dialling happens.
		//
		// On this machine that is a client-role tunnel. A server-role one has
		// no address to probe from here â€” but its other half does, and when
		// that half is on a server this panel manages, the panel asks it
		// rather than declining. Refusing while holding a shell on the machine
		// that could answer is the shape this used to have.
		runOn := ""
		if can, why := manage.LinkTestable(t); !can {
			pair, paired := manage.PairFor(name)
			hub := s.nodes.Runner()
			switch {
			case t.Role == "client":
				// Datagram, or another reason no machine can help with.
				http.Error(w, why, http.StatusBadRequest)
				return
			case !paired:
				// Named in a header as well as in the sentence.
				//
				// The panel offers the fix where the refusal happened, and to do
				// that it has to recognise this one refusal among all of them.
				// Matching the words would be the same mistake as keying on
				// "not installed" was: the prose is written for a person, and
				// rewording it must not silently take the button away.
				w.Header().Set(fixHeader, fixLinkTunnel)
				http.Error(w, why+". Link this tunnel to the server holding its other "+
					"end and the panel can run it there.", http.StatusBadRequest)
				return
			case hub == nil || !hub.IsOnline(pair.Node):
				http.Error(w, why+", and "+pair.Node+", which holds the end that does, "+
					"could not be reached.", http.StatusBadGateway)
				return
			default:
				runOn = pair.Node
			}
		}

		peerName := ""
		if runOn != "" {
			if p, ok := manage.PairFor(name); ok {
				peerName = p.PeerName
			}
			if peerName == "" {
				peerName = name
			}
		}

		// The measurement outlives the request that asked for it, which is the
		// whole reason it is a job: a bad path takes longer to measure than a
		// good one, and the worst case â€” a dead peer â€” is longer than the
		// panel's write timeout.
		_, err := s.jobs.Start(r.Context(), jobLinkTest, name,
			func(ctx context.Context, p *control.Progress) (any, error) {
				var res linkTestResult
				if runOn == "" {
					p.Step("measuring from this server")
					res = manage.MeasureLink(t)
				} else {
					// Taken on the machine that dials, and labelled with it: a
					// latency figure without the place it was measured from is
					// a number about somebody else's path.
					p.Step("measuring from %s", runOn)
					if err := s.nodes.Runner().Call(runOn, node.OpLinkTest,
						node.NameRequest{Name: peerName}, &res); err != nil {
						res = linkTestResult{Name: name, Error: err.Error()}
					}
					res.Name, res.RanOn = name, runOn
				}
				noteJob(nil)
				return &res, nil
			})
		var busy control.ErrBusy
		if errors.As(err, &busy) {
			writeJSON(w, map[string]string{"status": "already running"})
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]string{"status": "started"})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// --- long-term history -------------------------------------------------------

// handleHistory serves the derived views of a tunnel's sampled history: speed
// over the last day, per-day totals for the week, and uptime percentages.
// The raw file stores cumulative counters; everything the chart needs is
// computed here so the page stays simple.
func (s *server) handleHistory(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		http.Error(w, "missing name", http.StatusBadRequest)
		return
	}
	f := tunhist.Load()
	h := f.Tunnels[name]
	if h == nil || len(h.Recent) < 2 {
		writeJSON(w, map[string]any{"collecting": true})
		return
	}

	// Speed series: bytes/second between consecutive 5-minute samples. A
	// counter that went backwards (a restore) yields no point, not nonsense.
	type pt struct {
		T   int64   `json:"t"`
		In  float64 `json:"in"`
		Out float64 `json:"out"`
	}
	var series []pt
	for i := 1; i < len(h.Recent); i++ {
		a, b := h.Recent[i-1], h.Recent[i]
		secs := float64(b.T - a.T)
		if secs <= 0 || b.In < a.In || b.Out < a.Out {
			continue
		}
		series = append(series, pt{T: b.T,
			In:  float64(b.In-a.In) / secs,
			Out: float64(b.Out-a.Out) / secs})
	}

	// Daily totals from the hourly buckets.
	//
	// A week by default, because that is what every existing caller draws. The
	// store keeps a month (tunhist.keepHourly is 720 hours), so a caller that
	// wants more can ask with ?days=; anything outside 1..30 is clamped rather
	// than refused, since a bad number here is worth a shorter chart, not an
	// error page.
	type day struct {
		Label string `json:"label"` // "Mon 21"
		In    uint64 `json:"in"`
		Out   uint64 `json:"out"`
	}
	span := 7
	if v, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && v > 0 {
		span = min(v, 30)
	}
	days := map[string]*day{}
	var order []string
	// The uptime figures below keep their own week-long window whatever the
	// chart asks for: uptime7d has to keep meaning seven days.
	weekAgo := time.Now().AddDate(0, 0, -7).Unix()
	from := time.Now().AddDate(0, 0, -span).Unix()
	for i := 1; i < len(h.Hourly); i++ {
		a, b := h.Hourly[i-1], h.Hourly[i]
		if b.T < from || b.In < a.In || b.Out < a.Out {
			continue
		}
		label := time.Unix(b.T, 0).Format("Mon 2")
		d := days[label]
		if d == nil {
			d = &day{Label: label}
			days[label] = d
			order = append(order, label)
		}
		d.In += b.In - a.In
		d.Out += b.Out - a.Out
	}
	dayList := make([]day, 0, len(order))
	for _, label := range order {
		dayList = append(dayList, *days[label])
	}

	// Uptime: the day from the 5-minute samples, the week from the hourly
	// up-counts â€” each computed from what was actually observed.
	up24 := -1.0
	if n := len(h.Recent); n > 0 {
		up := 0
		for _, s := range h.Recent {
			if s.Up {
				up++
			}
		}
		up24 = float64(up) / float64(n) * 100
	}
	up7 := -1.0
	var upN, n int
	for _, b := range h.Hourly {
		if b.T >= weekAgo {
			upN += b.UpN
			n += b.N
		}
	}
	if n > 0 {
		up7 = float64(upN) / float64(n) * 100
	}

	// When the configuration changed, so the chart can mark it.
	//
	// A speed chart with no idea what was done to the tunnel makes "did that
	// change help?" a matter of impression. With the moments marked it is a
	// line on a graph, which is the difference between tuning and superstition.
	// Only the ones inside the window the chart covers are sent.
	var changes []int64
	if len(series) > 0 {
		from := series[0].T
		for _, at := range manage.ConfigChangeTimes(name) {
			if at >= from {
				changes = append(changes, at)
			}
		}
	}

	writeJSON(w, map[string]any{
		"series": series, "days": dayList,
		"uptime24h": up24, "uptime7d": up7,
		"changes": changes,
	})
}

func findTunnel(name string) (manage.Tunnel, bool) {
	for _, t := range manage.List() {
		if t.Name == name {
			return t, true
		}
	}
	return manage.Tunnel{}, false
}

// What the panel can offer to do about a refusal.
//
// A refusal that has one specific remedy says so in a header, so the page can
// put that remedy in front of the operator instead of a sentence describing it.
// The sentence stays â€” it is what somebody reading a log or a curl sees.
const (
	fixHeader     = "X-Backpack-Fix"
	fixLinkTunnel = "link-tunnel"
)
