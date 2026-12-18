// Package omni exposes pinned OmniTunnel transports through BackPack.
package omni

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const revision = "acf4e6e5bacc4aa841320e39cff4b51e3f2a9eec"

var transports = []struct {
	value, title, description string
}{
	{"gre", "GRE (IPv4)", "unencrypted IPv4 peer-to-peer kernel GRE (protocol 47)"},
	{"icmp", "ICMP", "peer-to-peer IP over ICMP"},
	{"udp", "Routed UDP", "peer-to-peer encrypted IP over UDP"},
	{"tcp", "Routed TCP", "encrypted IP over a TCP stream"},
	{"mux", "Routed TCP Mux", "encrypted IP over parallel TCP streams"},
	{"ws", "Routed WebSocket", "encrypted IP over WebSocket"},
	{"hysteria", "Hysteria2", "QUIC with verified TLS and TCP/UDP forwards"},
	{"fou", "FoU", "peer-to-peer kernel GRE encapsulated in UDP"},
	{"vxlan", "VXLAN", "peer-to-peer kernel Ethernet overlay over UDP"},
	{"reverse-mux", "Reverse Mux", "Kharej dials Iran over the underlying ICMP tunnel"},
	{"stripe", "Stripe", "IP traffic striped across TCP connections"},
	{"ackless", "Ackless", "raw TCP packet carrier with authenticated frames"},
}

// Label is the shared display name used in setup and test results.
func Label(mode string) string {
	for _, transport := range transports {
		if transport.value == mode {
			return transport.title
		}
	}
	return strings.ToUpper(mode)
}

// UsesNATForward reports whether the manager forwards to the peer's private IP.
func UsesNATForward(mode string) bool {
	return knownTransport(mode) && mode != "reverse-mux" && mode != "hysteria"
}

// Options lists the helper carriers offered for setup and Connection Test.
func Options() []map[string]string {
	out := make([]map[string]string, 0, len(transports))
	for _, t := range transports {
		direction := "direct"
		if t.value == "reverse-mux" {
			direction = "reverse"
		}
		item := map[string]string{"value": t.value, "label": t.title, "desc": t.description, "direction": direction}
		switch t.value {
		case "gre":
			item["greKey"] = "1"
			item["needsRoot"] = "1"
		case "icmp", "reverse-mux":
		default:
			item["port"] = "1"
		}
		switch t.value {
		case "gre", "icmp", "fou", "vxlan":
		default:
			item["secret"] = "1"
		}
		item["forward"] = "1"
		item["mtproxy"] = "both"
		if direction == "direct" {
			item["udp"] = "1"
		}
		out = append(out, item)
	}
	return out
}

const usage = `BackPack OmniTunnel transports

  backpack omni setup <transport> <name> <local-ipv4> <peer-ipv4> [peer-port]
  backpack omni join [transport]        paste a setup token on Kharej
  backpack omni list
  backpack omni status <name>
  backpack omni installed              show the active core version
  backpack omni update <release-tag>   install a signed fork release on Linux amd64
  backpack omni start|stop|remove <name>
  backpack omni forward <name> <tcp|udp|both> <port[:target][,...]>
  backpack omni remove-forward <name> <port> [--force]
  backpack omni mux-forward <name> <port> <target-host> <target-port>
  backpack omni mux-remove <name> <port>
  backpack omni mux-join                paste a Reverse Mux forwarding token
  backpack omni mux-off <name>           remove the foreign-side mux forwarding

GRE uses IP protocol 47. The optional peer-port value becomes the GRE key.
`

var namePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$")

type operation struct {
	args  []string
	token string
}

func parse(args []string, input io.Reader) (operation, error) {
	if len(args) == 0 {
		return operation{}, fmt.Errorf("choose an OmniTunnel command")
	}
	command := args[0]
	switch command {
	case "join", "mux-join":
		expected := ""
		if command == "join" && len(args) == 2 && knownTransport(args[1]) {
			expected = args[1]
		} else if len(args) != 1 {
			return operation{}, fmt.Errorf("paste the token on standard input")
		}
		raw, err := bufio.NewReader(io.LimitReader(input, 32<<10)).ReadString('\n')
		if err != nil && err != io.EOF {
			return operation{}, fmt.Errorf("read the setup token: %w", err)
		}
		token := strings.TrimSpace(raw)
		decoded, err := base64.StdEncoding.DecodeString(token)
		if err != nil || len(decoded) == 0 || len(raw) >= 32<<10 || strings.ContainsAny(token, "\r\n") {
			return operation{}, fmt.Errorf("invalid setup token")
		}
		if command == "mux-join" {
			return operation{args: []string{"mux-token"}, token: token}, nil
		}
		if expected != "" {
			fields := strings.SplitN(string(decoded), "|", 3)
			if len(fields) < 3 || fields[1] != expected {
				return operation{}, fmt.Errorf("the setup token does not match the selected %s transport", Label(expected))
			}
		}
		return operation{args: []string{"server-token"}, token: token}, nil
	case "setup":
		if (len(args) != 5 && len(args) != 6) || !knownTransport(args[1]) || !namePattern.MatchString(args[2]) {
			return operation{}, fmt.Errorf("usage: backpack omni setup <transport> <name> <local-ipv4> <peer-ipv4> [peer-port]")
		}
		local, peer := net.ParseIP(args[3]), net.ParseIP(args[4])
		if local.To4() == nil || peer.To4() == nil || local.IsUnspecified() || peer.IsUnspecified() || local.Equal(peer) {
			return operation{}, fmt.Errorf("enter two different IPv4 addresses assigned to the servers")
		}
		cmd := []string{"add-manual", args[1], args[2], peer.String(), "16", "none", local.String()}
		if len(args) == 6 {
			if !validPort(args[5]) {
				return operation{}, fmt.Errorf("peer port or GRE key must be 1-65535")
			}
			cmd = append(cmd, args[5])
		}
		return operation{args: cmd}, nil
	case "list", "test-ready":
		if len(args) == 1 {
			return operation{args: args}, nil
		}
	case "status", "start", "stop", "remove", "mux-off":
		if len(args) == 2 && namePattern.MatchString(args[1]) {
			if command == "start" {
				command = "enable"
			}
			return operation{args: []string{command, args[1]}}, nil
		}
	case "forward":
		if len(args) == 4 && namePattern.MatchString(args[1]) &&
			(args[2] == "tcp" || args[2] == "udp" || args[2] == "both") && validPortMappings(args[3]) {
			return operation{args: append([]string{"pf-add"}, args[1:]...)}, nil
		}
	case "remove-forward":
		if (len(args) == 3 || (len(args) == 4 && args[3] == "--force")) &&
			namePattern.MatchString(args[1]) && validPort(args[2]) {
			return operation{args: append([]string{"pf-del"}, args[1:]...)}, nil
		}
	case "mux-remove":
		if len(args) == 3 && namePattern.MatchString(args[1]) && validPort(args[2]) {
			return operation{args: []string{"mux-del", args[1], args[2]}}, nil
		}
	case "mux-forward":
		if len(args) == 5 && namePattern.MatchString(args[1]) && validPort(args[2]) && validPort(args[4]) {
			return operation{args: append([]string{"mux-add"}, args[1:]...)}, nil
		}
	case "mux-setup-forwards":
		if len(args) == 3 && namePattern.MatchString(args[1]) && validPortMappings(args[2]) {
			return operation{args: args}, nil
		}
	}
	return operation{}, fmt.Errorf("invalid OmniTunnel arguments. See backpack omni help")
}

func knownTransport(value string) bool {
	for _, transport := range transports {
		if transport.value == value {
			return true
		}
	}
	return false
}

func validPort(value string) bool {
	port, err := strconv.ParseUint(value, 10, 16)
	return err == nil && port > 0
}

func validPortMapping(value string) bool {
	port, target, hasTarget := strings.Cut(value, ":")
	return validPort(port) && (!hasTarget || validPort(target))
}

func validPortMappings(value string) bool {
	for _, spec := range strings.Split(value, ",") {
		if !validPortMapping(spec) {
			return false
		}
	}
	return true
}

// InstalledRevision reports the pinned revision available to this build.
func InstalledRevision() string {
	if Bundled() || legacyManager() != "" {
		return revision
	}
	return ""
}

func legacyManager() string {
	dir := filepath.Join(helperRoot, revision+"-"+runtime.GOARCH)
	if verifiedBundleDir(dir) {
		return filepath.Join(dir, "manager")
	}
	return ""
}

func helperPath() (string, error) {
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		return "", fmt.Errorf("OmniTunnel requires Linux amd64 or arm64")
	}
	if path, _ := activeRelease(helperRoot); path != "" {
		return path, nil
	}
	if Bundled() {
		return bundleManager(helperRoot)
	}
	if path := legacyManager(); path != "" {
		return path, nil
	}
	return "", fmt.Errorf("OmniTunnel assets are missing. Install a BackPack build that includes them")
}

// Run is shared by the interactive menu and the automation entry point.
func Run(args []string, input io.Reader, stdout, stderr io.Writer) error {
	return RunContext(context.Background(), args, input, stdout, stderr)
}

func RunContext(ctx context.Context, args []string, input io.Reader, stdout, stderr io.Writer) error {
	return runContext(ctx, args, input, stdout, stderr, nil)
}

// RunTestContext uses the current bundled manager for the same installed core
// version. An independently installed different version keeps its own manager.
func RunTestContext(ctx context.Context, args []string, input io.Reader, stdout, stderr io.Writer) error {
	return run(ctx, args, input, stdout, stderr, nil, SetupOptions{}, true)
}

// RunConfiguredSetup passes the optional PSK to the manager without adding it
// to process arguments. An explicitly requested tunnel port is kept exact.
func RunConfiguredSetup(ctx context.Context, args []string, key string, options SetupOptions, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "setup" {
		return fmt.Errorf("expected a setup operation")
	}
	env := []string{"BACKPACK_OMNI_EXACT_PORT=1"}
	if key != "" {
		env = append(env, "BACKPACK_OMNI_SETUP_KEY="+key)
	}
	return run(ctx, args, strings.NewReader(""), stdout, stderr, env, options, false)
}

func runContext(ctx context.Context, args []string, input io.Reader, stdout, stderr io.Writer, env []string) error {
	return run(ctx, args, input, stdout, stderr, env, SetupOptions{}, false)
}

func run(ctx context.Context, args []string, input io.Reader, stdout, stderr io.Writer, env []string, options SetupOptions, test bool) error {
	if len(args) == 1 && args[0] == "install" {
		return InstallBundledRelease(ctx)
	}
	if len(args) == 2 && args[0] == "update" {
		if err := InstallUpdate(ctx, args[1]); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "OmniTunnel %s installed from Alfred-1313/OmniTunnel.\n", args[1])
		return nil
	}
	if len(args) == 1 && args[0] == "installed" {
		version, source := InstalledVersion()
		if version == "" {
			return fmt.Errorf("OmniTunnel is not installed")
		}
		fmt.Fprintf(stdout, "%s · %s\n", version, source)
		return nil
	}
	if len(args) == 1 && args[0] == "bundled" {
		if !Bundled() {
			return fmt.Errorf("this BackPack build has no embedded OmniTunnel")
		}
		fmt.Fprintln(stdout, revision)
		return nil
	}
	if len(args) == 1 && args[0] == "prepare" {
		if os.Geteuid() != 0 {
			return fmt.Errorf("run OmniTunnel preparation with sudo")
		}
		path, err := helperPath()
		if err == nil {
			fmt.Fprintln(stdout, path)
		}
		return err
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Fprint(stdout, usage)
		return nil
	}
	if f, ok := input.(*os.File); ok && (args[0] == "join" || args[0] == "mux-join") {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			fmt.Fprint(stdout, "Setup Token: ")
		}
	}
	op, err := parse(args, input)
	if err != nil {
		return err
	}
	if len(op.args) == 2 && op.args[0] == "enable" {
		if err := prepareVXLANPeer(ctx, op.args[1]); err != nil {
			return err
		}
	}
	if op.args[0] == "add-manual" {
		if options.Connections > 0 {
			op.args[4] = strconv.Itoa(options.Connections)
		}
		if options.BandwidthMbps > 0 {
			op.args[5] = strconv.Itoa(options.BandwidthMbps)
		}
	}
	path, err := helperPath()
	if test && Bundled() {
		if _, tag := activeRelease(helperRoot); tag == "" || tag == bundledRelease {
			path, err = bundleManager(helperRoot)
		}
	}
	if err != nil {
		return err
	}
	verifyRemoval := op.args[0] == "remove" && !temporaryInstanceName.MatchString(op.args[1])
	if verifyRemoval {
		if err := stopInstanceForRemoval(ctx, op.args[1]); err != nil {
			return err
		}
	}
	cmd := exec.CommandContext(ctx, path, op.args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	var removalOutput bytes.Buffer
	if verifyRemoval {
		cmd.Stdout, cmd.Stderr = &removalOutput, &removalOutput
	}
	cmd.Env = append([]string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8"}, env...)
	cmd.WaitDelay = 2 * time.Second
	if op.token != "" {
		cmd.Stdin = strings.NewReader(op.token + "\n")
	} else {
		cmd.Stdin = input
	}
	if err := cmd.Run(); err != nil {
		if message := strings.TrimSpace(removalOutput.String()); message != "" {
			return fmt.Errorf("remove OmniTunnel %q: %s: %w", op.args[1], message, err)
		}
		return err
	}
	if op.args[0] == "remove" {
		if err := removePeerGuard(ctx, op.args[1]); err != nil {
			return err
		}
		if verifyRemoval {
			if err := verifyInstanceRemoved(ctx, op.args[1]); err != nil {
				return err
			}
		}
		if err := removeServiceTuning(ctx, op.args[1]); err != nil {
			return err
		}
		if verifyRemoval && stdout != nil {
			_, _ = removalOutput.WriteTo(stdout)
		}
	}
	return nil
}
