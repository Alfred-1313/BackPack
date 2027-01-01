package manage

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/spooftest"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/tunnel/naive"
	"github.com/backpack/backpack/internal/udppadder"
	"github.com/backpack/backpack/internal/utils/network"
	"github.com/backpack/backpack/internal/xraycore"
	"github.com/sirupsen/logrus"
	"golang.org/x/net/proxy"
)

// Connection Test: which transports survive the path between two servers.
//
// Reported from the field: a reverse tunnel between one Iran server and one
// kharej came up and fell over every seventeen seconds. Nothing in either
// configuration was wrong. The path let every new flow carry three to five
// packets and then dropped it — TCP, UDP, TLS and plain HTTP alike — and the
// only way to find that out was a round of hand-written Python on both
// machines. Which transport, if any, survives a given pair of servers is a
// property of the route, not of the program, and the only honest way to know
// is to run each one across it.
//
// So this runs them. The Iran side starts a real engine for every transport,
// on free ports, with throwaway configs, and prints a link. The kharej, given
// the link, builds its own end of each one the way `link apply` builds a real
// tunnel and starts them too. Then the Iran side pushes traffic through every
// tunnel — an echo a second for a minute, and a bulk transfer at the end — and
// reports which carried it all, which dropped, and which never came up. Both
// sides print the table, and nothing is left behind: no unit, no config under
// /etc/backpack, no rule once the engines have stopped.
//
// The Iran side is the judge because it is where users arrive: every tunnel,
// reverse or direct, is used from there. The kharej hears the verdict through
// a small coordinator on the Iran server — one short exchange per question, so
// a path that cuts flows after a few packets still carries it — which is also
// how the Iran side learns the kharej's address for the direct tunnels, whose
// Iran end dials out.

// connTestKind marks a test link. A setup link is "reverse" or "direct".
const connTestKind = "test"

// The paired IPv4 carrier is tested as a full Direct tunnel. SpoofSrc
// controls the independent legacy one-way delivery check.
var (
	connTestReverse = []string{"tcp", "tcpmux", "stealth", "pck", "ws", "wss", "wsmux", "wssmux", "kcp", "quic", "udp", "udp-padder", "xdi", "naive", "anytls", "xhttp", "reality", "sudoku", "ledger", "tide", "chameleon", ctStripe}
	// GRE follows the address family of the path.
	connTestDirect = []string{
		l3.CarrierPck, l3.CarrierXdi, ctXdiFEC, "sni", l3.CarrierGRE,
		l3.CarrierGRETAP, l3.CarrierL2TPv3, l3.CarrierEasyTier, l3.CarrierWaterWall, l3.CarrierSpoof,
	}
)

// ctXdiFEC is xdi with error correction, tested beside plain xdi: on a path
// that loses packets the two can be an order of magnitude apart, and which
// way the path goes is what the test is for. Only the test names it; the
// tunnel it stands for is an xdi one with FEC on (see ctDirectCarrier).
const ctXdiFEC = "xdi+fec"

// ctStripe is tcpmux with stripe on, tested beside plain tcpmux: on a path
// that throttles each flow or loses packets the two can be far apart, and
// which way the path goes is what the test is for. Only the test names it.
const ctStripe = "tcpmux+stripe"

// ctTestName is the name the test gives the tunnel a link sets up: its
// transport, or ctStripe for tcpmux with stripe on.
func ctTestName(l ShareLink) string {
	if l.Tr == "tcpmux" && l.Speed == config.SpeedStripe {
		return ctStripe
	}
	return l.Tr
}

// ctDirectCarrier is the carrier a direct test case builds.
func ctDirectCarrier(tr string) string {
	if tr == ctXdiFEC {
		return l3.CarrierXdi
	}
	return tr
}

// connTestNeedsRoot is a reverse transport that builds its own packets: pck,
// udp-padder, and xdi on its raw ICMP socket.
func connTestNeedsRoot(tr string) bool { return tr == "pck" || tr == "udp-padder" || tr == "xdi" }

// Variables rather than constants so a test can run the whole thing in
// seconds.
var (
	// connTestJoinWait is how long the Iran side waits for the kharej.
	connTestJoinWait = 15 * time.Minute
	// connTestConnectWait is how long a tunnel has to carry its first echo.
	connTestConnectWait = 60 * time.Second
	// connTestSoak is how many one-second echoes a tunnel must carry. Long
	// enough for a path that cuts flows after a few seconds to show it.
	connTestSoak = 60
	// connTestSlack is how long past its schedule the kharej keeps waiting
	// for the verdict before it stops on its own.
	connTestSlack    = 5 * time.Minute
	connTestStopWait = 8 * time.Second
)

// connTestBinary is the engine to run; a variable so a test can point it at a
// built binary rather than at the test itself.
var connTestBinary = os.Executable

var errConnTestStopped = errors.New("the Iran server stopped this connection test")

// Use the same managed helper binaries as the setup wizard. Missing managed
// cores are prepared before setup; an install failure is never a path timeout.
var connTestHelperBinary = func(tool string) (string, error) {
	path := managedHelperPath(tool)
	info, err := os.Stat(xraycore.Resolve(path))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return "", helperMissing(tool, path)
	}
	return path, nil
}

// ConnTestLink is everything the kharej needs to build its end of every
// tunnel under test, and to find the Iran side's coordinator.
type ConnTestLink struct {
	SpoofDirections []string     `json:"spoofDirections,omitempty"`
	Batch           *ctBatchInfo `json:"batch,omitempty"`
	pairKey         string       // shared only by the copied link, never by ctConfig
	V               int          `json:"v"`
	Kind            string       `json:"k"` // always connTestKind
	ID              string       `json:"id"`
	Host            string       `json:"h"`  // the Iran server's address
	Coord           int          `json:"c"`  // the coordinator's port, TCP and UDP
	Tok             string       `json:"t"`  // the coordinator's secret
	TCP             int          `json:"te"` // kharej: the TCP echo reverse tunnels forward to
	UDP             int          `json:"ue"` // kharej: the UDP echo the udp transport forwards to
	L3              int          `json:"le"` // kharej: the TCP echo on each direct tunnel's address
	Until           int64        `json:"u"`  // unix seconds: the kharej stops by then whatever happens
	// Preset is the performance preset every tunnel under test was built
	// with, for the kharej's report; each case carries it too.
	Preset string `json:"pr,omitempty"`
	// New peers may choose a direct listener port on the machine that binds it.
	// An older peer keeps the port picked on Iran, as before.
	DirectPorts   bool              `json:"dp,omitempty"`
	ParallelExtra bool              `json:"xp,omitempty"`
	ParallelSetup bool              `json:"xs,omitempty"`
	ExtraFailures bool              `json:"xf,omitempty"` // report a helper that exits after peer setup
	WatchStop     bool              `json:"ws,omitempty"`
	LatencyOnly   bool              `json:"lo,omitempty"`
	CoreVersions  map[string]string `json:"cv,omitempty"`
	// The spoofing check: the forged source, and the UDP port each side's
	// receiver counts probes on. Empty SpoofSrc is no check.
	SpoofSrc string `json:"ss,omitempty"`
	SpoofK   int    `json:"sk,omitempty"` // the kharej's receiver
	SpoofI   int    `json:"si,omitempty"` // the Iran server's receiver
	SpoofN   int    `json:"sn,omitempty"` // probes each way
	// Older peers read only SpoofSrc and start immediately after joining.
	StagedSpoofSource string `json:"sss,omitempty"`
	// Cases are the setup links of the tunnels under test, exactly as the
	// wizard would print them, so the kharej builds each one by the path a
	// real tunnel takes.
	Cases []ShareLink `json:"x"`
}

// The link the operator copies is only where the Iran side's coordinator is
// and the test's secret: backpack://t. and some twenty-seven characters. The
// rest — every tunnel's settings — the kharej asks the coordinator for (see
// ctConfig), and every tunnel's token is derived from the secret rather than
// carried, which is what keeps that answer inside one packet: a path that cuts
// a flow after a few packets still carries it.
//
// The body is base64url of: version (1), port (2, big endian), secret (12),
// then the host — 4 bytes for an IPv4 address, or the name as text.
const (
	connTestScheme   = shareScheme + "t."
	connTestSecret   = 12
	connTestLinkVer  = 1
	connTestFixedLen = 1 + 2 + connTestSecret
)

// Short is the link to copy.
func (l ConnTestLink) Short() string {
	if l.Batch != nil {
		return ctBatchShort(l)
	}
	secret, _ := base64.RawURLEncoding.DecodeString(l.Tok)
	b := []byte{connTestLinkVer, byte(l.Coord >> 8), byte(l.Coord)}
	b = append(b, secret...)
	if pairKey, err := base64.RawURLEncoding.DecodeString(l.pairKey); err == nil && len(pairKey) == ctPairKeySize {
		b[0] = 3
		b = append(b, pairKey...)
	}
	if ip := net.ParseIP(l.Host).To4(); ip != nil {
		b = append(b, ip...)
	} else {
		host := l.Host
		// V1 reserves a four-byte tail for compact IPv4. Expand short IPv6
		// literals such as ::10 so old readers cannot mistake them for IPv4.
		if ip, err := netip.ParseAddr(host); err == nil && len(host) == 4 {
			host = ip.StringExpanded()
		}
		b = append(b, host...)
	}
	return connTestScheme + base64.RawURLEncoding.EncodeToString(b)
}

// connTestAddr is what a copied link says: where to ask, and the secret.
type connTestAddr struct {
	Batch   bool `json:"-"`
	Host    string
	Coord   int
	Tok     string
	PairKey string         `json:"pk,omitempty"`
	Routes  []connTestAddr `json:"-"`
	Error   string         `json:"error,omitempty"`
}

// parseConnTestLink reads a copied test link, wherever it sits in what was
// pasted.
func parseConnTestLink(s string) (connTestAddr, error) {
	s = FindSetupLink(s)
	if !strings.HasPrefix(s, connTestScheme) {
		return connTestAddr{}, fmt.Errorf("that is not a Backpack connection-test link — it begins with %s", connTestScheme)
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, connTestScheme))
	if err != nil || len(b) <= connTestFixedLen || (b[0] != connTestLinkVer && b[0] != 2 && b[0] != 3 && b[0] != 4) {
		return connTestAddr{}, fmt.Errorf("the test link is damaged or cut short — copy all of it again")
	}
	if b[0] == 4 {
		return ctParseBatchAddr(b)
	}
	if b[0] == 2 {
		return ctParseSuiteLink(b[1:])
	}
	a := connTestAddr{
		Coord: int(b[1])<<8 | int(b[2]),
		Tok:   base64.RawURLEncoding.EncodeToString(b[3:connTestFixedLen]),
	}
	host := b[connTestFixedLen:]
	if b[0] == 3 {
		if len(host) <= ctPairKeySize {
			return connTestAddr{}, errors.New("the paired test link is cut short")
		}
		a.PairKey = base64.RawURLEncoding.EncodeToString(host[:ctPairKeySize])
		host = host[ctPairKeySize:]
	}
	if len(host) == 4 {
		a.Host = net.IP(host).String()
	} else {
		a.Host = string(host)
		if ip := net.ParseIP(a.Host); ip != nil {
			a.Host = ip.String()
		}
	}
	if a.Coord == 0 || a.Host == "" {
		return connTestAddr{}, fmt.Errorf("the test link is damaged or cut short — copy all of it again")
	}
	return a, nil
}

// IsConnTestLink reports whether s holds a connection-test link rather than a
// setup link.
func IsConnTestLink(s string) bool {
	_, err := parseConnTestLink(s)
	return err == nil
}

// ctNewSecret is a test's secret, as the link and the coordinator carry it.
func ctNewSecret() string {
	b := make([]byte, connTestSecret)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ctCaseToken is one tunnel's token, derived from the test's secret so that
// neither the link nor the coordinator's answer has to carry it.
func ctCaseToken(secret, kind, tr string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("backpack-conntest/" + kind + "/" + tr))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

// ctConfig is the coordinator's answer to "config": the whole test, less the
// tokens the kharej derives for itself.
func ctConfig(l ConnTestLink) string {
	l.V, l.Kind = 1, connTestKind
	l.StagedSpoofSource, l.SpoofSrc = l.SpoofSrc, ""
	l.Cases = append([]ShareLink(nil), l.Cases...)
	for i := range l.Cases {
		l.Cases[i].Tok = ""
		// Reverse clients never use Iran's forwarded port mappings, and cases
		// share the top-level host/preset; omitting those keeps the payload
		// inside a single packet.
		if l.Cases[i].Kind == "reverse" {
			l.Cases[i].Ports = ""
		}
		if l.Cases[i].Host != "" && l.Cases[i].Host == l.Host {
			l.Cases[i].Host = ""
		}
		if l.Cases[i].Preset != "" && l.Cases[i].Preset == l.Preset {
			l.Cases[i].Preset = ""
		}
	}
	raw, _ := json.Marshal(l)
	return gzipB64(raw)
}

// fetchConnTestLink asks the Iran side's coordinator for the test a copied
// link names, and fills in each tunnel's token.
func fetchConnTestLink(ctx context.Context, a connTestAddr) (ConnTestLink, error) {
	var out ConnTestLink
	for {
		reply, err := ctAskContext(ctx, a.Host, a.Coord, "config "+a.Tok)
		if err == nil && reply == "stopped" {
			return out, errConnTestStopped
		}
		if err == nil && strings.HasPrefix(reply, "config ") {
			raw, err := unGzipB64(strings.TrimPrefix(reply, "config "))
			if err != nil || json.Unmarshal(raw, &out) != nil || out.Kind != connTestKind {
				return out, fmt.Errorf("the test settings from the Iran server arrived damaged — try again")
			}
			out.Host, out.Coord, out.Tok = a.Host, a.Coord, a.Tok
			out.pairKey = a.PairKey
			for i := range out.Cases {
				out.Cases[i].Tok = ctCaseToken(a.Tok, out.Cases[i].Kind, ctTestName(out.Cases[i]))
				if out.Cases[i].Host == "" {
					out.Cases[i].Host = out.Host
				}
				if out.Cases[i].Preset == "" {
					out.Cases[i].Preset = out.Preset
				}
			}
			return out, nil
		}
		if ctx.Err() != nil {
			return out, ctCoordinatorFailure(a.Host, a.Coord)
		}
		ctSleep(ctx, 3*time.Second)
	}
}

// The coordinator uses ordinary TCP/UDP sockets. Failure to reach it cannot
// establish whether ICMP or the raw carriers pass the same path.
func ctCoordinatorFailure(host string, port int) error {
	return fmt.Errorf("the Iran server's test coordinator (%s port %d, TCP/UDP) did not answer. "+
		"Check the address, control port and that the Iran test is still open. "+
		"Tunnel protocols have not been measured; ICMP/raw carriers may still work. "+
		"On an ICMP-only path, try a Direct xDi tunnel separately", host, port)
}

func gzipB64(raw []byte) string {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	return base64.RawURLEncoding.EncodeToString(buf.Bytes())
}

func unGzipB64(s string) ([]byte, error) {
	gz, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(io.LimitReader(zr, 256<<10))
}

// ConnTestResult is one tunnel's verdict.
type ConnTestResult struct {
	Gaming     bool    `json:"gaming,omitempty"`
	JitterMs   int     `json:"jitter_ms,omitempty"`
	WorstMs    int     `json:"worst_ms,omitempty"`
	Kind       string  `json:"k"` // "reverse" or "direct"
	Transport  string  `json:"t"`
	Status     string  `json:"s"` // ok, unstable, down, skipped
	Failure    string  `json:"failure,omitempty"`
	Detail     string  `json:"d,omitempty"`
	Connect    float64 `json:"c,omitempty"` // seconds to the first echo
	OK         int     `json:"o"`           // echoes that came back
	Tried      int     `json:"n"`           // echoes sent
	RTTms      int     `json:"r,omitempty"`
	Mbps       float64 `json:"m,omitempty"`
	UploadMbps float64 `json:"upload_mbps,omitempty"`
	// PeakMbps and UploadPeakMbps are the most the tunnel carried over any
	// one second of the speed test, with up to sixteen connections loading
	// it: the maximum it can be got to move. Mbps and UploadMbps are the
	// sustained rate of the better stage.
	PeakMbps       float64 `json:"peak_mbps,omitempty"`
	UploadPeakMbps float64 `json:"upload_peak_mbps,omitempty"`
	// SpeedStreams is how many connections the download figure came from.
	SpeedStreams int    `json:"speed_streams,omitempty"`
	SpeedStable  bool   `json:"speed_stable,omitempty"`
	Phase        string `json:"phase,omitempty"`
	HTTPSProbe   string `json:"https_probe,omitempty"` // independent TCP/TLS preflight, never a tunnel verdict
	TestPort     int    `json:"test_port,omitempty"`
	// Total is how many echoes the test sends each tunnel.
	Total int `json:"z,omitempty"`
}

// Result statuses.
const (
	ctTesting  = "testing" // still running
	ctOK       = "ok"
	ctUnstable = "unstable"
	ctDown     = "down"
	ctSkipped  = "skipped"
	ctStopped  = "stopped"
)

const ctPhaseStageQueued = "stage-queued"

const (
	ctFailureTimeout = "timeout"
	ctFailureSetup   = "setup"
	ctFailureCore    = "missing-core"
)

var ctTestKinds = [...]string{"reverse", "direct", "spoof"}

// ctNeedsV2Note is what a direct PCK or GRE row that never came up adds: both
// are new in v2.0.0 (PCK's wire changed then, GRE did not exist), and a kharej
// on an older release takes part in everything else, so these two rows are all
// that shows it. Nothing on the wire says which release the kharej runs.
func ctNeedsV2Note(kind, tr string) string {
	if kind != "direct" {
		return ""
	}
	switch tr {
	case "pck":
		return " — if the kharej runs a release before v2.0.0, update it: the PCK wire changed in v2.0.0"
	case "gre":
		return " — the path may drop IP protocol 47 (many do; then use xDi or PCK), or the kharej runs a " +
			"release before v2.0.0 and has to be updated: GRE is new in v2.0.0"
	}
	return ""
}

// connTestCase is one tunnel under test, as the Iran side holds it.
type connTestCase struct {
	extra                     bool
	extraWorker               int
	helper                    *ctHelperProcess
	engine                    *ctEngine
	localStarted, peerStarted bool
	kind, tr                  string
	name                      string
	udp                       bool // the forwarded traffic is UDP (the udp transport)
	latencyOnly               bool
	gaming                    bool
	testIface                 string
	entry                     int    // reverse: where on this server the tunnel's users arrive
	peerIP                    string // direct: the kharej's tunnel address, where its echo listens
	l3                        l3Spec // direct: this side's spec, finished once the kharej's address is known
	link                      ShareLink
	skip                      string
	failure                   string
	peerFailure               func() string
	httpsProbe                string          // frozen from the authenticated coordinator before measurements start
	rtts                      []time.Duration // every echo's round trip, for the recommendation
}

func (c *connTestCase) failSetup(err error) {
	c.skip = ctCoreFailureDetail("Iran", ctExtraError(err))
	c.failure = ctSetupFailureCode(c.skip)
}

func (c *connTestCase) skippedResult(r ConnTestResult) ConnTestResult {
	r.Status, r.Detail, r.Phase = ctSkipped, c.skip, ""
	if c.failure != "" {
		r.Failure = c.failure
	}
	return r
}

// ConnTestIran is a test the Iran side is running.
type ConnTestIran struct {
	dir           string
	workspace     *ctWorkspace
	link          ConnTestLink
	cases         []*connTestCase
	coord         *ctCoordinator
	mu            sync.Mutex
	engines       []*ctEngine
	root          bool
	best          ConnTestBest
	realityTarget string
	realityLog    string
	daggerLicense string
	daggerFree    bool
	daggerIPv4    string
	helperPorts   map[int]bool
	cores         ctCorePreparation
}

// ConnTestOptions are what the Iran operator answers.
type ConnTestOptions struct {
	BatchSize  int             // zero tests all selected transports together
	batchCases map[string]bool // exact cases for one scheduled group
	// A suite reserves ports across paths while child listeners are starting.
	ports         map[int]bool
	scope         string
	protocols     ConnTestProtocols
	Context       context.Context // optional cancellation, including startup
	Host          string          // this server's address, as the kharej dials it
	SNIDomain     string          // what the sni carrier announces
	DirectProfile string          // paired IPv4 tunnel, independent of the legacy probe
	DirectSource  string
	// RealityTarget is an explicit reachable TLS 1.3/H2 hostname:port used
	// for the REALITY cover handshake. Empty selects a verified endpoint automatically.
	RealityTarget string
	// Direct includes the direct tunnels. They need root on both servers.
	Direct          bool
	ExtraTransports bool // include transports started through helper programs
	LatencyOnly     bool // measure stability and round trip without transferring bulk data
	Gaming          bool // paced, pipelined small echoes without a speed test
	// The DaggerConnect PSK stays local until sent through the encrypted test channel.
	DaggerLicense string
	DaggerIPv4    string // license endpoint for DC6 when measuring an IPv6 path
	// Preset is balance, turbo or aggressive; empty is turbo, the wizards'
	// default.
	Preset string
	// SpoofSrc is the forged source the IP Spoofing Tester sends from, both
	// ways between the two servers (see ctSpoofProbe). Empty leaves it out.
	SpoofSrc string
}

// ConnTestSpoofSource is the forged source a Connection Test probes with.
const ConnTestSpoofSource = "10.10.10.10"

// The two directions the spoofing check runs, as its rows name them.
const (
	ctSpoofToKharej = "iran-kharej"
	ctSpoofToIran   = "kharej-iran"
)

// StartConnTestIran starts the Iran end of every tunnel under test and the
// coordinator, and returns the link to give the kharej.
func StartConnTestIran(o ConnTestOptions) (*ConnTestIran, string, error) {
	ctx := o.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	resolveCtx, cancelResolve := context.WithTimeout(ctx, connTestResolveWait)
	host, resolveErr := ctResolveHost(resolveCtx, o.Host, "")
	cancelResolve()
	if resolveErr != nil {
		return nil, "", resolveErr
	}
	if host == "" {
		return nil, "", fmt.Errorf("this server's address is needed: it is what the kharej dials")
	}
	workspace, err := ctNewWorkspace(os.TempDir())
	if err != nil {
		return nil, "", err
	}
	dir := workspace.dir
	s := &ConnTestIran{dir: dir, workspace: workspace, root: os.Geteuid() == 0}
	fail := func(err error) (*ConnTestIran, string, error) {
		s.Close()
		return nil, "", err
	}

	preset := strings.ToLower(strings.TrimSpace(o.Preset))
	switch preset {
	case PresetBalance, PresetTurbo, PresetAggressive:
	default:
		preset = PresetTurbo
	}
	spoofSrc := strings.TrimSpace(o.SpoofSrc)
	if spoofSrc != "" {
		if ip := net.ParseIP(spoofSrc); ip == nil || ip.To4() == nil {
			return fail(fmt.Errorf("%q is not an IPv4 address to forge", spoofSrc))
		}
	}

	id := randomToken(8)
	used := o.ports
	if used == nil {
		used = map[int]bool{}
	}
	s.link = ConnTestLink{
		ID: id, Host: host, Tok: ctNewSecret(), Preset: preset,
		TCP: ctPickPort(used, false), UDP: ctPickPort(used, false), L3: ctPickPort(used, false),
		Until:       time.Now().Add(connTestJoinWait + ConnTestRunTime() + connTestSlack).Unix(),
		DirectPorts: true, WatchStop: true, LatencyOnly: o.LatencyOnly,
	}
	s.link.Coord = ctPickPort(used, true)
	if s.link.TCP == 0 || s.link.UDP == 0 || s.link.L3 == 0 || s.link.Coord == 0 {
		return fail(errors.New("no free ports for the connection test"))
	}
	if s.coord, err = startCTCoordinator(s.link.Coord, s.link.Tok); err != nil {
		return fail(fmt.Errorf("could not open the test coordinator on port %d: %w", s.link.Coord, err))
	}

	for _, tr := range connTestReverse {
		if !o.selected("reverse", tr) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		c := &connTestCase{kind: "reverse", tr: tr, name: "ct-" + id + "-" + strings.ReplaceAll(tr, "+", ""), udp: tr == "udp" || tr == "udp-padder"}
		s.cases = append(s.cases, c)
		if managedTransport(tr) {
			s.startManagedCase(c, used, o)
			continue
		}
		// xDiRvs runs over ICMPv6 as well; pck builds IPv4 packets.
		if ctFamily(host) == "IPv6" && tr == "pck" {
			c.skip = ctNameOf("reverse", tr) + " uses raw IPv4 packets; IPv6 is not supported"
			continue
		}
		if connTestNeedsRoot(tr) && !s.root {
			c.skip = "needs root on both servers"
			continue
		}
		if tr == "udp-padder" {
			if err := s.cores.prepare(ctx, tr, nil); err != nil {
				c.failSetup(err)
				continue
			}
			if err := udppadder.Available(ctx); err != nil {
				c.failSetup(err)
				continue
			}
		}
		port := ctPickPort(used, true)
		c.entry = ctPickPort(used, true)
		if port == 0 || c.entry == 0 {
			c.failSetup(errors.New("no free tunnel and forwarding ports on Iran"))
			continue
		}
		target := s.link.TCP
		if c.udp {
			target = s.link.UDP
		}
		spec := TunnelSpec{
			Role: "server", Transport: tr, Name: c.name,
			BindAddr: net.JoinHostPort(ctBindHost(host), strconv.Itoa(port)),
			Ports:    []string{fmt.Sprintf("127.0.0.1:%d=127.0.0.1:%d", c.entry, target)},
			Token:    ctCaseToken(s.link.Tok, "reverse", tr),
		}
		if _, _, ok := experimentalBase(tr); ok {
			_ = switchTransport(&spec, tr) // its engine transport and encryption
		}
		if tr == ctStripe {
			spec.Transport = "tcpmux"
			spec.SetSpeed(config.SpeedStripe)
		}
		ApplyPreset(&spec, preset)
		raw := pendingReverseLink(spec, host, linkExtras{})
		if c.link, err = DecodeShareLink(raw); err != nil {
			c.failSetup(fmt.Errorf("could not build the paired setup link: %w", err))
			continue
		}
		c.link.Name = c.name
		e, err := startCTEngine(dir, c.name, ctQuiet(spec.Render()))
		if err != nil {
			c.failSetup(err)
			continue
		}
		s.engines = append(s.engines, e)
		c.engine = e
	}

	if o.Direct {
		for i, tr := range connTestDirect {
			if !o.selected("direct", tr) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return fail(err)
			}
			carrier := ctDirectCarrier(tr)
			c := &connTestCase{kind: "direct", tr: tr, name: fmt.Sprintf("ct-%s-d%s", id, strings.ReplaceAll(tr, "+", ""))}
			s.cases = append(s.cases, c)
			if c.skip = ctDirectFamilySkip(carrier, host); c.skip != "" {
				continue
			}
			if !s.root {
				c.skip = "needs root on both servers"
				continue
			}
			if err := s.cores.prepare(ctx, carrier, nil); err != nil {
				c.failSetup(err)
				continue
			}
			if why := ctDirectPrerequisite(carrier, host); why != "" {
				c.failSetup(errors.New(why))
				continue
			}
			if carrier == l3.CarrierWaterWall {
				if why := ctWaterWallCore(ctx, true); why != "" {
					c.failSetup(errors.New(why))
					continue
				}
			}
			if l3.PortlessLinkCarrier(carrier) {
				if err := s.startPortlessCase(c, i, carrier, host, preset); err != nil {
					c.failSetup(err)
				}
				continue
			}
			outerPort := ctPickPort(used, true)
			if outerPort == 0 {
				c.failSetup(errors.New("no free test listener port"))
				continue
			}
			block := ctFreeL3Block(i)
			if block == "" {
				c.failSetup(errors.New("no free private subnet for the test"))
				continue
			}
			c.peerIP = block + "2"
			c.l3 = l3Spec{
				Name: c.name, Side: sideIran, Carrier: carrier, Encap: "gre",
				// The kharej's address is not known until it joins; the link
				// carries only the port.
				Addr:  net.JoinHostPort("0.0.0.0", strconv.Itoa(outerPort)),
				Token: ctCaseToken(s.link.Tok, "direct", tr), Iface: fmt.Sprintf("bpt%d", i),
				LocalIP: block + "1/30", PeerIP: block + "2",
				// The wizard's defaults, the path MTU measured included: a
				// tunnel tested with other settings is not the one that
				// would be built.
				MTU: defaultL3MTU,
			}
			if carrier == l3.CarrierPck {
				// The preset is the engine's own: no queue and no socket
				// buffer of a TUN's.
				c.l3.Preset, c.l3.SockBuf, c.l3.TxQueueLen, c.l3.Qdisc = strings.ToLower(strings.TrimSpace(preset)), 0, 0, ""
			} else {
				findL3Preset(preset).apply(&c.l3)
			}
			switch carrier {
			case l3.CarrierEasyTier:
				c.l3.EasyTierNetwork = c.name
			case l3.CarrierSNI:
				c.l3.SNIDomain = strings.ToLower(strings.TrimSpace(o.SNIDomain))
			case l3.CarrierSpoof:
				tune := &SpoofTune{Profile: o.DirectProfile, SrcIPs: o.DirectSource}
				if err := validateLocalProfile(tune); err != nil {
					c.failSetup(err)
					continue
				}
				if err := tune.apply(&c.l3.Spoof); err != nil {
					c.failSetup(err)
					continue
				}
			}
			if tr == ctXdiFEC {
				// The scheme the wizard and the panel turn on.
				plan := defaultL3FEC()
				c.l3.FECData, c.l3.FECParity = plan.Data, plan.Parity
			}
			if carrier == l3.CarrierPck {
				// PCK is paqet's engine and has no TUN, so there is no tunnel
				// address to dial the kharej's echo on. The Iran side forwards
				// a port to it instead, like any real PCK tunnel does, and the
				// probes dial that.
				if c.entry = ctPickPort(used, false); c.entry == 0 {
					c.failSetup(errors.New("no free PCK forwarding port on Iran"))
					continue
				}
				c.l3.Ports = []string{fmt.Sprintf("127.0.0.1:%d=127.0.0.1:%d", c.entry, s.link.L3)}
			}
			raw := pendingShareLink(c.l3, linkExtras{})
			if c.link, err = DecodeShareLink(raw); err != nil {
				c.failSetup(fmt.Errorf("could not build the paired setup link: %w", err))
				continue
			}
			c.link.Name, c.link.Tr = c.name, tr
		}
	}
	// IP spoofing, checked the way Manage → IP Spoofing Tester checks it: a
	// receiver on one server counts the probes that arrive from the forged
	// source, the other server sends them. Once each way.
	if spoofSrc != "" {
		if s.root && ctFamily(host) != "IPv6" {
			s.link.SpoofSrc, s.link.SpoofN = spoofSrc, connTestSoak
		}
		s.link.SpoofK = ctPickPort(used, false)
		s.link.SpoofI = ctPickPort(used, true)
		for _, dir := range []string{ctSpoofToKharej, ctSpoofToIran} {
			if o.batchCases != nil {
				if !o.batchCases["spoof/"+dir] {
					continue
				}
				s.link.SpoofDirections = append(s.link.SpoofDirections, dir)
			}
			c := &connTestCase{kind: "spoof", tr: dir}
			if ctFamily(host) == "IPv6" {
				c.skip = "IP spoofing uses IPv4 packets; IPv6 is not supported"
			} else if !s.root {
				c.skip = "needs root on both servers"
			}
			s.cases = append(s.cases, c)
		}
	}

	if o.ExtraTransports {
		s.daggerLicense, s.daggerIPv4, s.helperPorts = strings.TrimSpace(o.DaggerLicense), o.DaggerIPv4, used
		s.daggerFree = s.daggerLicense == "" && daggerconnect.FreeStatus() == nil
		useExtraChannel := false
		cases := append(ctExtraCases(), ctDaggerCases()...)
		for _, c := range cases {
			if !o.selected(c.kind, c.tr) {
				continue
			}
			if !s.root {
				c.skip = "needs root on both servers"
			} else if ezTunnelMode(c.tr) {
				method := eztunnelcore.Method(c.tr)
				switch {
				case method == "mirage":
					c.skip = "Mirage needs explicitly authorized alternative source addresses; test a configured peer pair with Add Tunnel"
				case method == "tcp6" && ctFamily(host) != "IPv6":
					c.skip = "EZTunnel TCP (IPv6) needs an IPv6 test path"
				case eztunnelcore.Transport(c.tr).Raw && ctFamily(host) != "IPv4":
					c.skip = "this EZTunnel raw carrier requires an IPv4 path"
				}
			} else if _, _, ok := ctEasyTierMode(c.tr); ok {
				if err := s.cores.prepare(ctx, c.tr, nil); err != nil {
					c.failSetup(err)
				} else if why := ctDirectPrerequisite(l3.CarrierEasyTier, host); why != "" {
					c.failSetup(errors.New(why))
				}
			} else if matrix.IsDirectionalMode(c.tr) {
				if ctFamily(host) != "IPv4" {
					c.skip = "this transport setup requires an IPv4 path"
				} else if err := s.cores.prepare(ctx, c.tr, nil); err != nil {
					c.failSetup(err)
				} else if _, err := matrix.Binary(); err != nil {
					c.failSetup(err)
				}
			} else if _, ok := strings.CutPrefix(c.tr, ctDaggerPrefix); ok {
				c.skip = s.daggerSkip(c.tr)
			} else if mode, _, ok := ctPenguMode(c.tr); ok {
				if mode.IPX && ctFamily(host) != "IPv4" {
					c.skip = "PenguTunnel IPX requires an IPv4 path"
				}
			} else if _, native, ok := ctBackhaulMode(c.tr); ok && !native {
				if c.tr == ctBackhaulIPX && net.ParseIP(host).To4() == nil {
					c.skip = "Backhaul IPX requires an IPv4 path"
				} else if err := s.cores.prepare(ctx, c.tr, nil); err != nil {
					c.failSetup(err)
				} else if err := backhaulpremium.BinaryStatus(); err != nil {
					c.failSetup(err)
				}
			} else if ctFamily(host) != "IPv4" && !ctBackhaulTransport(c.tr) {
				c.skip = "this transport setup requires an IPv4 path"
			}
			useExtraChannel = useExtraChannel || c.skip == ""
			s.cases = append(s.cases, c)
		}
		if useExtraChannel {
			var key [ctPairKeySize]byte
			if _, err := rand.Read(key[:]); err != nil {
				return fail(err)
			}
			s.link.pairKey = base64.RawURLEncoding.EncodeToString(key[:])
			s.link.ParallelExtra, s.link.ParallelSetup, s.link.ExtraFailures = true, true, true
			aead, err := ctExtraCipher(s.link.pairKey)
			if err != nil {
				return fail(err)
			}
			s.coord.mu.Lock()
			s.coord.extra = &ctExtraControl{key: aead}
			s.coord.mu.Unlock()
		}
	}
	s.link.CoreVersions = make(map[string]string)
	for _, c := range s.cases {
		id := ctCoreID(c.tr)
		if id != "" && c.skip == "" && (id != "dagger-free" || s.daggerFree) {
			if _, seen := s.link.CoreVersions[id]; !seen {
				s.link.CoreVersions[id] = ctInstalledTestCore(ctx, id)
			}
		}
	}
	for _, c := range s.cases {
		c.latencyOnly = o.LatencyOnly
		c.gaming = o.Gaming && c.kind != "spoof"
		if c.skip == "" && c.kind != "spoof" && !c.extra {
			s.link.Cases = append(s.link.Cases, c.link)
		}
	}

	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	s.coord.setConfig(ctConfig(s.link))
	return s, s.link.Short(), nil
}

// ctCarrierSettings travels separately from the small configuration packet.
// Only public trust material is sent; credentials come from the test secret,
// and the certificate/private REALITY keys stay in the temporary Iran config.
type ctCarrierSettings struct {
	TargetPort int    `json:"p"`
	ServerName string `json:"s,omitempty"`
	CA         string `json:"c,omitempty"`
	PublicKey  string `json:"k,omitempty"`
	ShortID    string `json:"i,omitempty"`
}

func ctUUID(token string) string {
	return token[:8] + "-" + token[8:12] + "-" + token[12:16] + "-" + token[16:20] + "-" + token[20:]
}

// ctCertificate creates a short-lived, private test identity with explicit
// SANs. The peer verifies it with this leaf as its trust anchor, never insecure
// TLS. Files are owned by this test directory and removed with it.
func ctCertificate(dir, name, host string) (cert, key, ca string, err error) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", "", err
	}
	leaf := &x509.Certificate{SerialNumber: serial, NotBefore: time.Now().Add(-time.Minute),
		NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"conntest.backpack.invalid"},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if ip := net.ParseIP(host); ip != nil {
		leaf.IPAddresses = []net.IP{ip}
	} else {
		leaf.DNSNames = append(leaf.DNSNames, host)
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &private.PublicKey, private)
	if err != nil {
		return "", "", "", err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return "", "", "", err
	}
	ca = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	cert, key = filepath.Join(dir, name+".crt"), filepath.Join(dir, name+".key")
	if err := os.WriteFile(cert, []byte(ca), 0600); err != nil {
		return "", "", "", err
	}
	if err := os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		return "", "", "", err
	}
	return cert, key, ca, nil
}

// Probe from Iran: DNS, certificate trust, TLS version and ALPN can differ by route.
func ctProbeRealityCover(ctx context.Context, target string, roots *x509.CertPool) error {
	return probeRealityTLS(ctx, target, "", roots)
}

func probeRealityTLS(ctx context.Context, target, serverName string, roots *x509.CertPool) error {
	d := tls.Dialer{NetDialer: &net.Dialer{}, Config: &tls.Config{
		ServerName: serverName, MinVersion: tls.VersionTLS13, NextProtos: []string{"h2"}, RootCAs: roots,
		CurvePreferences: []tls.CurveID{tls.X25519},
	}}
	conn, err := d.DialContext(ctx, "tcp", target)
	if err != nil {
		return err
	}
	defer conn.Close()
	state := conn.(*tls.Conn).ConnectionState()
	if state.Version != tls.VersionTLS13 || state.NegotiatedProtocol != "h2" {
		return errors.New("cover endpoint does not support TLS 1.3 and HTTP/2")
	}
	return nil
}

// A normal TLS handshake can pass while the pinned REALITY parser rejects the
// cover's ServerHello or certificate records. Authenticate through the actual
// Chrome/Vision helper pair before choosing a cover, so that case never gets
// reported as a blocked Iran/Kharej route merely because its cover is unusable.
func ctProbeRealityTransport(ctx context.Context, target, binary string) error {
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		return err
	}
	return probeRealityTransport(ctx, target, host, binary)
}

func probeRealityTransport(ctx context.Context, target, host, binary string) error {
	_, _, err := net.SplitHostPort(target)
	if err != nil {
		return err
	}
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer echo.Close()
	stopEcho := context.AfterFunc(ctx, func() { echo.Close() })
	defer stopEcho()
	done := make(chan struct{})
	go func() {
		defer close(done)
		peer, err := echo.Accept()
		if err != nil {
			return
		}
		defer peer.Close()
		stop := context.AfterFunc(ctx, func() { peer.Close() })
		defer stop()
		_, _ = io.Copy(peer, peer)
	}()
	// Join the echo worker even when helper startup or authentication fails.
	defer func() { echo.Close(); <-done }()
	used := map[int]bool{}
	port := ctPickPort(used, false)
	if port == 0 {
		return errors.New("no free port for the REALITY cover probe")
	}
	private, public, err := managedRealityKey("")
	if err != nil {
		return err
	}
	token := ctCaseToken(ctNewSecret(), "cover", "reality")
	server := config.ServerConfig{Transport: config.TCP, BindAddr: echo.Addr().String(),
		Xray: config.XrayServerConfig{Binary: binary, Mode: "reality", Listen: net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
			UUID: ctUUID(token), ServerName: host, PrivateKey: private, ShortID: token[:16], Target: target}}
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	sh, err := naive.StartXrayServer(ctx, &server, logger)
	if err != nil {
		return fmt.Errorf("REALITY cover server: %w", err)
	}
	defer sh.Close()
	client := config.ClientConfig{Transport: config.TCP, RemoteAddr: server.BindAddr,
		Xray: config.XrayClientConfig{Binary: binary, Mode: "reality", Server: server.Xray.Listen,
			UUID: server.Xray.UUID, ServerName: host, PublicKey: public, ShortID: server.Xray.ShortID}}
	ch, err := naive.StartXrayClient(ctx, &client, logger)
	if err != nil {
		return fmt.Errorf("REALITY cover client: %w", err)
	}
	defer ch.Close()
	dialer, err := proxy.SOCKS5("tcp", strings.TrimPrefix(ch.ProxyURL(), "socks5://"), nil, &net.Dialer{})
	if err != nil {
		return err
	}
	conn, err := dialer.(proxy.ContextDialer).DialContext(ctx, "tcp", server.BindAddr)
	if err != nil {
		return fmt.Errorf("REALITY cover authentication: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	payload := []byte(token)
	if n, err := conn.Write(payload); err != nil {
		return err
	} else if n != len(payload) {
		return io.ErrShortWrite
	}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		return fmt.Errorf("REALITY cover did not carry authenticated data: %w", err)
	}
	if !bytes.Equal(got, payload) {
		return errors.New("REALITY cover probe returned corrupt data")
	}
	return ctx.Err()
}

var connTestCoverWait = 15 * time.Second

func ctFindRealityCover(ctx context.Context, targets []string, probe func(context.Context, string) error) (string, error) {
	var failures []string
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		attempt, cancel := context.WithTimeout(ctx, connTestCoverWait)
		err := probe(attempt, target)
		if err == nil {
			err = attempt.Err()
		}
		cancel()
		if err == nil && ctx.Err() == nil {
			return target, nil
		}
		failures = append(failures, target+": "+fmt.Sprint(err))
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("no usable REALITY cover from Iran (%s)", strings.Join(failures, "; "))
}

func (s *ConnTestIran) startManagedCase(c *connTestCase, used map[int]bool, o ConnTestOptions) {
	tool := "xray"
	if c.tr == "naive" || c.tr == "anytls" {
		tool = "sing-box"
	} else if c.tr == "gost" {
		tool = "gost"
	}
	ctx := o.Context
	if ctx == nil {
		ctx = context.Background()
	}
	binary, err := ctPreparedHelper(ctx, &s.cores, tool, nil)
	if err != nil {
		c.failSetup(err)
		return
	}
	coverHost := ""
	coverTarget := strings.TrimSpace(o.RealityTarget)
	if c.tr == "reality" {
		if coverTarget == "" {
			ctx := o.Context
			if ctx == nil {
				ctx = context.Background()
			}
			// The temporary loopback helpers emit banners and generic deployment
			// warnings. Keep them out of the menu without discarding diagnostics.
			s.realityLog = filepath.Join(s.dir, "reality-cover.log")
			output, openErr := os.OpenFile(s.realityLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
			if openErr != nil {
				c.failSetup(fmt.Errorf("creating REALITY probe diagnostics: %w", openErr))
				return
			}
			defer output.Close()
			ctx = naive.WithHelperOutput(ctx, output)
			coverTarget, err = ctFindRealityCover(ctx, []string{"www.cloudflare.com:443", "www.apple.com:443", "www.microsoft.com:443", "www.bing.com:443"},
				func(ctx context.Context, target string) error {
					fmt.Fprintf(output, "\nREALITY cover probe: %s\n", target)
					if err := ctProbeRealityCover(ctx, target, nil); err != nil {
						return err
					}
					return ctProbeRealityTransport(ctx, target, binary)
				})
			if err != nil {
				c.skip = err.Error()
				return
			}
		}
		coverHost, _, err = net.SplitHostPort(coverTarget)
		if err != nil || coverHost == "" || net.ParseIP(coverHost) != nil {
			c.skip = "set a REALITY cover endpoint (reachable TLS 1.3/H2 hostname:port) on Iran"
			return
		}
	}
	port, targetPort := ctPickPort(used, false), ctPickPort(used, false)
	c.entry = ctPickPort(used, false)
	if port == 0 || targetPort == 0 || c.entry == 0 {
		c.failSetup(errors.New("no free ports for the managed test"))
		return
	}
	token := ctCaseToken(s.link.Tok, c.kind, c.tr)
	spec := TunnelSpec{Role: "server", Transport: "tcp", Name: c.name, Token: token,
		BindAddr: net.JoinHostPort("127.0.0.1", strconv.Itoa(targetPort)),
		Ports:    []string{fmt.Sprintf("127.0.0.1:%d=127.0.0.1:%d", c.entry, s.link.TCP)}}
	ApplyPreset(&spec, s.link.Preset)
	// Reuse the existing reverse link's paired engine tuning; helper settings
	// are exchanged only through the authenticated test coordinator.
	c.link, err = DecodeShareLink(pendingReverseLink(spec, s.link.Host, linkExtras{}))
	if err != nil {
		c.failSetup(err)
		return
	}
	c.link.Tr, c.link.Port, c.link.Name = c.tr, strconv.Itoa(port), c.name
	settings := ctCarrierSettings{TargetPort: targetPort, ServerName: "conntest.backpack.invalid"}
	public := net.JoinHostPort(ctBindHost(s.link.Host), strconv.Itoa(port))
	var cert, key string
	if c.tr != "reality" {
		cert, key, settings.CA, err = ctCertificate(s.dir, c.name, s.link.Host)
		if err != nil {
			c.failSetup(fmt.Errorf("creating the test certificate: %w", err))
			return
		}
	}
	switch c.tr {
	case "gost":
		spec.GostServer = config.GostServerConfig{Binary: binary, Listen: public,
			Username: "backpack", Password: token, Certificate: cert, Key: key}
	case "naive", "anytls":
		spec.NaiveServer = config.NaiveServerConfig{Binary: binary, Listen: public,
			Username: "backpack", Password: token, Certificate: cert, Key: key}
		if c.tr == "anytls" {
			spec.NaiveServer.Mode = c.tr
		}
	case "xhttp":
		spec.XrayServer = config.XrayServerConfig{Binary: binary, Listen: public, Mode: c.tr,
			UUID: ctUUID(token), ServerName: settings.ServerName, Path: "/" + token,
			Certificate: cert, Key: key}
	case "reality":
		var private string
		private, settings.PublicKey, err = managedRealityKey("")
		if err != nil {
			c.failSetup(err)
			return
		}
		settings.ServerName, settings.ShortID = coverHost, token[:16]
		spec.XrayServer = config.XrayServerConfig{Binary: binary, Listen: public, Mode: c.tr,
			UUID: ctUUID(token), ServerName: coverHost, PrivateKey: private, ShortID: settings.ShortID,
			Target: coverTarget}
	}
	if err := validateManagedSpec(spec); err != nil {
		c.failSetup(fmt.Errorf("invalid helper settings: %w", err))
		return
	}
	engine, err := startCTEngine(s.dir, c.name, ctQuiet(spec.Render()))
	if err != nil {
		c.failSetup(fmt.Errorf("could not start on Iran: %w", err))
		return
	}
	s.engines = append(s.engines, engine)
	c.engine = engine
	if c.tr == "reality" {
		s.realityTarget = coverTarget
	}
	body, _ := json.Marshal(settings)
	s.coord.mu.Lock()
	if s.coord.carriers == nil {
		s.coord.carriers = make(map[string]string)
	}
	s.coord.carriers[c.tr] = gzipB64(body)
	s.coord.mu.Unlock()
}

func ctManagedClient(ctx context.Context, link ConnTestLink, c ShareLink, dir string, preparations ...*ctCorePreparation) (TunnelSpec, error) {
	tool := "xray"
	if c.Tr == "naive" {
		tool = "naive"
	} else if c.Tr == "anytls" {
		tool = "sing-box"
	} else if c.Tr == "gost" {
		tool = "gost"
	}
	var binary string
	var err error
	if len(preparations) != 0 {
		binary, err = ctPreparedHelper(ctx, preparations[0], tool, link.CoreVersions)
	} else {
		binary, err = connTestHelperBinary(tool)
	}
	if err != nil {
		return TunnelSpec{}, err
	}
	reply, err := ctAskContext(ctx, link.Host, link.Coord, "carrier "+link.Tok+" "+c.Tr)
	if err != nil || !strings.HasPrefix(reply, "carrier ") {
		return TunnelSpec{}, fmt.Errorf("could not fetch %s helper settings: %v", c.Tr, err)
	}
	body, err := unGzipB64(strings.TrimPrefix(reply, "carrier "))
	var settings ctCarrierSettings
	if err != nil || json.Unmarshal(body, &settings) != nil || settings.TargetPort < 1 || settings.TargetPort > 65535 {
		return TunnelSpec{}, errors.New("invalid managed test settings")
	}
	// Use the same paired mapping as production Setup Links. Test trust is
	// written inside the disposable directory rather than the persistent store.
	paired := c
	paired.InnerPort = strconv.Itoa(settings.TargetPort)
	paired.HelperUser, paired.HelperPassword = "backpack", c.Tok
	paired.HelperUUID, paired.HelperSNI = ctUUID(c.Tok), settings.ServerName
	paired.HelperPublicKey, paired.HelperShortID = settings.PublicKey, settings.ShortID
	if c.Tr == "xhttp" {
		paired.HelperPath = "/" + c.Tok
	}
	spec := reverseClientFromLink(paired, link.Host)
	var ca string
	if c.Tr != "reality" {
		if settings.CA == "" {
			return TunnelSpec{}, errors.New("the managed TLS test has no trust certificate")
		}
		if _, err := managedLinkCertificates(settings.CA); err != nil {
			return TunnelSpec{}, err
		}
		ca = filepath.Join(dir, c.Tr+".crt")
		if err := os.WriteFile(ca, []byte(settings.CA), 0600); err != nil {
			return TunnelSpec{}, err
		}
	}
	if c.Tr == "naive" || c.Tr == "anytls" {
		spec.NaiveClient.Binary, spec.NaiveClient.CAFile = binary, ca
	} else if c.Tr == "gost" {
		spec.GostClient.Binary, spec.GostClient.CAFile = binary, ca
	} else {
		spec.XrayClient.Binary, spec.XrayClient.CAFile = binary, ca
	}
	return spec, validateManagedSpec(spec)
}

// Joined is closed once the kharej has checked in.
func (s *ConnTestIran) Joined() <-chan struct{} { return s.coord.joined }

// Kharej is the address the kharej checked in from.
func (s *ConnTestIran) Kharej() string { return s.coord.peerAddr() }

func (s *ConnTestIran) startDirectTestEngines(ctx context.Context, kharej string) {
	for _, c := range s.cases {
		if ctx.Err() != nil {
			break
		}
		if c.kind != "direct" || c.skip != "" || c.extra {
			continue
		}
		if l3.PortlessLinkCarrier(c.l3.Carrier) {
			// GRE and L2TPv3 use the Kharej address directly.
			c.l3.Addr = strings.Trim(kharej, "[]")
		} else {
			_, port, _ := net.SplitHostPort(c.l3.Addr)
			port = s.coord.directPort(c.tr, port)
			c.l3.Addr = net.JoinHostPort(kharej, port)
		}
		_, body, err := directBodyFromSpec(c.l3)
		if err == nil {
			var e *ctEngine
			if e, err = startCTEngine(s.dir, c.name, body, waterWallTestEnv(c.l3.Carrier, s.link.L3)...); err == nil {
				c.engine = e
				s.mu.Lock()
				s.engines = append(s.engines, e)
				s.mu.Unlock()
			}
		}
		if err != nil {
			c.failSetup(fmt.Errorf("could not start on Iran: %w", err))
		}
	}
}

// Run starts stability checks when the kharej joins and publishes the verdict.
// progress receives every initial row and may be called concurrently as the
// checks run. It may be nil.
func (s *ConnTestIran) Run(ctx context.Context, progress func(int, ConnTestResult)) []ConnTestResult {
	stopWatcher := context.AfterFunc(ctx, s.coord.stop)
	defer stopWatcher()
	kharej := s.Kharej()
	s.coord.mu.Lock()
	for _, c := range s.cases {
		c.httpsProbe = s.coord.httpsProbes[c.tr]
		if c.kind == "spoof" && c.skip == "" && !s.coord.stagedSpoof {
			c.skip = "update Kharej to run the staged spoofing check"
		}
		if c.skip == "" && !c.extra && c.kind != "spoof" {
			if detail := s.coord.failureLocked(c.kind, c.tr); detail != "" {
				c.failSetup(errors.New(detail))
			}
			c.peerFailure = func() string {
				s.coord.mu.Lock()
				defer s.coord.mu.Unlock()
				return s.coord.failureLocked(c.kind, c.tr)
			}
		}
	}
	s.coord.mu.Unlock()
	parallelExtra := s.link.ParallelExtra && s.coord.extra.parallelReady()
	setupWorkers := 1
	if parallelExtra && s.link.ParallelSetup {
		setupWorkers = s.coord.extra.setupWorkers()
	}
	results := make([]ConnTestResult, len(s.cases))
	var mu sync.Mutex
	reportRow := func(i int, r ConnTestResult) {
		r = ctHTTPSResult(r, s.cases[i])
		mu.Lock()
		results[i] = r
		mu.Unlock()
		if progress != nil {
			progress(i, r)
		}
	}
	for i, c := range s.cases {
		results[i] = ConnTestResult{Kind: c.kind, Transport: c.tr, Status: ctTesting, Total: c.soakTotal(), Gaming: c.gaming}
		results[i] = ctHTTPSResult(results[i], c)
		if c.skip != "" {
			results[i] = c.skippedResult(results[i])
		} else if c.extra {
			results[i].Phase, results[i].Detail = ctPhaseTransportQueued, "waiting for temporary tunnel setup"
		} else {
			results[i].Phase, results[i].Detail = ctPhaseTransportSetup, "preparing the test"
		}
	}
	// The kharej sees the same rows, a question at a time.
	s.coord.setLive(func() []ConnTestResult {
		mu.Lock()
		defer mu.Unlock()
		return append([]ConnTestResult(nil), results...)
	})
	if progress != nil {
		for i, r := range results {
			progress(i, r)
		}
	}

	s.runStability(ctx, kharej, setupWorkers, parallelExtra, results, reportRow)
	if ctx.Err() == nil {
		s.cleanupExtraCases(ctx, setupWorkers, results, reportRow, false)
	}
	var failed []string
	for i, c := range s.cases {
		if c.extra {
			continue
		}
		row := results[i]
		if row.Status == ctDown || row.Status == ctUnstable || row.Status == ctSkipped {
			failed = append(failed, c.name)
		}
	}
	s.stopTestEngines(failed)

	// Stability probes finish before any bandwidth test starts. Heavy traffic
	// must not change another tunnel's loss/RTT or share its speed measurement.
	for i, c := range s.cases {
		r := results[i]
		if r.Phase != "speed-queued" {
			continue
		}
		if ctx.Err() != nil {
			r.Status, r.Detail, r.Phase = ctStopped, "stopped before speed test", ""
			reportRow(i, r)
			continue
		}
		var (
			speed ctSpeedResult
			err   error
		)
		if cptunnelMode(c.tr) {
			r.Phase, r.Detail = "speed", "measuring upload (Iran -> Kharej)"
			reportRow(i, r)
			speed, err = ctSpeedUpload(ctx, func() (net.Conn, error) { return ctDial(ctx, c, s.link.L3) })
		} else {
			r.Phase, r.Detail = "speed", "measuring download and upload"
			reportRow(i, r)
			speed, err = ctSpeed(ctx, func() (net.Conn, error) { return ctDial(ctx, c, s.link.L3) })
		}
		r.Phase, r.Detail = "", ""
		if ctx.Err() != nil {
			r.Status, r.Detail = ctStopped, "stopped during speed test"
		} else if err != nil {
			r.Status, r.Detail = ctUnstable, "carried every echo, but the speed test did not finish ("+ctShortErr(err)+")"
		} else {
			ctPutSpeed(&r, speed)
		}
		reportRow(i, r)
	}
	var cleanup sync.WaitGroup
	cleanup.Go(s.closeTestEngines)
	if ctx.Err() == nil {
		s.cleanupExtraCases(ctx, setupWorkers, results, reportRow, true)
	}
	s.cleanupLocalExtras(results, reportRow)
	cleanup.Wait()

	// The kharej's path-MTU measurement, which it has usually sent long before.
	pmtu := 0
	if !s.link.LatencyOnly {
		select {
		case pmtu = <-s.coord.pmtu:
		case <-time.After(15 * time.Second):
		case <-ctx.Done():
		}
	}
	s.ctExplain(results)
	s.best = ctComputeBest(results, s.cases, pmtu, s.dir)
	s.best.Host, s.best.Family = s.link.Host, ctFamily(s.link.Host)
	if s.best.Family == "IPv6" && s.best.MSS > 0 {
		s.best.MSS = pmtu - 60
	}
	s.coord.publish(results, s.best)
	return results
}

func (s *ConnTestIran) runStability(ctx context.Context, kharej string, workers int, retainHelpers bool, rows []ConnTestResult, report func(int, ConnTestResult)) {
	s.startDirectTestEngines(ctx, kharej)
	var helpers, spoof []int
	ready := make([]bool, len(s.cases))
	var setup sync.WaitGroup
	for i, c := range s.cases {
		r := rows[i]
		if r.Status == ctSkipped {
			continue
		}
		switch {
		case ctx.Err() != nil:
			r.Status, r.Phase, r.Detail = ctStopped, "", "stopped before testing"
			report(i, r)
		case c.skip != "":
			report(i, c.skippedResult(r))
		case c.extra:
			helpers = append(helpers, i)
		case c.kind == "spoof":
			r.Phase, r.Detail = ctPhaseStabilityReady, "waiting for transport setup to finish"
			report(i, r)
			spoof = append(spoof, i)
		default:
			setup.Go(func() {
				detail := ""
				if c.kind == "direct" && c.l3.Carrier != l3.CarrierPck && c.l3.Iface != "" {
					detail = ctWaitTestInterface(ctx, c.engine, c.l3)
				}
				if detail != "" {
					detail = "Iran: " + detail
				} else {
					detail = ctCaseSetupFailure(c)
				}
				switch {
				case ctx.Err() != nil:
					r.Status, r.Phase, r.Detail = ctStopped, "", "stopped during tunnel setup"
				case detail != "":
					r.Status, r.Phase, r.Detail, r.Failure = ctSkipped, "", detail, ctSetupFailureCode(detail)
				default:
					r.Phase, r.Detail = ctPhaseStabilityReady, "setup complete"
					ready[i] = true
				}
				report(i, r)
			})
		}
	}
	// Some old peers can only keep one helper alive. The native cases still
	// run, and a single helper remains compatible with those peers.
	if !retainHelpers && len(helpers) > 1 {
		for _, i := range helpers {
			r := rows[i]
			r.Status, r.Phase, r.Detail = ctSkipped, "", "update BackPack on Kharej to prepare multiple helper transports together"
			report(i, r)
		}
	} else {
		s.prepareExtraCases(ctx, helpers, workers, ready, report)
	}
	setup.Wait()

	var running sync.WaitGroup
	for i, c := range s.cases {
		if ready[i] {
			running.Go(func() {
				ctProbe(ctx, c, s.link.L3, func(r ConnTestResult) {
					if c.extra && r.Status == ctTesting && r.Phase == "" {
						r.Phase, r.Detail = ctPhaseTransportEcho, "checking stability through the tunnel"
					}
					report(i, r)
				})
			})
		}
	}
	if len(spoof) > 0 {
		running.Go(func() {
			if !s.coord.awaitSpoofReceiver(ctx) {
				for _, i := range spoof {
					r := rows[i]
					r.Status, r.Phase, r.Detail = ctSkipped, "", "Kharej did not confirm its spoof receiver was ready"
					if ctx.Err() != nil {
						r.Status, r.Detail = ctStopped, "stopped before the spoofing checks began"
					}
					report(i, r)
				}
				return
			}
			var probes sync.WaitGroup
			for _, i := range spoof {
				probes.Go(func() { s.spoofProbe(ctx, s.cases[i], kharej, func(r ConnTestResult) { report(i, r) }) })
			}
			probes.Wait()
		})
	}
	running.Wait()
}

// ctPutSpeed writes a passed speed test into its row.
func ctPutSpeed(r *ConnTestResult, speed ctSpeedResult) {
	r.Status, r.Mbps, r.UploadMbps, r.SpeedStable = ctOK, speed.download, speed.upload, speed.stable
	streams := speed.streams
	if streams == 0 {
		streams = speed.uploadStreams
	}
	r.PeakMbps, r.UploadPeakMbps, r.SpeedStreams = speed.downloadPeak, speed.uploadPeak, streams
	r.Phase, r.Detail = "", ""
	if !speed.stable {
		r.Detail = "speed varied during the sample; repeat to confirm"
	}
}

// Best is the recommendation the finished test came to.
func (s *ConnTestIran) Best() ConnTestBest { return s.best }

// spoofProbe is the IP Spoofing Tester, run in one direction with the one
// forged source, and judged the way the tester judges it: by how many of its
// probes arrived from that source. The Iran server sends and the kharej counts
// for one row, the other way round for the other; the kharej hands its count
// over through the coordinator.
func (s *ConnTestIran) spoofProbe(ctx context.Context, c *connTestCase, kharej string, report func(ConnTestResult)) {
	n := s.link.SpoofN
	r := ConnTestResult{Kind: c.kind, Transport: c.tr, Status: ctTesting, Total: n}
	report(r)
	forged := net.ParseIP(s.link.SpoofSrc)
	type count struct {
		arrived int
		err     error // nothing can be judged
		sendErr error // sending stopped part-way; what arrived still counts
	}
	finished := make(chan count, 1)
	start := time.Now()
	switch c.tr {
	case ctSpoofToKharej:
		go func() {
			// The kharej's receiver opens as it checks in; a moment's grace.
			ctSleep(ctx, 2*time.Second)
			// A send that fails part-way — a firewall on this server refusing
			// the rest — still leaves what went before it on the wire, so the
			// verdict is still what the kharej counted.
			sendErr := spooftest.RunSender(spooftest.SenderConfig{
				Context: ctx,
				Token:   s.link.Tok, TargetIP: net.ParseIP(kharej), DstPort: uint16(s.link.SpoofK),
				Attempts: n, Delay: time.Second, IPs: []net.IP{forged},
			})
			select {
			case got := <-s.coord.spoofArrived:
				if got == 0 && sendErr != nil {
					finished <- count{err: sendErr}
					return
				}
				finished <- count{arrived: got, sendErr: sendErr}
			case <-time.After(45 * time.Second):
				if sendErr == nil {
					sendErr = errors.New("the kharej never reported what arrived")
				}
				finished <- count{err: sendErr}
			case <-ctx.Done():
				finished <- count{err: ctx.Err()}
			}
		}()
	default: // ctSpoofToIran
		go func() {
			res, err := spooftest.RunReceiver(spooftest.ReceiverConfig{
				Context: ctx,
				Token:   s.link.Tok, Port: uint16(s.link.SpoofI), Attempts: n,
				Window: time.Duration(n)*time.Second + 20*time.Second,
			})
			finished <- count{arrived: ctArrivedFrom(res, forged), err: err}
		}()
	}

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			r.Status, r.Detail = ctStopped, "stopped before the spoofing test completed"
			report(r)
			return
		case got := <-finished:
			if ctx.Err() != nil {
				r.Status, r.Detail = ctStopped, "stopped before the spoofing test completed"
				report(r)
				return
			}
			r.Tried, r.OK = n, got.arrived
			switch {
			case got.err != nil:
				r.Status, r.OK, r.Detail = ctDown, 0, got.err.Error()
			case got.arrived == 0:
				r.Status = ctDown
				r.Detail = "no probe from " + s.link.SpoofSrc + " arrived — a private source is often dropped " +
					"on the way; a public one may pass (Manage → IP Spoofing Tester)"
				if c.tr == ctSpoofToIran {
					if why := ctStrictRPFilter(); why != "" {
						r.Detail = why
					}
				}
			case float64(n-got.arrived)*100/float64(n) <= 20: // the tester's default pass mark
				r.Status = ctOK
			default:
				r.Status = ctUnstable
			}
			if got.err == nil && got.sendErr != nil {
				r.Detail = "sending stopped part-way: " + got.sendErr.Error()
			}
			report(r)
			return
		case <-tick.C:
			// Probes go out one a second from the moment the far side starts.
			if sent := int(time.Since(start) / time.Second); sent <= n {
				r.Tried = sent
				report(r)
			}
		}
	}
}

// ctArrivedFrom is how many distinct probes arrived from ip.
func ctArrivedFrom(results []spooftest.Result, ip net.IP) int {
	for _, r := range results {
		if r.IP.Equal(ip) {
			return r.Arrived
		}
	}
	return 0
}

// ctKharejSpoof is the kharej's half of the spoofing check: it counts the Iran
// server's probes and reports the count, and sends its own.
func ctKharejSpoof(ctx context.Context, link ConnTestLink, root bool) {
	receives := len(link.SpoofDirections) == 0 || slices.Contains(link.SpoofDirections, ctSpoofToKharej)
	sends := len(link.SpoofDirections) == 0 || slices.Contains(link.SpoofDirections, ctSpoofToIran)
	staged := link.StagedSpoofSource != ""
	if staged {
		for {
			reply, _ := ctAskContext(ctx, link.Host, link.Coord, "spoof-stage "+link.Tok)
			if reply == "start" {
				break
			}
			if reply == "stopped" || ctx.Err() != nil {
				return
			}
			ctSleep(ctx, 2*time.Second)
		}
		link.SpoofSrc = link.StagedSpoofSource
	}
	n := link.SpoofN
	forged := net.ParseIP(link.SpoofSrc)
	send := func() {
		ctSleep(ctx, 2*time.Second)
		_ = spooftest.RunSender(spooftest.SenderConfig{
			Context: ctx,
			Token:   link.Tok, TargetIP: net.ParseIP(ctIPv4Context(ctx, link.Host)), DstPort: uint16(link.SpoofI),
			Attempts: n, Delay: time.Second, IPs: []net.IP{forged},
		})
	}
	onListening := func() {
		if !staged {
			return
		}
		go func() {
			for range 4 {
				reply, _ := ctAskContext(ctx, link.Host, link.Coord, "spoof-ready "+link.Tok)
				if reply == "ok" {
					if root && sends {
						send()
					}
					return
				}
				if reply == "stopped" || ctx.Err() != nil {
					return
				}
				ctSleep(ctx, time.Second)
			}
		}()
	}
	if receives {
		go func() {
			res, err := spooftest.RunReceiver(spooftest.ReceiverConfig{
				Context: ctx,
				Token:   link.Tok, Port: uint16(link.SpoofK), Attempts: n,
				Window: time.Duration(n)*time.Second + 20*time.Second,
				Ready:  onListening,
			})
			got := 0
			if err == nil {
				got = ctArrivedFrom(res, forged)
			}
			for i := 0; i < 8 && ctx.Err() == nil; i++ {
				if reply, err := ctAskContext(ctx, link.Host, link.Coord, fmt.Sprintf("spoof %s %d", link.Tok, got)); err == nil && reply == "ok" {
					return
				}
				ctSleep(ctx, 2*time.Second)
			}
		}()
	} else {
		onListening()
	}
	if root && sends && !staged {
		go send()
	}
}

// Fetched is closed once the kharej has collected the verdict.
func (s *ConnTestIran) Fetched() <-chan struct{} { return s.coord.fetched }

func (s *ConnTestIran) stopTestEngines(names []string) {
	s.mu.Lock()
	var stopped, kept []*ctEngine
	for _, engine := range s.engines {
		if slices.Contains(names, engine.name) {
			stopped = append(stopped, engine)
		} else {
			kept = append(kept, engine)
		}
	}
	s.engines = kept
	s.mu.Unlock()
	ctStopAll(stopped)
}

func (s *ConnTestIran) closeTestEngines() {
	s.mu.Lock()
	engines := s.engines
	s.engines = nil
	s.mu.Unlock()
	ctStopAll(engines)
}

// Close stops every engine and the coordinator and removes the test's files.
func (s *ConnTestIran) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	var helpers []*ctHelperProcess
	for _, c := range s.cases {
		if c != nil && c.helper != nil {
			helpers = append(helpers, c.helper)
		}
	}
	s.mu.Unlock()
	for _, h := range helpers {
		h.close()
	}
	s.closeTestEngines()
	if s.coord != nil {
		s.coord.close()
	}
	s.workspace.close()
}

// ctProbe pushes traffic through one tunnel and judges it.
// report is told the tunnel's state whenever it changes: after every echo,
// and once more with the verdict, which is also returned.
func ctProbe(ctx context.Context, c *connTestCase, l3Echo int, report func(ConnTestResult)) ConnTestResult {
	r := ConnTestResult{Kind: c.kind, Transport: c.tr, Status: ctTesting, Total: c.soakTotal(), Gaming: c.gaming}
	say := func(string) {
		if report != nil {
			report(r)
		}
	}
	setupFailed := func(detail string) ConnTestResult {
		r.Status, r.Phase, r.Detail, r.Failure = ctSkipped, "", detail, ctSetupFailureCode(detail)
		say("")
		return r
	}
	if ctx.Err() == nil {
		if detail := ctCaseSetupFailure(c); detail != "" {
			return setupFailed(detail)
		}
		r.Phase, r.Detail = ctPhaseTransportConnect, "waiting for the first verified echo"
		say("")
	}
	// Up: the first echo that comes back.
	start := time.Now()
	wait := connectWaitFor(c)
	deadline := start.Add(wait)
	connectCtx, cancelConnect := context.WithDeadline(ctx, deadline)
	defer cancelConnect()
	var conn net.Conn
	for conn == nil {
		if ctx.Err() != nil {
			r.Status, r.Phase, r.Detail = ctStopped, "", "stopped before the first echo"
			say("")
			return r
		}
		if detail := ctCaseSetupFailure(c); detail != "" {
			return setupFailed(detail)
		}
		if connectCtx.Err() != nil {
			r.Status, r.Phase, r.Failure = ctDown, "", ctFailureTimeout
			r.Detail = fmt.Sprintf("no verified reply within %s", wait) + ctNeedsV2Note(c.kind, c.tr)
			say("never came up")
			return r
		}
		if cn, err := ctDial(connectCtx, c, l3Echo); err == nil {
			stopClose := context.AfterFunc(ctx, func() { cn.Close() })
			echoDeadline := time.Now().Add(ctEchoWait)
			if deadline.Before(echoDeadline) {
				echoDeadline = deadline
			}
			echoErr := ctProbeEcho(cn, c.udp, c.latencyOnly, echoDeadline)
			stopClose()
			if echoErr == nil {
				conn = cn
				break
			}
			cn.Close()
		}
		ctSleep(connectCtx, time.Second)
	}
	cancelConnect()
	r.Connect = time.Since(start).Seconds()
	r.Phase, r.Detail = "", ""
	say(fmt.Sprintf("up after %.0fs", r.Connect))
	if c.gaming {
		return ctGamingProbe(ctx, c, conn, r, report, ctGameSamples, ctGameInterval)
	}

	// Staying up: an echo a second over the same connection, and a new one
	// only when that one is lost — which is exactly what a user's connection
	// would see.
	var rtt time.Duration
	var firstLoss time.Duration
	soakStart := time.Now()
	for i := 0; i < connTestSoak && ctx.Err() == nil; i++ {
		scheduled := soakStart.Add(time.Duration(i) * time.Second)
		ctSleep(ctx, time.Until(scheduled))
		if ctx.Err() != nil {
			break
		}
		// A lost echo consumes its own deadline instead of delaying every
		// later sample by a fresh dial and read timeout.
		deadline := scheduled.Add(ctEchoWait)
		r.Tried++
		if conn == nil {
			attempt, cancel := context.WithDeadline(ctx, deadline)
			cn, err := ctDial(attempt, c, l3Echo)
			cancel()
			if err != nil {
				if firstLoss == 0 {
					firstLoss = time.Since(soakStart)
				}
				say("")
				continue
			}
			conn = cn
		}
		t0 := time.Now()
		active := conn
		stopClose := context.AfterFunc(ctx, func() { active.Close() })
		err := ctProbeEcho(conn, c.udp, c.latencyOnly, deadline)
		stopClose()
		if err != nil {
			conn.Close()
			conn = nil
			if firstLoss == 0 {
				firstLoss = time.Since(soakStart)
			}
			say("")
			continue
		}
		r.OK++
		took := time.Since(t0)
		rtt += took
		r.RTTms = int((rtt / time.Duration(r.OK)).Milliseconds())
		c.rtts = append(c.rtts, took)
		say("")
	}
	if r.Tried == connTestSoak {
		ctSleep(ctx, time.Until(soakStart.Add(time.Duration(connTestSoak)*time.Second)))
	}
	if conn != nil {
		conn.Close()
	}
	switch {
	case ctx.Err() != nil:
		r.Status, r.Detail = ctStopped, "stopped before the test completed"
	case r.OK == connTestSoak && r.Tried == connTestSoak:
		if c.udp || c.latencyOnly {
			r.Status = ctOK
		} else {
			r.Phase, r.Detail = "speed-queued", "stability passed; waiting for speed test"
		}
	case r.OK == 0:
		r.Status = ctDown
		r.Detail = fmt.Sprintf("came up, then carried nothing (lost after %.0fs)", firstLoss.Seconds())
	default:
		r.Status = ctUnstable
		if firstLoss > 0 {
			r.Detail = fmt.Sprintf("first loss after %.0fs", firstLoss.Seconds())
		}
	}
	say("done: " + r.Status)
	return r
}

func ctDial(ctx context.Context, c *connTestCase, l3Echo int) (net.Conn, error) {
	proto, addr := "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(c.entry))
	if c.udp {
		proto = "udp"
	}
	d := &net.Dialer{Timeout: 3 * time.Second}
	routedHelper := c.extra && c.peerIP != "" && c.entry == 0
	if routedHelper || (c.kind == "direct" && c.tr != l3.CarrierPck && !(c.extra && c.entry > 0)) {
		addr = net.JoinHostPort(c.peerIP, strconv.Itoa(l3Echo))
		// Through a TUN the test's own TCP is what crosses the path, so it
		// asks for the congestion control every tunnel socket gets. On the
		// system default (cubic) a lossy long path held a direct tunnel to a
		// fraction of what the reverse ones, all BBR, were measured at.
		d.Control = network.CongestionControl
	}
	if c.testIface != "" {
		d.Control = ctTestDeviceControl(c.testIface)
	}
	if matrix.IsDirectionalMode(c.tr) {
		d = matrix.Dialer(c.name)
		d.Timeout = 3 * time.Second
	}
	return d.DialContext(ctx, proto, addr)
}

// connectWaitFor is how long a tunnel is given to come up. The direct ones
// wait for the kharej to have built its interface as well.
func connectWaitFor(c *connTestCase) time.Duration {
	if c.kind == "direct" {
		return connTestConnectWait + 30*time.Second
	}
	return connTestConnectWait
}

const ctEchoWait = 4 * time.Second

// ctEcho sends a small random payload and requires it back unchanged.
func ctEcho(c net.Conn, udp bool) error {
	return ctEchoBefore(c, udp, time.Now().Add(ctEchoWait))
}

func ctEchoBefore(c net.Conn, udp bool, deadline time.Time) error {
	return ctEchoPayload(c, udp, deadline, 512)
}

func ctProbeEcho(c net.Conn, udp, latencyOnly bool, deadline time.Time) error {
	size := 512
	if latencyOnly {
		size = 32
	}
	return ctEchoPayload(c, udp, deadline, size)
}

func ctEchoPayload(c net.Conn, udp bool, deadline time.Time, size int) error {
	msg := make([]byte, size)
	_, _ = rand.Read(msg)
	_ = c.SetDeadline(deadline)
	defer c.SetDeadline(time.Time{})
	if n, err := c.Write(msg); err != nil {
		return err
	} else if n != len(msg) {
		return io.ErrShortWrite
	}
	got := make([]byte, len(msg))
	if udp {
		n, err := c.Read(got)
		if err != nil {
			return err
		}
		got = got[:n]
	} else if _, err := io.ReadFull(c, got); err != nil {
		return err
	}
	if !bytes.Equal(got, msg) {
		return errors.New("the echo came back different")
	}
	return nil
}

func ctSleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// ctPickPort is a random port free on this server (for TCP, and for UDP as
// well when both is set) and not already given to another part of the test.
// The kharej's echo ports are picked here too; they are random, so a clash
// there is unlikely, and a tunnel that meets one reports it.
//
// It stays below the kernel's ephemeral range. The port is free only when
// checked and is bound later by an engine, and meanwhile every outgoing
// connection on the server draws its source port from that range: one could
// take the number first, and the tunnel listening there would never come up.
// See internal/testport for the same failure in the test suites.
func ctPickPort(used map[int]bool, both bool) int {
	for i := 0; i < 500; i++ {
		var b [2]byte
		_, _ = rand.Read(b[:])
		p := 20000 + (int(b[0])<<8|int(b[1]))%(ephemeralDefaultLow-20000)
		if used[p] {
			continue
		}
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
		if err != nil {
			continue
		}
		l.Close()
		if both {
			u, err := net.ListenPacket("udp", fmt.Sprintf(":%d", p))
			if err != nil {
				continue
			}
			u.Close()
		}
		used[p] = true
		return p
	}
	return 0
}

// ctFreeL3Block is a 10.10.N. block no tunnel on this server uses, from the
// top of the range the wizard counts up from, one per direct tunnel under
// test.
func ctFreeL3Block(i int) string {
	skip := i
	for n := 250; n > 0; n-- {
		block := fmt.Sprintf("10.10.%d.", n)
		if l3BlockOwner(block+"1") != "" {
			continue
		}
		if skip == 0 {
			return block
		}
		skip--
	}
	return ""
}

// ctQuiet turns off the kernel tuning in a reverse config: it is for a
// tunnel that stays, and the tunnels here last two minutes.
func ctQuiet(body string) string {
	for _, table := range []string{"[server]\n", "[client]\n"} {
		body = strings.Replace(body, table, table+"skip_optz = true\n", 1)
	}
	return body
}

// ctEngine is one engine process under test.
type ctEngine struct {
	name    string
	cmd     *exec.Cmd
	log     string
	done    chan struct{}
	waitErr error
}

const ctEngineLogLimit = 512 << 10

// Keep a bounded, readable tail of each test engine's combined output.
// exec.Cmd sends both streams through the same writer.
type ctEngineLog struct {
	file *os.File
	size int
}

func (l *ctEngineLog) Write(p []byte) (int, error) {
	n := len(p)
	if n > ctEngineLogLimit {
		p = p[n-ctEngineLogLimit:]
	}
	if l.size+len(p) > ctEngineLogLimit {
		if err := l.file.Truncate(0); err != nil {
			return 0, err
		}
		if _, err := l.file.Seek(0, io.SeekStart); err != nil {
			return 0, err
		}
		l.size = 0
	}
	written, err := l.file.Write(p)
	l.size += written
	return n - len(p) + written, err
}

func startCTEngine(dir, name, body string, extraEnv ...string) (*ctEngine, error) {
	bin, err := connTestBinary()
	if err != nil {
		return nil, err
	}
	cfg := filepath.Join(dir, name+".toml")
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		return nil, err
	}
	logPath := filepath.Join(dir, name+".log")
	f, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	parent, lifetime, err := os.Pipe()
	if err != nil {
		f.Close()
		return nil, err
	}
	defer parent.Close()
	cmd := exec.Command(bin, "-c", cfg)
	cmd.Stdin = parent
	cmd.Env = append(append(os.Environ(), app.ConnTestParentPipe+"=1"), extraEnv...)
	log := &ctEngineLog{file: f}
	cmd.Stdout, cmd.Stderr = log, log
	cmd.WaitDelay = 2 * time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
	e := &ctEngine{name: name, cmd: cmd, log: logPath, done: make(chan struct{})}
	started := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := cmd.Start(); err != nil {
			lifetime.Close()
			f.Close()
			started <- err
			return
		}
		pid := cmd.Process.Pid
		started <- nil
		e.waitErr = cmd.Wait()
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		lifetime.Close()
		f.Close()
		close(e.done)
	}()
	if err := <-started; err != nil {
		return nil, fmt.Errorf("starting the %s engine: %w", name, err)
	}
	return e, nil
}

// exited reports whether the engine has stopped on its own, and the last
// thing it said.
func (e *ctEngine) exited() (bool, string) {
	select {
	case <-e.done:
		return true, ctLastLine(e.log)
	default:
		return false, ""
	}
}

func ctEngineSetupFailure(e *ctEngine) string {
	if exited, detail := e.exited(); exited {
		if detail != "" {
			return "test engine exited: " + ctExtraError(errors.New(detail))
		}
		return "test engine exited before carrying traffic"
	}
	return ""
}

func ctCaseSetupFailure(c *connTestCase) string {
	if c.helper != nil {
		if exited, detail := c.helper.startupFailure(); exited {
			return "Iran: " + detail
		}
	}
	if c.engine != nil {
		if detail := ctEngineSetupFailure(c.engine); detail != "" {
			return "Iran: " + detail
		}
	}
	if c.peerFailure != nil {
		return c.peerFailure()
	}
	return ""
}

// Wait for the local interface without sending a measurement through it.
func ctWaitTestInterface(ctx context.Context, e *ctEngine, spec l3Spec) string {
	name := spec.Iface
	wait := 12 * time.Second
	if spec.Carrier == l3.CarrierEasyTier {
		wait = ctEasyTierReadyTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for ctx.Err() == nil {
		if detail := ctEngineSetupFailure(e); detail != "" {
			return detail
		}
		if dev, err := net.InterfaceByName(name); err == nil && dev.Flags&net.FlagUp != 0 {
			return ""
		}
		ctSleep(ctx, 125*time.Millisecond)
	}
	return "test interface " + name + " did not come up"
}

// ctStopAll stops engines the way systemd would — asked first, so each takes
// down its interface and firewall rules — and kills what is still there.
func ctStopAll(engines []*ctEngine) {
	killGroup := func(e *ctEngine) {
		if e.cmd != nil && e.cmd.Process != nil {
			_ = syscall.Kill(-e.cmd.Process.Pid, syscall.SIGKILL)
		}
	}
	for _, e := range engines {
		select {
		case <-e.done:
		default:
			if e.cmd != nil && e.cmd.Process != nil {
				_ = e.cmd.Process.Signal(syscall.SIGTERM)
			}
		}
	}
	deadline := time.NewTimer(connTestStopWait)
	defer deadline.Stop()
	expired := false
	for _, e := range engines {
		if expired {
			select {
			case <-e.done:
			default:
				killGroup(e)
				<-e.done
			}
			killGroup(e)
			continue
		}
		select {
		case <-e.done:
		case <-deadline.C:
			expired = true
			killGroup(e)
			<-e.done
		}
		killGroup(e)
	}
}

func ctLastLine(path string) string {
	b, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			// The launcher may add a generic exit summary after the useful core error.
			if strings.Contains(l, "stopped: exit status") {
				for j := i - 1; j >= max(0, i-12); j-- {
					prior := strings.TrimSpace(lines[j])
					lower := strings.ToLower(prior)
					if strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "fatal") {
						return prior
					}
				}
			}
			return l
		}
	}
	return ""
}

// The coordinator: one question and one answer per connection, over TCP and
// over UDP, so that a path cutting flows after a few packets — or one that
// carries only one of the two — still lets the two sides talk.
//
//	config <token>  → config <c>  the test, for the kharej to build its end from
//	hello <token>   → ok          the kharej is in; its address is noted
//	result <token>  → wait | done <verdict>
type ctCoordinator struct {
	extra       *ctExtraControl
	tok         string
	tcp         net.Listener
	udp         net.PacketConn
	mu          sync.Mutex
	peer        string
	verdict     string
	config      string            // the answer to "config"; see ctConfig
	carriers    map[string]string // public helper settings, fetched one small packet at a time
	httpsProbes map[string]string // bounded preflight codes; frozen when Kharej joins
	skipped     map[string]string // setup errors reported by Kharej
	directPorts map[string]string // direct listener ports selected on Kharej
	live        func() []ConnTestResult
	// kharejFirewall is what the kharej reported its firewall drops.
	kharejFirewall string
	joined         chan struct{}
	fetched        chan struct{}
	joinOne        sync.Once
	fetchOn        sync.Once
	sockets        ctEchoes
	slots          chan struct{}
	// spoofArrived is the kharej's count of the Iran server's forged probes.
	spoofArrived chan int
	spoofOnce    sync.Once
	stagedSpoof  bool
	spoofOpen    bool
	spoofReady   chan struct{}
	spoofListen  sync.Once
	// pmtu is the path MTU the kharej measured.
	pmtu     chan int
	pmtuOnce sync.Once

	// Installed before the suite link is exposed; immutable thereafter.
	routeUnavailable func(int) bool
	stopped          bool
	batchAnswer      func([]string, string) string // immutable after batch coordinator setup
}

func startCTCoordinator(port int, tok string) (*ctCoordinator, error) {
	c := &ctCoordinator{tok: tok, joined: make(chan struct{}), fetched: make(chan struct{}), slots: make(chan struct{}, 128),
		spoofArrived: make(chan int, 1), spoofReady: make(chan struct{}), pmtu: make(chan int, 1)}
	var err error
	if c.tcp, err = net.Listen("tcp", fmt.Sprintf(":%d", port)); err != nil {
		return nil, err
	}
	if c.udp, err = net.ListenPacket("udp", fmt.Sprintf(":%d", port)); err != nil {
		c.tcp.Close()
		return nil, err
	}
	go c.serveTCP()
	go c.serveUDP()
	return c, nil
}

func (c *ctCoordinator) serveTCP() {
	for {
		conn, err := c.tcp.Accept()
		if err != nil {
			return
		}
		select {
		case c.slots <- struct{}{}:
		default:
			conn.Close()
			continue
		}
		c.sockets.add(conn)
		go func() {
			defer func() { <-c.slots; c.sockets.remove(conn) }()
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			line, err := bufio.NewReader(io.LimitReader(conn, 512)).ReadString('\n')
			if err != nil {
				return
			}
			host, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
			if reply := c.answer(line, host); reply != "" {
				n, err := conn.Write([]byte(reply + "\n"))
				if err == nil && n == len(reply)+1 && (strings.HasPrefix(reply, "done ") || reply == "stopped" && ctStopAcknowledged(line)) {
					// The peer reads to EOF. Publish Fetched only after its
					// full verdict has left this socket; a suite immediately
					// tears down this path before starting the next one.
					conn.Close()
					c.fetchOn.Do(func() { close(c.fetched) })
				}
			}
		}()
	}
}

func (c *ctCoordinator) serveUDP() {
	buf := make([]byte, 2048) // a path-MTU probe is up to a full frame
	for {
		n, from, err := c.udp.ReadFrom(buf)
		if err != nil {
			return
		}
		host, _, _ := net.SplitHostPort(from.String())
		line := string(buf[:n])
		if reply := c.answer(line, host); reply != "" {
			n, err := c.udp.WriteTo([]byte(reply+"\n"), from)
			if err == nil && n == len(reply)+1 && (strings.HasPrefix(reply, "done ") || reply == "stopped" && ctStopAcknowledged(line)) {
				c.fetchOn.Do(func() { close(c.fetched) })
			}
		}
	}
}

// Only the worker's lifecycle requests observe cancellation and return from
// the run. A background PMTU probe ignores other replies; counting it as a
// shutdown acknowledgement would close the coordinator before the worker hears.
func ctStopAcknowledged(line string) bool {
	f := strings.Fields(line)
	return len(f) >= 2 && (f[0] == "config" || f[0] == "hello" || f[0] == "result" || f[0] == "watch")
}

// answer is the coordinator's whole protocol. An empty answer is silence: a
// request without the token gets nothing, not even a refusal.
//
//	spoof <token> <n>  → ok      the kharej counted n forged probes
//	pmtu <token> <n> <pad> → pm <n>  a path-MTU probe of n bytes
//	pmtu <token> <n>   → ok      the path MTU the kharej measured
func (c *ctCoordinator) answer(line, from string) string {
	f := strings.Fields(line)
	if len(f) < 2 || subtle.ConstantTimeCompare([]byte(f[1]), []byte(c.tok)) != 1 {
		return ""
	}
	c.mu.Lock()
	stopped, extra, batchAnswer := c.stopped, c.extra, c.batchAnswer
	c.mu.Unlock()
	if stopped {
		return "stopped"
	}
	if batchAnswer != nil && (strings.HasPrefix(f[0], "batch-") || f[0] == "hello") {
		return batchAnswer(f, from)
	}
	// A path-MTU probe: its padding is the point, and the answer is small.
	if f[0] == "pmtu" && len(f) == 4 {
		return "pm " + f[2]
	}
	if len(f) > 3 {
		return ""
	}
	if len(f) == 3 && extra != nil && strings.HasPrefix(f[0], "extra-") {
		return extra.answer(f[0], f[2])
	}
	if f[0] == "unavailable" && len(f) == 3 {
		c.mu.Lock()
		unavailable := c.routeUnavailable
		c.mu.Unlock()
		i, err := strconv.Atoi(f[2])
		if err == nil && unavailable != nil && unavailable(i) {
			return "ok"
		}
		return ""
	}
	if f[0] == "https-probe" && len(f) == 3 {
		tr, probe, ok := strings.Cut(f[2], ":")
		if !ok || !ctValidHTTPSProbe(tr, probe) {
			return ""
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.peer != "" {
			return "" // late/replayed reports must not alter a running measurement
		}
		if c.httpsProbes == nil {
			c.httpsProbes = make(map[string]string)
		}
		c.httpsProbes[tr] = probe
		return "ok"
	}
	if f[0] == "port" && len(f) == 3 {
		tr, port, ok := strings.Cut(f[2], ":")
		n, err := strconv.Atoi(port)
		if !ok || err != nil || n < 1 || n > 65535 || !ctPortCarrier(tr) {
			return ""
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		// Once the peer has checked in, an old/replayed request must not move
		// the endpoint underneath the running measurement.
		if c.peer != "" && c.directPorts[tr] != port {
			return ""
		}
		if c.directPorts == nil {
			c.directPorts = make(map[string]string)
		}
		c.directPorts[tr] = port
		return "ok"
	}
	if f[0] == "skip" && len(f) == 3 {
		key, encoded, _ := strings.Cut(f[2], ":")
		if !ctSkippableCase(key) {
			return ""
		}
		detail := "test could not start on Kharej; see its local diagnostic"
		if encoded != "" {
			raw, err := base64.RawURLEncoding.DecodeString(encoded)
			if err != nil || len(raw) > 125 {
				return ""
			}
			if message := ctExtraError(errors.New(string(raw))); message != "" {
				detail = "Kharej: " + message
			}
		}
		c.mu.Lock()
		if c.skipped == nil {
			c.skipped = make(map[string]string)
		}
		c.skipped[key] = detail
		c.mu.Unlock()
		return "ok"
	}
	if f[0] == "kharej-firewall" && len(f) == 3 {
		// What the kharej's own firewall would drop, for Iran's failed rows.
		if raw, err := base64.RawURLEncoding.DecodeString(f[2]); err == nil && len(raw) <= 400 {
			c.mu.Lock()
			c.kharejFirewall = string(raw)
			c.mu.Unlock()
		}
		return "ok"
	}
	if f[0] == "carrier" && len(f) == 3 {
		c.mu.Lock()
		body := c.carriers[f[2]]
		c.mu.Unlock()
		if body != "" {
			return "carrier " + body
		}
		return ""
	}
	if f[0] == "pmtu" {
		n, err := strconv.Atoi(f[len(f)-1])
		if len(f) != 3 || err != nil || n < 0 {
			return ""
		}
		c.pmtuOnce.Do(func() { c.pmtu <- n })
		return "ok"
	}
	if f[0] == "spoof" {
		n, err := strconv.Atoi(f[len(f)-1])
		if len(f) != 3 || err != nil || n < 0 {
			return ""
		}
		// Asked again when an answer was lost; the first count is the count.
		c.spoofOnce.Do(func() { c.spoofArrived <- n })
		return "ok"
	}
	if f[0] == "hello" && (len(f) == 2 || len(f) == 3 && f[2] == "staged-spoof") {
		c.mu.Lock()
		if c.peer == "" {
			c.peer = strings.TrimPrefix(from, "::ffff:")
			c.stagedSpoof = len(f) == 3
		}
		c.mu.Unlock()
		c.joinOne.Do(func() { close(c.joined) })
		return "ok"
	}
	if len(f) != 2 {
		return ""
	}
	switch f[0] {
	case "watch":
		return "ok"
	case "config":
		c.mu.Lock()
		cfg := c.config
		c.mu.Unlock()
		if cfg == "" {
			return ""
		}
		return "config " + cfg
	case "spoof-stage", "spoof-ready":
		c.mu.Lock()
		open := c.spoofOpen && c.stagedSpoof
		c.mu.Unlock()
		if !open {
			return "wait"
		}
		if f[0] == "spoof-stage" {
			return "start"
		}
		c.spoofListen.Do(func() { close(c.spoofReady) })
		return "ok"
	case "result":
		c.mu.Lock()
		v, live := c.verdict, c.live
		c.mu.Unlock()
		if v == "" {
			if live == nil {
				return "wait"
			}
			raw, _ := json.Marshal(live())
			return "live " + gzipB64(raw)
		}
		return "done " + v
	}
	return ""
}

func (c *ctCoordinator) awaitSpoofReceiver(ctx context.Context) bool {
	c.mu.Lock()
	c.spoofOpen = true
	c.mu.Unlock()
	wait, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	select {
	case <-c.spoofReady:
		return ctx.Err() == nil
	case <-wait.Done():
		c.mu.Lock()
		c.spoofOpen = false
		c.mu.Unlock()
		return false
	}
}

func (c *ctCoordinator) peerAddr() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.peer
}

func (c *ctCoordinator) directPort(tr, fallback string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if port := c.directPorts[tr]; port != "" {
		return port
	}
	return fallback
}

// ctPortCarrier is a direct carrier the kharej binds a port for, which it
// checks is free before Iran is told to dial it. xdi and spoof have no port.
func ctPortCarrier(tr string) bool {
	return tr == l3.CarrierPck || tr == "sni" || tr == l3.CarrierEasyTier
}

func ctSkippableCase(value string) bool {
	if managedTransport(value) {
		return true
	} // old managed-helper command
	kind, tr, ok := strings.Cut(value, "/")
	if !ok {
		return false
	}
	var cases []string
	switch kind {
	case "direct":
		cases = connTestDirect
	case "reverse":
		cases = connTestReverse
	default:
		return false
	}
	for _, candidate := range cases {
		if tr == candidate {
			return true
		}
	}
	return false
}

func (c *ctCoordinator) failureLocked(kind, transport string) string {
	if detail := c.skipped[kind+"/"+transport]; detail != "" {
		return detail
	}
	if kind == "reverse" {
		return c.skipped[transport] // Older peers reported managed helpers by transport only.
	}
	return ""
}

func ctReportPeerSetupFailure(ctx context.Context, link ConnTestLink, key, detail string) {
	if !ctSkippableCase(key) {
		return
	}
	command := "skip " + link.Tok + " " + key
	encoded := base64.RawURLEncoding.EncodeToString([]byte(ctExtraError(errors.New(detail))))
	if reply, _ := ctAskContext(ctx, link.Host, link.Coord, command+":"+encoded); reply != "ok" {
		_, _ = ctAskContext(ctx, link.Host, link.Coord, command)
	}
}

// Check both protocols on the receiving machine. Iran's random port can be
// occupied by a completely unrelated service on Kharej, especially one with
// many UDP sockets. This check changes only the temporary test's endpoint.
func ctKharejDirectPort(ctx context.Context, link ConnTestLink, tr string, used map[int]bool) (string, error) {
	port := ctPickPort(used, true)
	if port == 0 {
		return "", errors.New("no free local listener port")
	}
	line := fmt.Sprintf("port %s %s:%d", link.Tok, tr, port)
	for attempt := 0; attempt < 3 && ctx.Err() == nil; attempt++ {
		if reply, err := ctAskContext(ctx, link.Host, link.Coord, line); err == nil && reply == "ok" {
			return strconv.Itoa(port), nil
		}
		ctSleep(ctx, time.Second)
	}
	return "", errors.New("could not announce the free Kharej listener port to Iran")
}

// setConfig sets what the kharej is told the test is.
func (c *ctCoordinator) setConfig(cfg string) {
	c.mu.Lock()
	c.config = cfg
	c.mu.Unlock()
}

// setLive hands the coordinator the running test's rows, for the kharej's
// screen.
func (c *ctCoordinator) setLive(rows func() []ConnTestResult) {
	c.mu.Lock()
	c.live = rows
	c.mu.Unlock()
}

// ctVerdict is what the kharej fetches when the test is over.
type ctVerdict struct {
	Results []ConnTestResult `json:"r"`
	Best    ConnTestBest     `json:"b"`
}

func (c *ctCoordinator) publish(results []ConnTestResult, best ConnTestBest) {
	raw, _ := json.Marshal(ctVerdict{Results: results, Best: best})
	c.mu.Lock()
	c.verdict = gzipB64(raw)
	c.mu.Unlock()
}

func (c *ctCoordinator) close() {
	c.tcp.Close()
	c.udp.Close()
	c.sockets.close()
}

func (c *ctCoordinator) stop() {
	c.mu.Lock()
	c.stopped = true
	c.mu.Unlock()
}

// A peer watches the run while it builds engines or configures helpers.
// Lost connectivity also releases its temporary tunnels before link expiry.
func ctWatchCoordinator(ctx context.Context, link ConnTestLink, stop context.CancelCauseFunc) {
	lastAnswer := time.Now()
	for ctx.Err() == nil {
		probe, cancel := context.WithTimeout(ctx, 2*time.Second)
		reply, err := ctAskContext(probe, link.Host, link.Coord, "watch "+link.Tok)
		cancel()
		if err == nil && reply == "stopped" {
			stop(errConnTestStopped)
			return
		}
		if err == nil && reply == "ok" {
			lastAnswer = time.Now()
		}
		if time.Since(lastAnswer) >= 45*time.Second {
			stop(errors.New("the Connection Test coordinator stopped responding"))
			return
		}
		ctSleep(ctx, time.Second)
	}
}

// ctAskContext puts one question to the coordinator over TCP and then UDP,
// stopping the dial and any pending reply when the test is cancelled.
func ctAskContext(ctx context.Context, host string, port int, line string) (string, error) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	var last error
	for _, network := range []string{"tcp", "udp"} {
		conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
		if err != nil {
			last = err
			continue
		}
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		stopClose := context.AfterFunc(ctx, func() { conn.Close() })
		_, err = conn.Write([]byte(line + "\n"))
		if err == nil {
			buf := make([]byte, 8192)
			var n int
			if network == "udp" {
				n, err = conn.Read(buf)
			} else {
				n, err = io.ReadFull(conn, buf)
				if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
					err = nil
				}
			}
			if err == nil && n > 0 {
				stopClose()
				conn.Close()
				return strings.TrimSpace(string(buf[:n])), nil
			}
		}
		stopClose()
		conn.Close()
		last = err
	}
	if last == nil {
		last = errors.New("no answer")
	}
	return "", last
}

// RunConnTestKharej is the kharej's side of a test: it builds its end of
// every tunnel in the link, checks in with the Iran side, waits for the
// verdict and prints it to out. live, when set, is handed the Iran side's rows
// every couple of seconds while the test runs. Everything it started is
// stopped before it returns.
func RunConnTestKharej(ctx context.Context, raw string, out io.Writer, live func([]ConnTestResult)) ([]ConnTestResult, ConnTestBest, error) {
	addr, err := parseConnTestLink(raw)
	if err != nil {
		return nil, ConnTestBest{}, err
	}
	if addr.Batch {
		var states []ConnTestPath
		progress := func(i int, path ConnTestPath) {
			for len(states) <= i {
				states = append(states, ConnTestPath{})
			}
			states[i] = path
			if live != nil {
				var rows []ConnTestResult
				for _, p := range states {
					rows = append(rows, p.Rows...)
				}
				live(rows)
			}
		}
		paths, err := runConnTestBatchesKharej(ctx, addr, out, progress)
		var rows []ConnTestResult
		for _, p := range paths {
			rows = append(rows, p.Rows...)
		}
		return rows, ConnTestSuiteBest(paths), err
	}
	if len(addr.Routes) > 0 {
		paths, err := runConnTestSuiteKharej(ctx, addr.Routes, out, nil)
		var rows []ConnTestResult
		for _, p := range paths {
			rows = append(rows, p.Rows...)
		}
		return rows, ConnTestSuiteBest(paths), err
	}
	fmt.Fprintf(out, "Fetching the test from %s...\n", addr.Host)
	fetchCtx, cancelFetch := context.WithTimeout(ctx, 3*time.Minute)
	link, err := fetchConnTestLink(fetchCtx, addr)
	cancelFetch()
	if err != nil {
		return nil, ConnTestBest{}, err
	}
	return runConnTestKharejLink(ctx, link, out, live)
}

func runConnTestKharejLink(ctx context.Context, link ConnTestLink, out io.Writer, live func([]ConnTestResult)) ([]ConnTestResult, ConnTestBest, error) {
	if display, ok := out.(interface{ configureTest(ConnTestLink) }); ok {
		display.configureTest(link)
	}
	until := time.Unix(link.Until, 0)
	if time.Now().After(until) {
		return nil, ConnTestBest{}, fmt.Errorf("this test link has expired — start a new test on the Iran server")
	}
	ctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	stopDisplay := context.AfterFunc(ctx, func() { ctDisplayStopping(out, ctStopReason(ctx, context.Cause(ctx))) })
	defer stopDisplay()
	if link.WatchStop {
		go ctWatchCoordinator(ctx, link, stop)
	}
	root := os.Geteuid() == 0

	workspace, err := ctNewWorkspace(os.TempDir())
	if err != nil {
		return nil, ConnTestBest{}, err
	}
	defer func() { workspace.close(); ctDisplayCleanup(out, workspace) }()
	dir := workspace.dir

	// The far ends of the tunnels: what the Iran side's echoes land on.
	echoes, err := ctStartEchoes(ctx, link)
	if err != nil {
		return nil, ConnTestBest{}, err
	}
	defer echoes.close()
	// A firewall here is the other half of why a carrier fails: Iran can see
	// its own, and is told about this one, for its rows.
	if note := ctFirewallNote(); note != "" {
		fmt.Fprintf(out, "Note: %s\n", note)
		_, _ = ctAskContext(ctx, link.Host, link.Coord,
			"kharej-firewall "+link.Tok+" "+base64.RawURLEncoding.EncodeToString([]byte(note)))
	}

	var engines []*ctEngine
	var stopWorker func()
	defer func() {
		var cleanup sync.WaitGroup
		cleanup.Go(func() { ctStopAll(engines) })
		if stopWorker != nil {
			cleanup.Go(stopWorker)
		}
		cleanup.Wait()
	}()
	local := map[string]string{}  // kind/transport → why this side could not run it
	caseOf := map[string]string{} // engine name → kind/transport
	interfaces := map[string]l3Spec{}
	echoTargets := map[string]string{}
	usedDirectPorts := map[int]bool{link.TCP: true, link.UDP: true, link.L3: true}
	cores := &ctCorePreparation{}
	for i, c := range link.Cases {
		if err := context.Cause(ctx); err != nil {
			return nil, ConnTestBest{}, err
		}
		fmt.Fprintf(out, "Setting up %s / %s...\n", ctKind(c.Kind), ctName(c.Tr))
		name := c.Name
		caseOf[name] = c.Kind + "/" + ctTestName(c)
		var body string
		switch c.Kind {
		case "reverse":
			if connTestNeedsRoot(c.Tr) && !root {
				local[c.Kind+"/"+ctTestName(c)] = "needs root"
				continue
			}
			if err := cores.prepare(ctx, c.Tr, link.CoreVersions); err != nil {
				local[c.Kind+"/"+c.Tr] = err.Error()
				continue
			}
			if c.Tr == "udp-padder" {
				if err := udppadder.Available(ctx); err != nil {
					local[c.Kind+"/"+c.Tr] = err.Error()
					_, _ = ctAskContext(ctx, link.Host, link.Coord, "skip "+link.Tok+" reverse/"+c.Tr)
					continue
				}
			}
			var spec TunnelSpec
			var err error
			if managedTransport(c.Tr) {
				spec, err = ctManagedClient(ctx, link, c, dir, cores)
			} else {
				spec, err = kharejFromLink(c, LinkApplyOptions{Host: link.Host})
			}
			if err != nil {
				local[c.Kind+"/"+ctTestName(c)] = err.Error()
				if managedTransport(c.Tr) {
					_, _ = ctAskContext(ctx, link.Host, link.Coord, "skip "+link.Tok+" "+c.Tr)
				}
				continue
			}
			if managedTransport(c.Tr) {
				probe := ctProbeHTTPS(ctx, spec)
				// Advisory only: the real helper still starts and must carry all
				// echoes and speed traffic. Older coordinators ignore this command.
				_, _ = ctAskContext(ctx, link.Host, link.Coord, "https-probe "+link.Tok+" "+c.Tr+":"+probe)
			}
			spec.Name = name
			body = ctQuiet(spec.Render())
		case "direct":
			if !root {
				local[c.Kind+"/"+ctTestName(c)] = "needs root"
				continue
			}
			// The tunnel the case stands for: xdi+fec is an xdi link with FEC
			// in it. Everything else keys on the case's own name.
			built := c
			built.Tr = ctDirectCarrier(c.Tr)
			if err := cores.prepare(ctx, built.Tr, link.CoreVersions); err != nil {
				local[c.Kind+"/"+c.Tr] = err.Error()
				continue
			}
			if why := ctDirectPrerequisite(built.Tr, link.Host); why != "" {
				local[c.Kind+"/"+c.Tr] = why
				continue
			}
			if built.Tr == l3.CarrierWaterWall {
				if why := ctWaterWallCore(ctx, false); why != "" {
					local[c.Kind+"/"+c.Tr] = why
					continue
				}
			}
			if built.Tr == l3.CarrierSpoof {
				// A staged case carries no host. Use the paired coordinator,
				// and never accept a source override for the receiving host.
				built.Host = link.Host
				built.SpoofReturnSources = ""
			}
			form := MirrorForPeer(built)
			form.Name = name
			if l3.PortlessLinkCarrier(built.Tr) && form.ServerAddr == "" {
				form.ServerAddr = link.Host
			}
			if link.DirectPorts && ctPortCarrier(c.Tr) {
				port, err := ctKharejDirectPort(ctx, link, c.Tr, usedDirectPorts)
				if err != nil {
					local[c.Kind+"/"+ctTestName(c)] = err.Error()
					continue
				}
				form.TunnelPort = port
			}
			spec, err := form.ToNewDirectTunnel().spec()
			if err != nil {
				local[c.Kind+"/"+ctTestName(c)] = err.Error()
				continue
			}
			spec.Name, spec.Iface = name, fmt.Sprintf("bpt%d", i)
			if spec.Carrier != l3.CarrierPck {
				if owner := l3BlockOwner(spec.LocalIP); owner != "" {
					local[c.Kind+"/"+c.Tr] = fmt.Sprintf("private test subnet overlaps tunnel %s", owner)
					continue
				}
			}
			if ctFamily(link.Host) == "IPv6" && !l3.PortlessLinkCarrier(spec.Carrier) {
				spec.Addr = net.JoinHostPort("::", addrPort(spec.Addr))
			}
			if _, body, err = directBodyFromSpec(spec); err != nil {
				local[c.Kind+"/"+ctTestName(c)] = err.Error()
				continue
			}
			echoIP := strings.SplitN(spec.LocalIP, "/", 2)[0]
			if spec.Carrier == l3.CarrierPck {
				// No TUN address: the Iran side's forwarded port reaches the
				// echo on this server's loopback.
				echoIP = "127.0.0.1"
			} else {
				interfaces[name] = spec
			}
			echoTargets[name] = echoIP
		}
		e, err := startCTEngine(dir, name, body, waterWallTestEnv(ctDirectCarrier(c.Tr), link.L3)...)
		if err != nil {
			local[c.Kind+"/"+ctTestName(c)] = err.Error()
			if managedTransport(c.Tr) {
				_, _ = ctAskContext(ctx, link.Host, link.Coord, "skip "+link.Tok+" "+c.Tr)
			}
			continue
		}
		engines = append(engines, e)
	}
	var setup sync.WaitGroup
	var setupMu sync.Mutex
	for _, e := range engines {
		setup.Go(func() {
			var detail string
			if spec, ok := interfaces[e.name]; ok {
				detail = ctWaitTestInterface(ctx, e, spec)
			} else {
				detail = ctEngineSetupFailure(e)
			}
			if ip := echoTargets[e.name]; detail == "" && ip != "" {
				if err := echoes.l3(ctx, ip, link.L3); err != nil {
					detail = "cannot bind the tunnel echo: " + err.Error()
				}
			}
			if detail != "" {
				setupMu.Lock()
				local[caseOf[e.name]] = detail
				setupMu.Unlock()
			}
		})
	}
	setup.Wait()
	fmt.Fprintf(out, "Started %d test tunnels to %s (preset %s). Checking in with the Iran server...\n",
		len(engines), link.Host, link.Preset)
	// Setup failures belong in skipped rows on both machines. Older Iran
	// versions understand only the managed-helper skip command.
	if link.DirectPorts {
		for key, detail := range local {
			ctReportPeerSetupFailure(ctx, link, key, detail)
		}
	}

	if link.pairKey != "" {
		stopWorker = ctStartExtraWorker(ctx, link, out, dir, cores)
	}
	// Checking in: every few seconds until the Iran side hears it.
	hello := "hello " + link.Tok
	if link.StagedSpoofSource != "" {
		hello += " staged-spoof"
	}
	for {
		reply, err := ctAskContext(ctx, link.Host, link.Coord, hello)
		if err == nil && reply == "stopped" {
			return nil, ConnTestBest{}, errConnTestStopped
		}
		if err == nil && reply == "ok" {
			break
		}
		if ctx.Err() != nil {
			if cause := context.Cause(ctx); !errors.Is(cause, context.DeadlineExceeded) && !errors.Is(cause, context.Canceled) {
				return nil, ConnTestBest{}, cause
			}
			return nil, ConnTestBest{}, ctCoordinatorFailure(link.Host, link.Coord)
		}
		ctSleep(ctx, 3*time.Second)
	}
	if link.SpoofSrc != "" || link.StagedSpoofSource != "" {
		if why := ctStrictRPFilter(); why != "" {
			local["spoof/"+ctSpoofToKharej] = why
			fmt.Fprintf(out, "  IP spoofing: %s\n", why)
		}
		if !root {
			local["spoof/"+ctSpoofToIran] = "sending forged probes needs root here"
		}
		go ctKharejSpoof(ctx, link, root)
	}
	if link.LatencyOnly {
		fmt.Fprintln(out, "Iran is checking connectivity and round-trip time.")
	} else {
		go ctKharejPMTU(ctx, link)
		fmt.Fprintln(out, "Iran is measuring payload delivery and stability before measuring speeds.")
	}

	// The verdict, and the rows as they fill until it comes.
	for {
		ctSleep(ctx, time.Second)
		for _, e := range engines {
			// Kept for the verdict rather than printed: a line written here
			// would land in the middle of the live table.
			if gone, why := e.exited(); gone && local[caseOf[e.name]] == "" {
				key := caseOf[e.name]
				local[key] = "the test engine stopped: " + why
				if link.DirectPorts {
					ctReportPeerSetupFailure(ctx, link, key, local[key])
				}
			}
		}
		reply, err := ctAskContext(ctx, link.Host, link.Coord, "result "+link.Tok)
		if err == nil && reply == "stopped" {
			return nil, ConnTestBest{}, errConnTestStopped
		}
		if err == nil && strings.HasPrefix(reply, "live ") && live != nil {
			if raw, err := unGzipB64(strings.TrimPrefix(reply, "live ")); err == nil {
				var rows []ConnTestResult
				if json.Unmarshal(raw, &rows) == nil {
					live(rows)
				}
			}
			continue
		}
		if err == nil && strings.HasPrefix(reply, "done ") {
			raw, err := unGzipB64(strings.TrimPrefix(reply, "done "))
			if err != nil {
				return nil, ConnTestBest{}, fmt.Errorf("the verdict arrived damaged — read it on the Iran server")
			}
			var v ctVerdict
			if err := json.Unmarshal(raw, &v); err != nil {
				return nil, ConnTestBest{}, fmt.Errorf("the verdict arrived damaged — read it on the Iran server")
			}
			for i, r := range v.Results {
				if why := local[r.Kind+"/"+r.Transport]; why != "" && r.Status != ctOK && !strings.HasPrefix(r.Detail, "Kharej: ") {
					v.Results[i].Detail = strings.TrimPrefix(v.Results[i].Detail+"; kharej: "+ctExtraError(errors.New(why)), "; ")
				}
			}
			return v.Results, v.Best, nil
		}
		if ctx.Err() != nil {
			if cause := context.Cause(ctx); !errors.Is(cause, context.DeadlineExceeded) && !errors.Is(cause, context.Canceled) {
				return nil, ConnTestBest{}, cause
			}
			return nil, ConnTestBest{}, fmt.Errorf("the verdict never arrived from the Iran server — read it there")
		}
	}
}

// ctEchoes are the kharej's echo servers.
type ctEchoes struct {
	mu      sync.Mutex
	closers []io.Closer
	closed  bool
}

func ctStartEchoes(ctx context.Context, link ConnTestLink) (*ctEchoes, error) {
	e := &ctEchoes{}
	tl, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(link.TCP)))
	if err != nil {
		return nil, fmt.Errorf("port %d is taken on this server — start a new test on the Iran server: %w", link.TCP, err)
	}
	e.add(tl)
	go ctServeTCPEcho(tl, e)
	ul, err := net.ListenPacket("udp", net.JoinHostPort("127.0.0.1", strconv.Itoa(link.UDP)))
	if err != nil {
		e.close()
		return nil, fmt.Errorf("port %d is taken on this server — start a new test on the Iran server: %w", link.UDP, err)
	}
	e.add(ul)
	go ctServeUDPEcho(ul)
	return e, nil
}

// l3 confirms that the direct tunnel's private echo address can be bound.
func (e *ctEchoes) l3(ctx context.Context, ip string, port int) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// The download's sender: BBR as on the Iran side (see ctDial).
	lc := net.ListenConfig{Control: network.CongestionControl}
	address := net.JoinHostPort(ip, strconv.Itoa(port))
	for {
		l, err := lc.Listen(ctx, "tcp", address)
		if err == nil {
			e.add(l)
			go ctServeTCPEcho(l, e)
			return nil
		}
		if ctx.Err() != nil {
			return err
		}
		ctSleep(ctx, 125*time.Millisecond)
	}
}

func (e *ctEchoes) add(c io.Closer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		c.Close()
		return
	}
	e.closers = append(e.closers, c)
}

func (e *ctEchoes) remove(c io.Closer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, current := range e.closers {
		if current == c {
			e.closers = append(e.closers[:i], e.closers[i+1:]...)
			return
		}
	}
}

func (e *ctEchoes) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	for _, c := range e.closers {
		c.Close()
	}
	e.closers = nil
}

func ctServeTCPEcho(l net.Listener, owners ...*ctEchoes) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		for _, owner := range owners {
			owner.add(c)
		}
		go func() {
			defer c.Close()
			defer func() {
				for _, owner := range owners {
					owner.remove(c)
				}
			}()
			ctServeSpeedOrEcho(c)
		}()
	}
}

func ctServeUDPEcho(l net.PacketConn) {
	buf := make([]byte, 65535)
	for {
		n, from, err := l.ReadFrom(buf)
		if err != nil {
			return
		}
		_, _ = l.WriteTo(buf[:n], from)
	}
}

// ctIPv4 is host as an IPv4 address, resolving a name; empty when there is none.
func ctIPv4(host string) string {
	return ctIPv4Context(context.Background(), host)
}

func ctIPv4Context(ctx context.Context, host string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.To4() != nil {
			return ip.String()
		}
		return ""
	}
	ips, _ := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	for _, ip := range ips {
		if ip.To4() != nil {
			return ip.String()
		}
	}
	return ""
}

// ctStrictRPFilter says why this server would drop the spoof carrier's
// packets on arrival, when a strict reverse-path filter would: a forged
// source fails the check and the kernel discards it before the carrier sees
// it. Empty when the filter is loose or off.
func ctStrictRPFilter() string {
	b, err := os.ReadFile("/proc/sys/net/ipv4/conf/all/rp_filter")
	if err != nil || strings.TrimSpace(string(b)) != "1" {
		return ""
	}
	return "rp_filter is strict (1) on this server, which drops forged sources on arrival — " +
		"run: sysctl -w net.ipv4.conf.all.rp_filter=2 (and on the receiving interface), then test again"
}

// ctShortErr is an error without the addresses a net error repeats.
func ctShortErr(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 && strings.Contains(msg[:i], "->") {
		head, _, _ := strings.Cut(msg, ": ")
		return head + ": " + msg[i+2:]
	}
	return msg
}
