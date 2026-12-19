// Package cli is the non-interactive face of the same operations the menu
// offers.
//
// Everything BackPack does from a terminal has until now gone through
// internal/menu: 1,400 lines that read stdin and write stdout directly. That
// shape has two costs and they are the same cost seen from two sides. Nothing
// can drive it, so nothing tests it — it is the largest package in the tree
// with no test file. And nothing can script it, so the answer to "how do I
// check every server's tunnels from cron" has been "you cannot".
//
// The fix is not to test the menu. It is to give the same operations an entry
// point that has no I/O in it at all:
//
//	Run(args) -> Result{Out, Err, Code}
//
// That is the whole interface. Everything a caller needs to know is in it, the
// behaviour behind it is the same manage package the menu and the panel both
// call, and a test drives it by passing a string slice and reading a struct.
// main.go does the printing and the exiting, which is the only part that
// genuinely needs a process.
//
// It is deliberately thin over manage rather than a second home for logic:
// manage is already the seam the panel and the menu meet at, and a third caller
// that reimplemented any of it would be a third place for the answers to
// diverge. What lives here is what a command line needs and a menu does not —
// parsing arguments, choosing between human and machine output, and deciding
// an exit code.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/gostcore"
	"github.com/backpack/backpack/internal/gostdirect"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/metrics"
	"github.com/backpack/backpack/internal/tunhist"
	"github.com/backpack/backpack/internal/webui"
)

// Result is everything a command produced: what to print, what to print on
// stderr, and what to exit with.
//
// Returned rather than written so the whole surface is testable without a
// process, a pipe or a captured os.Stdout.
type Result struct {
	Out  string
	Err  string
	Code int
}

func ok(out string) Result { return Result{Out: out} }

func fail(code int, format string, a ...any) Result {
	return Result{Err: fmt.Sprintf(format, a...), Code: code}
}

// Exit codes. Distinguished so a script can tell "you asked wrongly" from "the
// thing you asked about is unhealthy", which is the distinction cron cares
// about.
const (
	CodeOK        = 0
	CodeUsage     = 2
	CodeNotFound  = 3
	CodeUnhealthy = 4
	CodeFailed    = 1
)

const usage = `backpack — non-interactive commands

  backpack tunnel list [--json]         every tunnel and its state
  backpack tunnel status <name> [--json]  one tunnel: state, peer, and what it has carried
  backpack tunnel reset-usage <name> | --all
                                        set what a tunnel has carried back to zero (restarts it)
  backpack check -c <file>              validate a config without starting it
  backpack link apply [--name N] [--host IP] [--move-peer] '<setup link>'
  backpack link remove [--name N] '<removal link>'
  backpack link update [--name N] '<edit link>'
                                        build and start the tunnel a setup link describes
  backpack proxy enable <socks5|http> <port> [--user U --pass P]
  backpack proxy disable | status [--json]
                                        the built-in proxy a tunnel's port forwards to
  backpack waterwall update '<update token>'
  backpack waterwall install
                                        install the selected WaterWall release on Kharej
  backpack daggerconnect update <version>
  backpack daggerconnect install
  backpack backhaul update <version>
  backpack backhaul install
  backpack pengutunnel update <version>
  backpack pengutunnel install
  backpack udp-padder update <version>
  backpack udp-padder install
  backpack easy-mesh update <version>
  backpack easy-mesh install
  backpack matrix update <version>
  backpack matrix install
  backpack sing-box install | update <version>
  backpack xray install
  backpack gost-2 install | update <version>
  backpack gost-3 install | update <version>
  backpack network optimizer apply '<token>'
                                        run Ubuntu Optimizer on Kharej
  backpack network netspeed enable       enable BBR on the running kernel
  backpack network netspeed disable      use a non-BBR TCP default
  backpack network netspeed bbr3        check BBRv3 or review a kernel installation
  backpack network netspeed apply '<token>'
                                        apply a TCP acceleration action on Kharej
  backpack network icmp status
  backpack network icmp apply '<token>'
                                        set IPv4 ping replies until reboot
  backpack version [--json]
  backpack commands                     show the command guide
  backpack cores download --all | <core>  download and install missing cores
  backpack cores update --all | <core>    update to the latest stable release
  sudo backpack -update                 update BackPack and the panel

Run backpack with no arguments for the interactive menu.
Exit codes: 0 ok, 1 failed, 2 usage, 3 not found, 4 unhealthy.
`

// Run performs one command. It touches no files of its own and prints nothing;
// everything it did is in the Result.
func Run(args []string) Result {
	// --json is a flag and a flag works wherever it is written, including
	// before the command. Lifted out here and put back on the tail so the
	// handlers below still see it exactly as they did.
	asJSON, args := takeJSONFlag(args)
	if len(args) == 0 {
		return Result{Out: usage, Code: CodeUsage}
	}
	if asJSON {
		args = append(append([]string{}, args...), "--json")
	}
	switch args[0] {
	case "commands":
		if len(args) != 1 {
			return fail(CodeUsage, "use backpack commands\n")
		}
		return ok(CommandGuide())
	case "cores":
		return runCores(args[1:])
	case "network":
		return runNetwork(args[1:])
	case "tunnel":
		return runTunnel(args[1:])
	case "check":
		return runCheck(args[1:])
	case "link":
		return runLink(args[1:])
	case "proxy":
		return runProxy(args[1:])
	case "waterwall":
		return runWaterWall(args[1:])
	case "daggerconnect":
		return runDaggerConnect(args[1:])
	case "backhaul":
		return runBackhaul(args[1:])
	case "pengutunnel":
		return runPenguTunnel(args[1:])
	case "paqet":
		return runPaqet(args[1:])
	case "pahlavi":
		return runPahlavi(args[1:])
	case "ctunnel":
		return runCTunnel(args[1:])
	case "cptunnel":
		return runCPTunnel(args[1:])
	case "udp2raw":
		return runUDP2Raw(args[1:])
	case "wattunnel":
		return runWatTunnel(args[1:])
	case "eztunnel":
		return runEZTunnel(args[1:])
	case "vortexl2":
		return runVortexL2(args[1:])
	case "gretap":
		return runGretap(args[1:])
	case "udp-padder":
		return runUDPPadder(args[1:])
	case "easy-mesh":
		return runEasyMesh(args[1:])
	case "matrix":
		return runMatrix(args[1:])
	case "sing-box":
		return runSingBox(args[1:])
	case "xray":
		return runXray(args[1:])
	case "gost-2":
		return runGostCore(gostcore.V2, args[1:])
	case "gost-3":
		return runGostCore(gostcore.V3, args[1:])
	case "version":
		return runVersion(args[1:])
	case "help", "-h", "--help":
		return ok(usage)
	}
	return fail(CodeUsage, "unknown command %q\n\n%s", args[0], usage)
}

func runTunnel(args []string) Result {
	if len(args) == 0 {
		return fail(CodeUsage, "tunnel needs a subcommand: list, status or reset-usage\n")
	}
	asJSON, rest := takeJSONFlag(args[1:])
	switch args[0] {
	case "list":
		if len(rest) != 0 {
			return fail(CodeUsage, "tunnel list takes no arguments\n")
		}
		return tunnelList(asJSON)
	case "status":
		if len(rest) != 1 {
			return fail(CodeUsage, "tunnel status needs exactly one tunnel name\n")
		}
		return tunnelStatus(rest[0], asJSON)
	case "reset-usage":
		if len(rest) != 1 {
			return fail(CodeUsage, "tunnel reset-usage needs one tunnel name, or --all\n")
		}
		return tunnelResetUsage(rest[0])
	}
	return fail(CodeUsage, "unknown tunnel subcommand %q\n", args[0])
}

// resetUsage and resetAllUsage are variables so a test can see what would
// have been reset without a systemd to restart the tunnels with.
var (
	resetUsage    = manage.ResetTunnelUsage
	resetAllUsage = manage.ResetAllUsage
)

// tunnelResetUsage is `tunnel reset-usage <name> | --all` (#106).
func tunnelResetUsage(target string) Result {
	if !isRoot() {
		return fail(CodeFailed, "tunnel reset-usage restarts the tunnel: run it as root (sudo)\n")
	}
	if target == "--all" {
		reset, err := resetAllUsage()
		out := ""
		for _, name := range reset {
			out += "✓ " + name + " starts counting from zero.\n"
		}
		if err != nil {
			return Result{Out: out, Err: err.Error() + "\n", Code: CodeFailed}
		}
		if out == "" {
			out = "No tunnels.\n"
		}
		return ok(out)
	}
	if strings.HasPrefix(target, "-") {
		return fail(CodeUsage, "unknown flag %q: tunnel reset-usage takes a tunnel name or --all\n", target)
	}
	if _, found := manage.Find(target); !found {
		return fail(CodeNotFound, "no tunnel named %q\n", target)
	}
	if _, err := resetUsage(target); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok("✓ " + target + " starts counting from zero.\n")
}

// tunnelView is one tunnel as this package reports it. A named type rather than
// a map so the JSON shape is something a script can rely on across versions.
type tunnelView struct {
	TrafficSource string `json:"traffic_source,omitempty"`
	LatencySource string `json:"latency_source,omitempty"`

	Name      string   `json:"name"`
	Role      string   `json:"role"`
	Transport string   `json:"transport"`
	Addr      string   `json:"addr"`
	Ports     []string `json:"ports,omitempty"`
	State     string   `json:"state"`
	Detail    string   `json:"detail,omitempty"`

	ID        string `json:"id,omitempty"`
	LatencyMS *int   `json:"latency_ms,omitempty"`

	// Traffic is what the tunnel has actually carried, when the engine has
	// written a snapshot recently enough to mean anything.
	//
	// It was not here, and writing the troubleshooting runbook is what made
	// that obvious: the first question about a tunnel that looks healthy is
	// whether it is *moving* anything, and the second is which direction has
	// stopped. Neither could be answered from a terminal. "state: online" is
	// exactly the answer that is wrong in the failure this product cares about
	// most — a tunnel that holds its control channel and carries nothing.
	Traffic *trafficView `json:"traffic,omitempty"`

	// LocalService is the last hop, when the client has found it failing. The
	// tunnel can be perfectly healthy and every connection die one step past
	// the end of it, and this is the only place that says so.
	LocalService string `json:"local_service,omitempty"`

	// Uptime over the last week, when there is enough history to say. Absent
	// rather than zero for a tunnel nothing has sampled yet: not measured is
	// not the same as down, and a young tunnel reported at 3% is a number
	// somebody will act on.
	Uptime *uptimeView `json:"uptime,omitempty"`
}

// uptimeView carries the percentage with the number of checks behind it.
//
// Both, always. A percentage without its sample size is how "100% uptime" comes
// to mean "we have looked once" — and this is the figure an operator repeats to
// whoever is paying them.
type uptimeView struct {
	Percent float64 `json:"percent"`
	Checks  int     `json:"checks"`
	Window  string  `json:"window"`
}

// trafficView is the tunnel's counters, plus the derived answer the counters
// are read for.
type trafficView struct {
	BytesIn  uint64 `json:"bytes_in"`
	BytesOut uint64 `json:"bytes_out"`
	// Peer is the far end, when the transport knows it.
	Peer string `json:"peer,omitempty"`
	// Age is how long ago the engine wrote these, in seconds. A reading nobody
	// can date is a reading nobody can use.
	Age int64 `json:"age_seconds"`
}

func viewOf(t manage.Tunnel, h manage.Health) tunnelView {
	v := tunnelView{
		Name: t.Name, Role: t.Role, Transport: t.Transport, Addr: t.Addr,
		Ports: manage.VisiblePorts(t.Ports, manage.TunnelToken(t.Name)),
		State: h.State, Detail: h.Detail,
	}
	attachTraffic(&v, t.Name)
	attachUptime(&v, t.Name)
	return v
}

// trafficWindow is how old a snapshot may be and still be reported.
//
// Longer than the engine's write interval by enough to survive a slow machine,
// short enough that a stopped tunnel's last reading is not presented as
// current. An older one is left out entirely rather than shown with a caveat:
// a figure on the screen is read as now.
const trafficWindow = 2 * time.Minute

// stateDir is where the engines leave their snapshots. A variable rather than
// app.ConfigDir directly so a test can point it at a temp directory — the
// alternative is a status command that can only be tested on a machine that is
// actually running tunnels.
var stateDir = app.ConfigDir

func attachTraffic(v *tunnelView, name string) {
	snap, err := metrics.Read(stateDir, name)
	if err != nil {
		return
	}
	age := time.Since(snap.Taken)
	if age > trafficWindow || age < 0 {
		return
	}
	v.Traffic = &trafficView{
		BytesIn: snap.BytesIn, BytesOut: snap.BytesOut,
		Peer: snap.Peer, Age: int64(age.Seconds()),
	}
	// The last hop, named the way an operator can act on it: which address,
	// what shape of failure, and how many connections have died that way. A
	// refusal is a service that is not running; a timeout is usually a firewall
	// on the same machine, and the two have different fixes.
	if ls := snap.LocalService; ls != nil && ls.Why != "" {
		v.LocalService = fmt.Sprintf("%s %s (%d failed)", ls.Addr, ls.Why, ls.Failures)
	}
}

// uptimeWindow is what `tunnel status` reports over.
//
// A week rather than a month: it is long enough to cover a bad night and short
// enough that a tunnel fixed on Monday does not read as broken all week. The
// JSON says which window it is, so a script is never guessing.
const uptimeWindow = 7 * 24 * time.Hour

func attachUptime(v *tunnelView, name string) {
	pct, checks, ok := tunhist.UptimeOf(name, uptimeWindow)
	if !ok {
		return
	}
	v.Uptime = &uptimeView{Percent: pct, Checks: checks, Window: "7d"}
}

func tunnelList(asJSON bool) Result {
	tunnels := manage.List()
	health := manage.AllHealth()

	helpers := webui.HelperReadings(tunnels, health)
	views := make([]tunnelView, 0, len(tunnels))
	for _, t := range tunnels {
		v := viewOf(t, health[t.Name])
		if r, ok := helpers[t.Name]; ok {
			attachReading(&v, r)
		}
		views = append(views, v)
	}
	for _, row := range webui.LocalRoutedReadings() {
		views = append(views, routedTunnelView(row))
	}
	sort.SliceStable(views, func(i, j int) bool { return views[i].Name < views[j].Name })

	if asJSON {
		return jsonResult(views)
	}
	if len(views) == 0 {
		return ok("no tunnels configured\n")
	}
	var b strings.Builder
	for _, v := range views {
		fmt.Fprintf(&b, "%-20s %-7s %-9s %-24s %s\n", v.Name, v.Role, v.Transport, v.Addr, v.State)
	}
	return ok(b.String())
}

func routedTunnelView(row webui.TunnelInfo) tunnelView {
	v := tunnelView{ID: row.RoutedID, Name: row.Name, Role: row.Role, Transport: row.Transport,
		Addr: row.Addr, State: row.State, Detail: row.StateDetail}
	if row.Ports != "" {
		v.Ports = strings.Split(row.Ports, ", ")
	}
	attachReading(&v, row)
	return v
}

func attachReading(v *tunnelView, row webui.TunnelInfo) {
	v.TrafficSource, v.LatencySource = row.TrafficSource, row.LatencySource
	if row.Ping >= 0 {
		v.LatencyMS = &row.Ping
	}
	if row.HasInterfaceTraffic || ((row.TrafficSource != "" || row.BytesTotal != "") && time.Since(row.TrafficTaken) <= trafficWindow) {
		v.Traffic = &trafficView{BytesIn: row.InBytes, BytesOut: row.OutBytes,
			Peer: row.PeerIP, Age: max(0, int64(time.Since(row.TrafficTaken).Seconds()))}
	}
}

func metricsLabel(s string) string {
	if s == "" {
		return ""
	}
	return " (" + s + ")"
}

func tunnelStatus(name string, asJSON bool) Result {
	var v tunnelView
	if t, found := manage.Find(name); found {
		h := manage.TunnelHealth(t)
		v = viewOf(t, h)
		if row, ok := webui.HelperReadings([]manage.Tunnel{t}, map[string]manage.Health{name: h})[name]; ok {
			attachReading(&v, row)
		}
	} else {
		for _, row := range webui.LocalRoutedReadings() {
			if row.RoutedID == name || row.Name == name {
				if v.ID != "" {
					return fail(CodeUsage, "multiple routed tunnels named %q; use the ID from tunnel list --json\n", name)
				}
				v = routedTunnelView(row)
			}
		}
		if v.ID == "" {
			return fail(CodeNotFound, "no tunnel named %q\n", name)
		}
	}

	r := Result{}
	if asJSON {
		r = jsonResult(v)
	} else {
		var b strings.Builder
		fmt.Fprintf(&b, "name      %s\nrole      %s\ntransport %s\naddress   %s\nstate     %s\n",
			v.Name, v.Role, v.Transport, v.Addr, v.State)
		if v.Detail != "" {
			fmt.Fprintf(&b, "detail    %s\n", v.Detail)
		}
		if len(v.Ports) > 0 {
			fmt.Fprintf(&b, "ports     %s\n", strings.Join(v.Ports, ", "))
		}
		if v.LatencyMS != nil {
			fmt.Fprintf(&b, "latency   %d ms\n", *v.LatencyMS)
		}
		if t := v.Traffic; t != nil {
			if t.Peer != "" {
				fmt.Fprintf(&b, "peer      %s\n", t.Peer)
			}
			fmt.Fprintf(&b, "carried   %s in, %s out (%ds ago)%s\n",
				humanBytes(t.BytesIn), humanBytes(t.BytesOut), t.Age, metricsLabel(v.TrafficSource))
		}
		if v.LocalService != "" {
			fmt.Fprintf(&b, "last hop  %s\n", v.LocalService)
		}
		if u := v.Uptime; u != nil {
			// The sample count is printed, not just the percentage. "100%
			// over 12 checks" and "100% over 2,016" are different claims.
			fmt.Fprintf(&b, "uptime    %.2f%% over %s (%d checks)\n",
				u.Percent, u.Window, u.Checks)
		}
		r = ok(b.String())
	}
	// The exit code carries the answer as well as the output, so `backpack
	// tunnel status x >/dev/null || alert` is a whole monitoring integration.
	if v.State != "online" {
		r.Code = CodeUnhealthy
	}
	return r
}

// EngineCheck is the engine's own load-time validation of a config file —
// the checks that decide whether `backpack -c` starts, machine-dependent ones
// included. It lives in package cmd, which this package cannot import, so
// main installs it; nil leaves check to its static checks alone.
var EngineCheck func(path string) error

// unparsable reports whether the static checks stopped at a parse failure.
func unparsable(problems []string) bool {
	return len(problems) == 1 && strings.HasPrefix(problems[0], manage.ConfigUnparsable)
}

// runCheck validates a config file without starting anything.
//
// The gap it closes: the engine validates thoroughly at load and does it by
// exiting, which is right for a supervisor and useless for somebody who has
// just hand-edited a file and would like to know *before* restarting a tunnel
// that currently works. The reload path makes that worse in the other
// direction — a file that does not parse is ignored and the tunnel keeps
// running on the old one, quietly.
func runCheck(args []string) Result {
	asJSON, rest := takeJSONFlag(args)
	var path string
	for i := 0; i < len(rest); i++ {
		if rest[i] == "-c" || rest[i] == "--config" {
			if i+1 >= len(rest) {
				return fail(CodeUsage, "-c needs a file\n")
			}
			path = rest[i+1]
			i++
			continue
		}
		if path == "" {
			path = rest[i] // `backpack check file.toml` as well as `-c file.toml`
			continue
		}
		return fail(CodeUsage, "check takes one config file\n")
	}
	if path == "" {
		return fail(CodeUsage, "check needs a config file: backpack check -c /etc/backpack/x.toml\n")
	}

	problems := manage.ValidateConfigFile(path)
	// Then the engine's own verdict, from the same code that decides whether
	// the tunnel starts: its load-time checks, including the ones only this
	// machine can answer. Skipped for a file that does not parse, which the
	// first check has already said.
	if EngineCheck != nil && !unparsable(problems) {
		if err := EngineCheck(path); err != nil {
			problems = append(problems, "the engine would refuse to start it on this machine: "+err.Error())
		}
	}

	if asJSON {
		r := jsonResult(struct {
			File     string   `json:"file"`
			OK       bool     `json:"ok"`
			Problems []string `json:"problems"`
		}{path, len(problems) == 0, problems})
		if len(problems) > 0 {
			r.Code = CodeFailed
		}
		return r
	}
	if len(problems) == 0 {
		if EngineCheck == nil {
			return ok(path + ": looks valid\n" +
				"(checks that need this machine — raw sockets, interfaces, iptables — are " +
				"made by the engine when the tunnel starts)\n")
		}
		return ok(path + ": looks valid, and the engine would start it on this machine\n")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d problem(s)\n", path, len(problems))
	for _, p := range problems {
		fmt.Fprintf(&b, "  - %s\n", p)
	}
	return Result{Err: b.String(), Code: CodeFailed}
}

func runVersion(args []string) Result {
	asJSON, rest := takeJSONFlag(args)
	if len(rest) != 0 {
		return fail(CodeUsage, "version takes no arguments\n")
	}
	if asJSON {
		return jsonResult(struct {
			Version string `json:"version"`
			Source  string `json:"source"`
			Licence string `json:"licence"`
		}{app.Version, app.SourceURL, "AGPL-3.0"})
	}
	return ok(app.Version + "\n" + app.SourceURL + "\n")
}

func jsonResult(v any) Result {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fail(CodeFailed, "could not render the answer: %v\n", err)
	}
	return ok(string(b) + "\n")
}

// takeJSONFlag pulls --json out of an argument list wherever it appears, so it
// can be written before or after the thing it applies to.
func takeJSONFlag(args []string) (bool, []string) {
	out := make([]string, 0, len(args))
	found := false
	for _, a := range args {
		if a == "--json" || a == "-json" {
			found = true
			continue
		}
		out = append(out, a)
	}
	return found, out
}

// IsCommand reports whether a first argument belongs to this package.
//
// main.go asks before the flag package sees the arguments, because a
// subcommand with arguments of its own would otherwise be reported as an
// unknown flag. Keeping the list here rather than in main is what stops the two
// drifting — a command added below is routable immediately.
func IsCommand(s string) bool {
	switch s {
	case "commands", "cores", "network", "paqet", "pahlavi", "ctunnel", "cptunnel", "wattunnel", "eztunnel", "vortexl2", "gretap", "udp2raw", "tunnel", "check", "version", "link", "proxy", "waterwall", "daggerconnect", "backhaul", "pengutunnel", "udp-padder", "easy-mesh", "matrix", "gost-2", "gost-3", "sing-box", "xray":
		return true
	}
	return false
}

// humanBytes renders a counter the way somebody reading a terminal wants it.
//
// Exact bytes are the right thing in JSON, where something is going to do
// arithmetic on them, and the wrong thing on a screen, where the question is
// "is this number big" and 1503238553 does not answer it.
func humanBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for v := n / unit; v >= unit && exp < 4; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTP"[exp])
}

// applyLink and awaitLink are what `link apply` calls; variables so a test can
// see what it would have done without a machine to do it on.
var (
	applyLink  = manage.ApplySetupLink
	awaitLink  = manage.AwaitLinkedTunnel
	removeLink = manage.RemoveLinkedPeer
	isRoot     = func() bool { return os.Geteuid() == 0 }
	// runConnTest is the kharej's side of a Connection Test, printing as it
	// goes: a test takes minutes and the person running it should see it move.
	runConnTest = manage.RunConnTestKharejTUI
)

// linkAwait is how long `link apply` waits to see the tunnel reach the far end.
var linkAwait = 25 * time.Second

// runLink is `backpack link apply`: the kharej end of a tunnel from the setup
// link the Iran server printed, with nothing asked. It is also what the
// one-line install runs once Backpack is on the machine.
func runLink(args []string) Result {
	if len(args) > 0 && args[0] == "remove" {
		return runLinkRemove(args[1:])
	}
	if len(args) > 0 && args[0] == "update" {
		return runLinkUpdate(args[1:])
	}
	if len(args) == 0 || args[0] != "apply" {
		return fail(CodeUsage, "link needs a subcommand: apply, remove or update\n\n%s", usage)
	}
	var o manage.LinkApplyOptions
	var link string
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		switch a := rest[i]; {
		case a == "--move-peer":
			o.MovePeer = true
		case a == "--name" || a == "--host":
			if i+1 >= len(rest) {
				return fail(CodeUsage, "%s needs a value\n", a)
			}
			if a == "--name" {
				o.Name = rest[i+1]
			} else {
				o.Host = rest[i+1]
			}
			i++
		case strings.HasPrefix(a, "--name="):
			o.Name = strings.TrimPrefix(a, "--name=")
		case strings.HasPrefix(a, "--host="):
			o.Host = strings.TrimPrefix(a, "--host=")
		case strings.HasPrefix(a, "-"):
			return fail(CodeUsage, "unknown option %q\n", a)
		default:
			// A link split by the shell or by a paste arrives as several
			// arguments; they are one link.
			link += a
		}
	}
	if strings.TrimSpace(link) == "" {
		return fail(CodeUsage, "link apply needs the setup link: backpack link apply 'backpack://…'\n")
	}
	if manage.IsConnTestLink(link) {
		if o.MovePeer {
			return fail(CodeUsage, "--move-peer requires an Iran tunnel Setup link\n")
		}
		// A Connection Test link from the Iran server: nothing is installed,
		// the test tunnels run for a few minutes and the verdict is printed.
		if !runConnTest(link) {
			return Result{Code: CodeFailed}
		}
		return ok("")
	}
	if !isRoot() {
		return fail(CodeFailed, "link apply creates a tunnel and its service: run it as root (sudo)\n")
	}

	done, err := applyLink(link, o)
	if err != nil {
		var conflict *gostdirect.NameConflictError
		if errors.As(err, &conflict) {
			return fail(CodeFailed, "\n  %s\n  %s GOST tunnel %q already exists.\n    Choose another name on Iran or remove the existing tunnel.\n",
				paint("1", "Backpack · setup link"), paint("31", "✕"), conflict.Name)
		}
		return fail(CodeFailed, "could not set up the tunnel: %v\n", err)
	}
	return ReportLink(done)
}

func runLinkRemove(args []string) Result {
	var name string
	if len(args) == 3 && args[0] == "--name" {
		name, args = args[1], args[2:]
	}
	if len(args) != 1 {
		return fail(CodeUsage, "use backpack link remove [--name N] '<removal link>'\n")
	}
	if !isRoot() {
		return fail(CodeFailed, "run the removal command as root (sudo) on Kharej\n")
	}
	removed, err := removeLink(args[0], name)
	header := "\n  " + paint("1", "Backpack · remove tunnel") + "\n"
	if err != nil {
		return fail(CodeFailed, "%s  %s %v\n", header, paint("31", "✕"), err)
	}
	return ok(fmt.Sprintf("%s  %s Removed %q from Kharej.\n", header, paint("32", "✓"), removed))
}

func runLinkUpdate(args []string) Result {
	var name string
	if len(args) == 3 && args[0] == "--name" {
		name, args = args[1], args[2:]
	}
	if len(args) != 1 {
		return fail(CodeUsage, "use backpack link update [--name N] '<edit link>'\n")
	}
	if !isRoot() {
		return fail(CodeFailed, "run the update command as root (sudo) on Kharej\n")
	}
	updated, err := manage.ApplyHelperPeerEdit(args[0], name)
	if err != nil {
		return fail(CodeFailed, "could not update the Kharej tunnel: %v\n", err)
	}
	return ok(fmt.Sprintf("Updated Kharej tunnel %q.\n", updated))
}

// Progress, when set, receives the lines of a long command as they happen —
// main.go points it at the terminal, so "waiting for the Iran server" is on the
// screen while it waits rather than after. Unset, everything lands in the
// Result, which is what a test reads.
var Progress func(string)

// Color turns on the terminal's colours in reports; main.go sets it when the
// output is a terminal.
var Color bool

func paint(code, s string) string {
	if !Color {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

const rule = "  ────────────────────────────────────────────\n"

// ReportLink is what `link apply` says: what was built or brought into step,
// then whether it reached the Iran server — the answer the person at this
// terminal is actually waiting for.
func ReportLink(done manage.LinkApplied) Result {
	var b strings.Builder
	say := func(format string, a ...any) {
		line := fmt.Sprintf(format, a...)
		if Progress != nil {
			Progress(b.String() + line)
			b.Reset()
			return
		}
		b.WriteString(line)
	}
	ok := paint("32;1", "✓")
	row := func(k, v string) { say("    %s %s\n", paint("2", fmt.Sprintf("%-9s", k)), v) }

	say("\n  %s\n%s", paint("1", "Backpack · setup link"), rule)
	verb := "created"
	if done.MovedKharej {
		verb = "moved to the new Kharej server"
	} else if done.Moved {
		verb = "moved to the new Iran server"
	} else if done.Updated {
		verb = "updated to match the Iran side"
	} else if done.Existing {
		verb = "already configured"
	}
	transport := strings.ToUpper(done.Transport)
	if transport == "GRE (IPV4)" {
		transport = "GRE"
	}
	say("  %s Tunnel %q %s   %s\n", ok, done.Name, verb, paint("2", done.Kind+" · "+transport))
	if done.Dials != "" {
		row("dials", done.Dials)
	} else if peer := strings.Trim(strings.TrimSpace(done.Peer), "[]"); peer != "" &&
		strings.IndexFunc(peer, unicode.IsControl) < 0 {
		if addr, err := netip.ParseAddr(peer); err != nil || !addr.Unmap().IsUnspecified() {
			row("peer", peer)
		}
	}
	if len(done.Backups) > 0 {
		row("backups", strings.Join(done.Backups, ", ")+" — tried in turn if the main one stops answering")
	}
	if done.RestartHours > 0 {
		row("restart", fmt.Sprintf("every %d hours at :%02d UTC, together with the Iran server", done.RestartHours, done.RestartMinute))
	}
	if done.ScheduleFailed != "" {
		row("restart", "could not be set: "+done.ScheduleFailed)
	}
	if !done.Active {
		say("  %s The service %s did not start — see: journalctl -u %s -n 30\n%s", paint("31;1", "✗"), done.Service, done.Service, rule)
		return Result{Out: b.String(), Code: CodeUnhealthy}
	}
	if done.WaitingKharej {
		say("  %s Iran saved the new Kharej. Waiting for the tunnel to connect.\n%s", paint("31;1", "!"), rule)
		return Result{Out: b.String(), Code: CodeUnhealthy}
	}
	if done.MovedKharej {
		say("  %s Iran confirmed the connection to this Kharej server.\n%s", ok, rule)
		return Result{Out: b.String()}
	}
	if done.Moved {
		say("  %s Verified the connection to the new Iran server.\n%s", ok, rule)
		return Result{Out: b.String()}
	}
	if done.AwaitPeer == nil && (done.External || done.StatusUnavailable) {
		if done.Transport == "GOST 2" || done.Transport == "GOST 3" {
			say("  %s Relay listening; peer connections are on demand.\n", paint("33;1", "◌"))
			row("link", "peer connectivity unverified")
			say("%s", rule)
			return Result{Out: b.String()}
		}
		say("  %s Connection unverified. Check the service log: journalctl -u %s -n 30\n%s",
			paint("33;1", "!"), done.Service, rule)
		return Result{Out: b.String()}
	}
	waitingFor := "the Iran server"
	if done.Transport == "matrix" {
		waitingFor = "the Matrix peer"
	}
	say("  %s Waiting for %s …\n", paint("33", "◌"), waitingFor)
	check := done.AwaitPeer
	if check == nil {
		check = func(within time.Duration) (bool, string) { return awaitLink(done.Name, within) }
	}
	if connected, detail := check(linkAwait); connected {
		say("  %s %s\n", ok, paint("32;1", "Connected — the tunnel is up."))
		if d := strings.TrimSpace(detail); d != "" {
			if d == "peer answered across the tunnel" {
				d = "peer connected"
			}
			row("link", d)
		}
		say("%s", rule)
		return Result{Out: b.String()}
	} else if done.External || done.StatusUnavailable || done.Kind == "direct" {
		say("  %s Not connected yet (%s). Check the service log: journalctl -u %s -n 30\n%s",
			paint("33;1", "!"), strings.TrimSpace(detail), done.Service, rule)
		return Result{Out: b.String(), Code: CodeUnhealthy}
	} else {
		say("  %s Not connected yet (%s). It keeps trying on its own; if it stays down, check that the "+
			"Iran server's tunnel port is open and that both ends are on the same version: "+
			"backpack tunnel status %s\n%s", paint("33;1", "!"), strings.TrimSpace(detail), done.Name, rule)
		return Result{Out: b.String(), Code: CodeUnhealthy}
	}
}
