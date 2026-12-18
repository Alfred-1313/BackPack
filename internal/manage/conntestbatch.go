package manage

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A root coordinator holds the queue, while each group uses the ordinary
// paired test and its production config builders. No engine for a later group
// starts until both servers have finished the previous group's cleanup. Child
// links are encrypted with a key carried only by the operator's copied link.
const connTestMaxBatchSize = 128
const ctPhaseBatchQueued = "batch-queued"

type ctBatchCase struct{ Kind, Transport string }
type ctBatchInfo struct {
	Size    int              `json:"size"`
	Count   int              `json:"count"`
	Hosts   []string         `json:"hosts"`
	Catalog []ConnTestResult `json:"rows"`
}
type ctBatchSlot struct {
	Index     int    `json:"index"`
	Path      int    `json:"path"`
	Batch     int    `json:"batch"`
	Link      string `json:"link,omitempty"`
	Error     string `json:"error,omitempty"`
	ack       chan struct{}
	ackOnce   sync.Once
	cleanup   bool
	peerError string
	cancel    context.CancelFunc
}
type ctBatchAck struct {
	Index   int    `json:"index"`
	Cleanup bool   `json:"cleanup"`
	Error   string `json:"error,omitempty"`
	Stop    bool   `json:"stop,omitempty"`
}
type ctBatchSuite struct {
	suite           *ConnTestSuite
	root            *ConnTestIran
	options         ConnTestOptions
	groups          [][]ctBatchCase
	key             cipher.AEAD
	ctx             context.Context
	cancel          context.CancelFunc
	mu              sync.Mutex
	current         *ctBatchSlot
	acknowledged    map[int]bool
	child           *ConnTestIran
	started, closed bool
	done            chan struct{}
	closeOnce       sync.Once
}

// ConnTestBatchSize accepts an empty field (all selected transports together)
// or a whole-number group size. Keep request and terminal validation identical.
func ConnTestBatchSize(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > connTestMaxBatchSize {
		return 0, fmt.Errorf("transports per batch must be a whole number from 1 to %d; leave blank for all at once", connTestMaxBatchSize)
	}
	return n, nil
}

func ctBatchPlan(o ConnTestOptions) ([][]ctBatchCase, error) {
	if o.BatchSize < 0 || o.BatchSize > connTestMaxBatchSize {
		return nil, fmt.Errorf("transports per batch must be between 1 and %d, or 0 for all at once", connTestMaxBatchSize)
	}
	if o.BatchSize == 0 {
		return nil, nil
	}
	var cases []ctBatchCase
	add := func(kind, tr string) {
		if o.selected(kind, tr) {
			cases = append(cases, ctBatchCase{kind, tr})
		}
	}
	for _, tr := range connTestReverse {
		add("reverse", tr)
	}
	if o.Direct {
		for _, tr := range connTestDirect {
			add("direct", tr)
		}
	}
	if o.SpoofSrc != "" {
		add("spoof", ctSpoofToKharej)
		add("spoof", ctSpoofToIran)
	}
	if o.ExtraTransports {
		for _, c := range append(ctExtraCases(), ctDaggerCases()...) {
			add(c.kind, c.tr)
		}
	}
	var groups [][]ctBatchCase
	for len(cases) > 0 {
		n := min(o.BatchSize, len(cases))
		groups = append(groups, append([]ctBatchCase(nil), cases[:n]...))
		cases = cases[n:]
	}
	if len(groups) == 0 {
		return nil, errors.New("select at least one transport")
	}
	return groups, nil
}
func ctBatchOptions(o ConnTestOptions, group []ctBatchCase) ConnTestOptions {
	o.BatchSize = 0
	o.batchCases = make(map[string]bool, len(group))
	spoof := false
	for _, c := range group {
		o.batchCases[c.Kind+"/"+c.Transport] = true
		spoof = spoof || c.Kind == "spoof"
	}
	if !spoof {
		o.SpoofSrc = ""
	}
	return o
}
func ctBatchCatalog(groups [][]ctBatchCase, gaming ...bool) []ConnTestResult {
	var rows []ConnTestResult
	for i, group := range groups {
		for _, c := range group {
			game := len(gaming) > 0 && gaming[0] && c.Kind != "spoof"
			total := connTestSoak
			if game {
				total = ctGameSamples
			}
			rows = append(rows, ConnTestResult{Kind: c.Kind, Transport: c.Transport, Status: ctTesting, Phase: ctPhaseBatchQueued, Total: total, Gaming: game, Detail: fmt.Sprintf("waiting for batch %d of %d", i+1, len(groups))})
		}
	}
	return rows
}
func ctBatchShort(link ConnTestLink) string {
	secret, _ := base64.RawURLEncoding.DecodeString(link.Tok)
	pair, _ := base64.RawURLEncoding.DecodeString(link.pairKey)
	raw := []byte{4, byte(link.Coord >> 8), byte(link.Coord)}
	raw = append(raw, secret...)
	raw = append(raw, pair...)
	hosts, _ := json.Marshal(link.Batch.Hosts)
	raw = append(raw, hosts...)
	return connTestScheme + base64.RawURLEncoding.EncodeToString(raw)
}
func ctParseBatchAddr(raw []byte) (connTestAddr, error) {
	fail := func() (connTestAddr, error) {
		return connTestAddr{}, errors.New("the batched test link is damaged; copy it again")
	}
	if len(raw) <= connTestFixedLen+ctPairKeySize || len(raw) > 512 {
		return fail()
	}
	a := connTestAddr{Batch: true, Coord: int(raw[1])<<8 | int(raw[2]), Tok: base64.RawURLEncoding.EncodeToString(raw[3:connTestFixedLen]), PairKey: base64.RawURLEncoding.EncodeToString(raw[connTestFixedLen : connTestFixedLen+ctPairKeySize])}
	var hosts []string
	if a.Coord == 0 || json.Unmarshal(raw[connTestFixedLen+ctPairKeySize:], &hosts) != nil || len(hosts) < 1 || len(hosts) > 2 {
		return fail()
	}
	seen := map[string]bool{}
	for _, host := range hosts {
		ip := net.ParseIP(host)
		if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || seen[ctFamily(host)] {
			return fail()
		}
		seen[ctFamily(host)] = true
		route := a
		route.Host = ip.String()
		route.Routes = nil
		a.Routes = append(a.Routes, route)
	}
	a.Host = a.Routes[0].Host
	return a, nil
}

func startConnTestBatchedSuite(o ConnTestOptions, hosts []string) (*ConnTestSuite, string, error) {
	groups, err := ctBatchPlan(o)
	if err != nil {
		return nil, "", err
	}
	if len(groups) <= 1 {
		o.BatchSize = 0
		return StartConnTestSuite(o, hosts)
	}
	ctx := o.Context
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	workspace, err := ctNewWorkspace(os.TempDir())
	if err != nil {
		cancel()
		return nil, "", err
	}
	var pair [ctPairKeySize]byte
	if _, err = rand.Read(pair[:]); err != nil {
		workspace.close()
		cancel()
		return nil, "", err
	}
	keyText := base64.RawURLEncoding.EncodeToString(pair[:])
	key, _ := ctExtraCipher(keyText)
	used := map[int]bool{}
	port := ctPickPort(used, true)
	if port == 0 {
		workspace.close()
		cancel()
		return nil, "", errors.New("no free port for the batch coordinator")
	}
	coord, err := startCTCoordinator(port, ctNewSecret())
	if err != nil {
		workspace.close()
		cancel()
		return nil, "", err
	}
	o.Preset = strings.ToLower(strings.TrimSpace(o.Preset))
	switch o.Preset {
	case PresetBalance, PresetTurbo, PresetAggressive:
	default:
		o.Preset = PresetTurbo
	}
	o.ports = used
	root := &ConnTestIran{dir: workspace.dir, workspace: workspace, coord: coord, root: os.Geteuid() == 0}
	info := &ctBatchInfo{Size: o.BatchSize, Count: len(groups) * len(hosts), Hosts: append([]string(nil), hosts...), Catalog: ctBatchCatalog(groups, o.Gaming)}
	root.link = ConnTestLink{ID: randomToken(8), Host: hosts[0], Coord: port, Tok: coord.tok, pairKey: keyText, Preset: o.Preset, LatencyOnly: o.LatencyOnly, WatchStop: true, Batch: info}
	root.link.Until = time.Now().Add(connTestJoinWait + time.Duration(len(hosts))*ConnTestEstimate(o) + time.Duration(info.Count)*connTestSlack).Unix()
	for _, row := range info.Catalog {
		root.cases = append(root.cases, &connTestCase{kind: row.Kind, tr: row.Transport})
	}
	s := &ConnTestSuite{changed: make(chan struct{}, 1), tests: []*ConnTestIran{root}}
	for _, host := range hosts {
		s.paths = append(s.paths, ConnTestPath{Host: host, Family: ctFamily(host), State: "waiting", Rows: append([]ConnTestResult(nil), info.Catalog...), BatchSize: o.BatchSize, Batches: len(groups)})
	}
	m := &ctBatchSuite{suite: s, root: root, options: o, groups: groups, key: key, ctx: ctx, cancel: cancel, done: make(chan struct{}), acknowledged: map[int]bool{}}
	s.batch = m
	coord.mu.Lock()
	coord.batchAnswer, coord.routeUnavailable = m.answer, m.unavailable
	coord.mu.Unlock()
	coord.setConfig(ctConfig(root.link))
	return s, root.link.Short(), nil
}

func (m *ctBatchSuite) answer(f []string, from string) string {
	if f[0] == "hello" {
		return "batch-required"
	}
	if len(f) != 3 {
		return ""
	}
	switch f[0] {
	case "batch-join":
		var proof ctBatchAck
		if ctExtraOpen(m.key, "batch-join", f[2], &proof) != nil {
			return ""
		}
		m.root.coord.mu.Lock()
		if m.root.coord.peer == "" {
			m.root.coord.peer = strings.TrimPrefix(from, "::ffff:")
		}
		m.root.coord.mu.Unlock()
		m.root.coord.joinOne.Do(func() { close(m.root.coord.joined) })
		return "ok"
	case "batch-next":
		index, err := strconv.Atoi(f[2])
		if err != nil || index < 0 || index >= m.root.link.Batch.Count {
			return ""
		}
		m.mu.Lock()
		slot := m.current
		if slot == nil || slot.Index != index {
			m.mu.Unlock()
			return "wait"
		}
		copy := ctBatchSlot{Index: slot.Index, Path: slot.Path, Batch: slot.Batch, Link: slot.Link, Error: slot.Error}
		m.mu.Unlock()
		sealed, err := ctExtraSeal(m.key, "batch-next", &copy)
		if err != nil {
			return ""
		}
		return "batch " + sealed
	case "batch-ack":
		var ack ctBatchAck
		if ctExtraOpen(m.key, "batch-ack", f[2], &ack) != nil || len(ack.Error) > 200 {
			return ""
		}
		if ack.Stop {
			m.cancel()
			m.root.coord.stop()
			return "ok"
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.acknowledged[ack.Index] {
			return "ok"
		}
		slot := m.current
		if slot == nil || slot.Index != ack.Index {
			return ""
		}
		slot.ackOnce.Do(func() {
			slot.cleanup = ack.Cleanup
			slot.peerError = ack.Error
			if ack.Error != "" && slot.cancel != nil {
				slot.cancel()
			}
			m.acknowledged[ack.Index] = true
			close(slot.ack)
		})
		return "ok"
	}
	return ""
}

// Preflight reports arrive before the root join. One working family can
// release an unreachable family without turning control errors into timeouts.
func (m *ctBatchSuite) unavailable(i int) bool {
	m.suite.mu.Lock()
	defer m.suite.mu.Unlock()
	if i < 0 || i >= len(m.suite.paths) {
		return false
	}
	p := &m.suite.paths[i]
	if p.State == "unavailable" {
		return true
	}
	if p.State != "waiting" {
		return false
	}
	p.State, p.Error, p.Rows = "unavailable", "Kharej could not reach this IP path's coordinator; tunnel protocols were not measured", nil
	return true
}

func (m *ctBatchSuite) close() {
	m.cancel()
	m.root.coord.stop()
	m.mu.Lock()
	m.closed = true
	started := m.started
	m.mu.Unlock()
	if started {
		<-m.done
	}
	m.closeOnce.Do(func() { m.root.coord.close(); m.root.workspace.close() })
}
func ctBatchRowIndex(rows []ConnTestResult, kind, tr string) int {
	for i, r := range rows {
		if r.Kind == kind && r.Transport == tr {
			return i
		}
	}
	return -1
}
func (m *ctBatchSuite) run(parent context.Context, progress func([]ConnTestPath)) []ConnTestPath {
	m.mu.Lock()
	if m.closed || m.started {
		m.mu.Unlock()
		return m.suite.Paths()
	}
	m.started = true
	m.mu.Unlock()
	defer close(m.done)
	ctx, cancel := context.WithCancel(m.ctx)
	defer cancel()
	parentStop := context.AfterFunc(parent, cancel)
	defer parentStop()
	onStop := context.AfterFunc(ctx, m.root.coord.stop)
	defer onStop()
	var reportMu sync.Mutex
	report := func() {
		reportMu.Lock()
		defer reportMu.Unlock()
		if progress != nil {
			progress(m.suite.Paths())
		}
	}
	report()
	join := time.NewTimer(connTestJoinWait)
	defer join.Stop()
	select {
	case <-m.root.Joined():
	case <-ctx.Done():
	case <-join.C:
		m.suite.mu.Lock()
		for i := range m.suite.paths {
			if m.suite.paths[i].State == "waiting" {
				m.suite.paths[i].Error = "Kharej did not join this test before the deadline"
			}
		}
		m.suite.mu.Unlock()
		m.cancel()
	}
	for path := range m.suite.paths {
		if ctx.Err() != nil {
			break
		}
		m.suite.mu.Lock()
		p := &m.suite.paths[path]
		if p.State == "unavailable" {
			m.suite.mu.Unlock()
			report()
			continue
		}
		p.State, p.Started = "running", time.Now().Unix()
		m.suite.mu.Unlock()
		report()
		for batch, group := range m.groups {
			if ctx.Err() != nil {
				break
			}
			m.suite.mu.Lock()
			m.suite.paths[path].Batch = batch + 1
			for _, item := range group {
				i := ctBatchRowIndex(m.suite.paths[path].Rows, item.Kind, item.Transport)
				m.suite.paths[path].Rows[i].Phase = ctPhaseTransportSetup
				m.suite.paths[path].Rows[i].Detail = fmt.Sprintf("preparing batch %d of %d", batch+1, len(m.groups))
			}
			m.suite.mu.Unlock()
			report()
			childCtx, childCancel := context.WithCancel(ctx)
			options := ctBatchOptions(m.options, group)
			options.Context, options.Host = childCtx, m.suite.paths[path].Host
			child, link, err := StartConnTestIran(options)
			slot := &ctBatchSlot{Index: path*len(m.groups) + batch, Path: path, Batch: batch + 1, Link: link, ack: make(chan struct{}), cancel: childCancel}
			if err != nil {
				slot.Error = ctExtraError(err)
			}
			m.mu.Lock()
			m.current, m.child = slot, child
			m.mu.Unlock()
			merge := func(row ConnTestResult) {
				m.suite.mu.Lock()
				i := ctBatchRowIndex(m.suite.paths[path].Rows, row.Kind, row.Transport)
				if i >= 0 {
					m.suite.paths[path].Rows[i] = row
				}
				m.suite.mu.Unlock()
				report()
			}
			if child == nil {
				for _, item := range group {
					merge(ConnTestResult{Kind: item.Kind, Transport: item.Transport, Status: ctDown, Failure: ctFailureSetup, Detail: "Iran setup: " + slot.Error, Total: connTestSoak})
				}
			} else {
				wait := time.NewTimer(connTestJoinWait)
				select {
				case <-child.Joined():
				case <-slot.ack:
				case <-ctx.Done():
				case <-wait.C:
				}
				wait.Stop()
				select {
				case <-child.Joined():
					m.suite.mu.Lock()
					m.suite.paths[path].Kharej = child.Kharej()
					m.suite.mu.Unlock()
					child.Run(childCtx, func(_ int, row ConnTestResult) { merge(row) })
					m.suite.mu.Lock()
					best := child.Best()
					old := m.suite.paths[path].Best
					if old.Transport == "" || best.Transport != "" && (ctBetterGamingBest(best, old) || !best.Gaming && (best.Mbps > old.Mbps || best.Mbps == old.Mbps && best.RTTms < old.RTTms)) {
						m.suite.paths[path].Best = best
					}
					m.suite.mu.Unlock()
				default:
					for _, item := range group {
						status, failure, detail := ctDown, ctFailureSetup, "Kharej did not join this batch"
						if ctx.Err() != nil {
							status, failure, detail = ctStopped, "", "test stopped before this batch joined"
						}
						merge(ConnTestResult{Kind: item.Kind, Transport: item.Transport, Status: status, Failure: failure, Detail: detail, Total: connTestSoak})
					}
				}

			}
			// This acknowledgement is sent only after the peer's run and all cleanup
			// defers return. The next group cannot overlap either side of this one.
			if ctx.Err() == nil {
				ackWait := time.NewTimer(connTestSlack)
				select {
				case <-slot.ack:
				case <-ctx.Done():
				case <-ackWait.C:
					m.suite.mu.Lock()
					m.suite.paths[path].Error = "Kharej did not confirm batch cleanup; later batches were not started"
					m.suite.mu.Unlock()
					m.cancel()
				}
				ackWait.Stop()
			}
			if ctx.Err() != nil && child != nil {
				child.coord.stop()
				select {
				case <-child.Fetched():
				case <-time.After(5 * time.Second):
				}
			}
			if child != nil {
				child.Close()
				if _, statErr := os.Lstat(child.dir); !errors.Is(statErr, os.ErrNotExist) {
					m.suite.mu.Lock()
					m.suite.paths[path].Error = "Temporary batch files could not be removed; later batches were not started"
					m.suite.mu.Unlock()
					m.cancel()
				}
			}
			childCancel()
			m.mu.Lock()
			m.child = nil
			m.mu.Unlock()
			if ctx.Err() == nil && (!slot.cleanup || slot.peerError != "") {
				// A peer control/setup failure is not evidence that the protocols time out.
				for _, item := range group {
					m.suite.mu.Lock()
					i := ctBatchRowIndex(m.suite.paths[path].Rows, item.Kind, item.Transport)
					r := m.suite.paths[path].Rows[i]
					m.suite.mu.Unlock()
					if r.Status != ctOK {
						r.Status, r.Phase, r.Failure, r.Detail = ctDown, "", ctFailureSetup, "Kharej setup: "+slot.peerError
						merge(r)
					}
				}
				if !slot.cleanup {
					m.suite.mu.Lock()
					m.suite.paths[path].Error = "Kharej batch cleanup failed; later batches were not started: " + slot.peerError
					m.suite.mu.Unlock()
					m.cancel()
				}
			}
			m.suite.mu.Lock()
			unclean := false
			for _, item := range group {
				i := ctBatchRowIndex(m.suite.paths[path].Rows, item.Kind, item.Transport)
				unclean = unclean || strings.Contains(m.suite.paths[path].Rows[i].Detail, ctCleanupUnconfirmed)
			}
			m.suite.mu.Unlock()
			if unclean {
				m.cancel()
			}
		}
		m.suite.mu.Lock()
		if ctx.Err() == nil {
			m.suite.paths[path].State = "done"
		}
		m.suite.mu.Unlock()
		report()
	}
	if ctx.Err() != nil {
		m.root.coord.stop()
		m.suite.mu.Lock()
		for i := range m.suite.paths {
			if m.suite.paths[i].State != "done" {
				m.suite.paths[i].State = "stopped"
				for j, r := range m.suite.paths[i].Rows {
					if r.Status == ctTesting {
						r.Status, r.Phase, r.Detail = ctStopped, "", "test stopped before this batch completed"
						m.suite.paths[i].Rows[j] = r
					}
				}
			}
		}
		m.suite.mu.Unlock()
		report()
	} else {
		paths := m.suite.Paths()
		var rows []ConnTestResult
		for _, p := range paths {
			rows = append(rows, p.Rows...)
		}
		m.root.coord.publish(rows, ConnTestSuiteBest(paths))
		select {
		case <-m.root.Fetched():
		case <-ctx.Done():
		case <-time.After(30 * time.Second):
		}
	}
	return m.suite.Paths()
}

// The child worker keeps using the production test setup path. This adapter
// only observes cleanup so it can enforce a barrier before requesting a group.
type ctBatchOutput struct {
	out          io.Writer
	mu           sync.Mutex
	cleanupError string
}

func (w *ctBatchOutput) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "Temporary transport cleanup:") {
		w.mu.Lock()
		w.cleanupError = "temporary transport cleanup failed"
		w.mu.Unlock()
	}
	return w.out.Write(p)
}
func (w *ctBatchOutput) configureTest(link ConnTestLink) {
	if d, ok := w.out.(interface{ configureTest(ConnTestLink) }); ok {
		d.configureTest(link)
	}
}
func (w *ctBatchOutput) testStopping(reason string) { ctDisplayStopping(w.out, reason) }
func (w *ctBatchOutput) testCleanup(err error) {
	if err != nil {
		w.mu.Lock()
		w.cleanupError = ctExtraError(err)
		w.mu.Unlock()
	}
	if d, ok := w.out.(interface{ testCleanup(error) }); ok {
		d.testCleanup(err)
	}
}
func (w *ctBatchOutput) cleanup() string { w.mu.Lock(); defer w.mu.Unlock(); return w.cleanupError }

func ctBatchSendAck(ctx context.Context, a connTestAddr, key cipher.AEAD, ack ctBatchAck) error {
	sealed, err := ctExtraSeal(key, "batch-ack", ack)
	if err != nil {
		return err
	}
	for {
		reply, err := ctAskContext(ctx, a.Host, a.Coord, "batch-ack "+a.Tok+" "+sealed)
		if err == nil && reply == "ok" {
			return nil
		}
		if reply == "stopped" {
			return errConnTestStopped
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ctSleep(ctx, 250*time.Millisecond)
	}
}
func runConnTestBatchesKharej(ctx context.Context, a connTestAddr, out io.Writer, progress func(int, ConnTestPath)) ([]ConnTestPath, error) {
	key, err := ctExtraCipher(a.PairKey)
	if err != nil {
		return nil, err
	}
	routes := a.Routes
	if len(routes) == 0 {
		routes = []connTestAddr{a}
	}
	var root ConnTestLink
	var routeErrors []string
	first := -1
	for i, route := range routes {
		check, cancel := context.WithTimeout(ctx, connTestPathCheckWait)
		candidate, fetchErr := fetchConnTestLink(check, route)
		cancel()
		detail := ""
		if fetchErr != nil {
			detail = fetchErr.Error()
		} else if first < 0 {
			a, root, first = route, candidate, i
		}
		routeErrors = append(routeErrors, detail)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if first < 0 {
		return nil, errors.New("the test coordinator is unreachable on all selected IP paths")
	}
	info := root.Batch
	if info == nil || info.Size < 1 || info.Size > connTestMaxBatchSize || info.Count < 1 || len(info.Hosts) < 1 || len(info.Hosts) > 2 || len(info.Catalog) < 1 || len(info.Catalog) > 256 {
		return nil, errors.New("invalid batch settings from Iran")
	}
	groups := (len(info.Catalog) + info.Size - 1) / info.Size
	if info.Count != groups*len(info.Hosts) {
		return nil, errors.New("invalid number of test batches")
	}
	finished := false
	defer func() {
		if !finished {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = ctBatchSendAck(cleanup, a, key, ctBatchAck{Index: -1, Stop: true})
		}
	}()
	ctx, cancel := context.WithDeadline(ctx, time.Unix(root.Until, 0))
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go ctWatchCoordinator(ctx, root, stop)
	if len(info.Hosts) != len(routes) {
		return nil, errors.New("batch IP paths do not match the setup link")
	}
	for i, detail := range routeErrors {
		if detail == "" {
			continue
		}
		for {
			reply, askErr := ctAskContext(ctx, a.Host, a.Coord, fmt.Sprintf("unavailable %s %d", a.Tok, i))
			if askErr == nil && reply == "ok" {
				break
			}
			if ctx.Err() != nil {
				return nil, context.Cause(ctx)
			}
			ctSleep(ctx, 250*time.Millisecond)
		}
	}
	join, _ := ctExtraSeal(key, "batch-join", ctBatchAck{})
	for {
		reply, err := ctAskContext(ctx, a.Host, a.Coord, "batch-join "+a.Tok+" "+join)
		if err == nil && reply == "ok" {
			break
		}
		if reply == "stopped" {
			return nil, errConnTestStopped
		}
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		ctSleep(ctx, 250*time.Millisecond)
	}
	paths := make([]ConnTestPath, len(info.Hosts))
	for i, host := range info.Hosts {
		paths[i] = ConnTestPath{Host: host, Family: ctFamily(host), State: "waiting", Rows: append([]ConnTestResult(nil), info.Catalog...), BatchSize: info.Size, Batches: groups}
		if routeErrors[i] != "" {
			paths[i].State, paths[i].Error, paths[i].Rows = "unavailable", routeErrors[i], nil
		}
	}
	emit := func(i int) {
		if progress != nil {
			p := paths[i]
			p.Rows = append([]ConnTestResult(nil), p.Rows...)
			progress(i, p)
		}
	}
	defer func() {
		if !finished {
			for i := range paths {
				if paths[i].State != "done" && paths[i].State != "unavailable" {
					paths[i].State = "stopped"
					for j := range paths[i].Rows {
						r := &paths[i].Rows[j]
						if r.Status == ctTesting {
							r.Status, r.Phase, r.Detail = ctStopped, "", "test stopped before this batch completed"
						}
					}
					emit(i)
				}
			}
		}
	}()
	for index := 0; index < info.Count; index++ {
		if path := index / groups; paths[path].State == "unavailable" {
			emit(path)
			index = (path+1)*groups - 1
			continue
		}
		var slot ctBatchSlot
		for {
			reply, askErr := ctAskContext(ctx, a.Host, a.Coord, "batch-next "+a.Tok+" "+strconv.Itoa(index))
			if reply == "stopped" {
				return paths, errConnTestStopped
			}
			if askErr == nil && strings.HasPrefix(reply, "batch ") {
				if err := ctExtraOpen(key, "batch-next", strings.TrimPrefix(reply, "batch "), &slot); err != nil {
					return paths, err
				}
				break
			}
			if ctx.Err() != nil {
				return paths, context.Cause(ctx)
			}
			ctSleep(ctx, 250*time.Millisecond)
		}
		if slot.Index != index || slot.Path != index/groups || slot.Path >= len(paths) || slot.Batch != index%groups+1 {
			return paths, errors.New("out-of-order test batch from Iran")
		}
		path := slot.Path
		paths[path].State, paths[path].Batch = "running", slot.Batch
		start := (slot.Batch - 1) * info.Size
		for i := start; i < min(start+info.Size, len(info.Catalog)); i++ {
			paths[path].Rows[i].Phase = ctPhaseTransportSetup
			paths[path].Rows[i].Detail = fmt.Sprintf("preparing batch %d of %d", slot.Batch, groups)
		}
		if paths[path].Started == 0 {
			paths[path].Started = time.Now().Unix()
		}
		fmt.Fprintf(out, "Batch %d/%d / %s: up to %d transports together\n", index+1, info.Count, paths[path].Host, info.Size)
		emit(path)
		adapter := &ctBatchOutput{out: out}
		var rows []ConnTestResult
		var best ConnTestBest
		var runErr error
		if slot.Error == "" {
			rows, best, runErr = RunConnTestKharej(ctx, slot.Link, adapter, func(rows []ConnTestResult) {
				for _, r := range rows {
					i := ctBatchRowIndex(paths[path].Rows, r.Kind, r.Transport)
					if i >= 0 {
						paths[path].Rows[i] = r
					}
				}
				emit(path)
			})
		} else {
			start := (slot.Batch - 1) * info.Size
			for _, r := range info.Catalog[start:min(start+info.Size, len(info.Catalog))] {
				r.Status, r.Phase, r.Failure, r.Detail = ctDown, "", ctFailureSetup, "Iran setup: "+slot.Error
				rows = append(rows, r)
			}
		}
		for _, r := range rows {
			i := ctBatchRowIndex(paths[path].Rows, r.Kind, r.Transport)
			if i >= 0 {
				paths[path].Rows[i] = r
			}
		}
		if runErr != nil && ctx.Err() == nil && !errors.Is(runErr, errConnTestStopped) {
			for i := start; i < min(start+info.Size, len(info.Catalog)); i++ {
				r := &paths[path].Rows[i]
				if r.Status != ctOK {
					r.Status, r.Phase, r.Failure, r.Detail = ctDown, "", ctFailureSetup, "Kharej setup: "+ctExtraError(runErr)
				}
			}
		}
		if best.Transport != "" && (paths[path].Best.Transport == "" || ctBetterGamingBest(best, paths[path].Best) || !best.Gaming && (best.Mbps > paths[path].Best.Mbps || best.Mbps == paths[path].Best.Mbps && best.RTTms < paths[path].Best.RTTms)) {
			paths[path].Best = best
		}
		if ctx.Err() != nil || errors.Is(runErr, errConnTestStopped) {
			paths[path].State = "stopped"
			emit(path)
			if cause := context.Cause(ctx); cause != nil {
				return paths, cause
			}
			return paths, runErr
		}
		ack := ctBatchAck{Index: index, Cleanup: adapter.cleanup() == ""}
		if runErr != nil {
			ack.Error = ctTerminalClip(ctExtraError(runErr), 160)
		}
		if !ack.Cleanup {
			ack.Error = ctTerminalClip(adapter.cleanup(), 160)
		}
		if err := ctBatchSendAck(ctx, a, key, ack); err != nil {
			return paths, err
		}
		if !ack.Cleanup {
			paths[path].State = "stopped"
			emit(path)
			return paths, errors.New("batch cleanup failed; later batches were not started")
		}
		if slot.Batch == groups {
			paths[path].State = "done"
		}
		emit(path)
	}
	// Keep the root coordinator alive until the aggregated verdict is delivered.
	for {
		reply, askErr := ctAskContext(ctx, a.Host, a.Coord, "result "+a.Tok)
		if reply == "stopped" {
			return paths, errConnTestStopped
		}
		if askErr == nil && strings.HasPrefix(reply, "done ") {
			finished = true
			return paths, nil
		}
		if ctx.Err() != nil {
			return paths, context.Cause(ctx)
		}
		ctSleep(ctx, 250*time.Millisecond)
	}
}
