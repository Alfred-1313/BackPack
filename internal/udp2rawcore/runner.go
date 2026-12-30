package udp2rawcore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/metrics"
	"github.com/backpack/backpack/internal/utils/subproc"
)

const (
	Prefix                        = "udp2raw-"
	firewallCommentPrefix         = "backpack-udp2raw-"
	connTestFirewallCommentPrefix = "backpack-udp2raw-ct-"
)

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

func Options() []Option {
	return []Option{
		{Prefix + "easy-faketcp", "Easy FakeTCP"}, {Prefix + "faketcp", "FakeTCP"},
		{Prefix + "udp", "Raw UDP"}, {Prefix + "icmp", "ICMP"},
	}
}

func LabelFor(mode string) string {
	id := Prefix + strings.TrimPrefix(mode, Prefix)
	for _, o := range Options() {
		if o.ID == id {
			return o.Label
		}
	}
	return ""
}

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ipv4(s string) bool {
	a, err := netip.ParseAddr(s)
	return err == nil && a.Is4() && !a.IsUnspecified() && !a.IsMulticast() && a.String() != "255.255.255.255"
}

func endpoint(s string, wildcard bool) bool {
	a, err := netip.ParseAddrPort(s)
	return err == nil && a.Port() > 0 && (ipv4(a.Addr().String()) || wildcard && a.Addr().Is4() && a.Addr().IsUnspecified())
}

func Validate(c config.UDP2RawConfig) error {
	switch {
	case c.Side != "iran" && c.Side != "kharej":
		return errors.New("invalid udp2raw side")
	case LabelFor(Prefix+c.Method) == "":
		return errors.New("unsupported udp2raw mode")
	case !ipv4(c.IranHost) || !ipv4(c.KharejHost):
		return errors.New("udp2raw requires IPv4 peer addresses")
	case c.TunnelPort == 0:
		return errors.New("enter a tunnel port or ICMP identifier from 1 to 65535")
	case !endpoint(c.Listen, true) || !endpoint(c.Target, false):
		return errors.New("enter one local UDP listen address and one UDP target as IPv4:port")
	case !tokenPattern.MatchString(c.Token):
		return errors.New("udp2raw requires a 64-character hexadecimal key")
	case c.Cipher != "aes128cbc" && c.Cipher != "aes128cfb":
		return errors.New("choose an AES cipher supported by udp2raw")
	case c.BufferKiB < 10 || c.BufferKiB > 10240:
		return errors.New("udp2raw socket buffer must be 10-10240 KiB")
	case c.MTUWarning < 500 || c.MTUWarning > 1500:
		return errors.New("udp2raw MTU warning must be 500-1500 bytes")
	case c.HeartbeatBytes < 0 || c.HeartbeatBytes > 1500:
		return errors.New("udp2raw heartbeat payload must be 0-1500 bytes")
	case c.SequenceMode != nil && (!strings.HasSuffix(c.Method, "faketcp") || *c.SequenceMode < 0 || *c.SequenceMode > 4):
		return errors.New("sequence mode must be 0-4 and applies only to FakeTCP")
	}
	if c.Method == "udp" && netip.MustParseAddrPort(c.Target).Port() == c.TunnelPort {
		return errors.New("the Raw UDP transport and target must use different ports on Kharej")
	}
	return nil
}

// Build uses the upstream config format. Keep the key in the private file.
func Build(c config.UDP2RawConfig) (string, error) {
	if err := Validate(c); err != nil {
		return "", err
	}
	role, listen, remote := "-c", c.Listen, net.JoinHostPort(c.KharejHost, strconv.Itoa(int(c.TunnelPort)))
	if c.Side == "kharej" {
		role, listen, remote = "-s", net.JoinHostPort("0.0.0.0", strconv.Itoa(int(c.TunnelPort))), c.Target
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%s\n-l %s\n-r %s\n-k %s\n--raw-mode %s\n--cipher-mode %s\n--auth-mode hmac_sha1\n", role, listen, remote, c.Token, c.Method, c.Cipher)
	fmt.Fprintf(&out, "--disable-color\n--log-level 4\n--sock-buf %d\n--mtu-warn %d\n--hb-len %d\n", c.BufferKiB, c.MTUWarning, c.HeartbeatBytes)
	if c.SequenceMode != nil {
		fmt.Fprintf(&out, "--seq-mode %d\n", *c.SequenceMode)
	}
	if c.FixGRO {
		out.WriteString("--fix-gro\n")
	}
	return out.String(), nil
}

func firewallComment(name string) string {
	prefix := firewallCommentPrefix
	if os.Getenv(app.ConnTestParentPipe) == "1" || strings.HasPrefix(name, "bpct") {
		prefix = connTestFirewallCommentPrefix
	}
	id := sha256.Sum256([]byte(name))
	return fmt.Sprintf("%s%x", prefix, id[:8])
}

// firewallRule keeps the datagrams visible to the raw socket while stopping the
// kernel from replying to them as normal TCP, UDP or ICMP traffic.
func firewallRule(name string, c config.UDP2RawConfig) []string {
	if c.Method == "easy-faketcp" || c.ManualFirewall {
		return nil
	}
	peer, portFlag, icmpType := c.KharejHost, "--sport", "echo-reply"
	if c.Side == "kharej" {
		peer, portFlag, icmpType = c.IranHost, "--dport", "echo-request"
	}
	args := []string{"INPUT", "-s", peer}
	switch c.Method {
	case "icmp":
		args = append(args, "-p", "icmp", "--icmp-type", icmpType)
	case "udp":
		args = append(args, "-p", "udp", portFlag, strconv.Itoa(int(c.TunnelPort)))
	case "faketcp":
		args = append(args, "-p", "tcp", portFlag, strconv.Itoa(int(c.TunnelPort)))
	}
	return append(args, "-m", "comment", "--comment", firewallComment(name), "-j", "DROP")
}

func splitIPTablesRule(line string) []string {
	var tokens []string
	var cur strings.Builder
	inToken := false
	inQuote := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			cur.WriteByte(ch)
			inToken = true
			escaped = false
			continue
		}
		if inQuote {
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inQuote = false
				continue
			}
			cur.WriteByte(ch)
			inToken = true
			continue
		}
		if ch == '"' {
			inQuote = true
			inToken = true
			continue
		}
		if ch == ' ' || ch == '\t' {
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
			continue
		}
		cur.WriteByte(ch)
		inToken = true
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func parseInputDeleteRules(output, comment string, exact bool) [][]string {
	var rules [][]string
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "-A INPUT ") {
			continue
		}
		tokens := splitIPTablesRule(line)
		matched := false
		for i := 0; i+1 < len(tokens); i++ {
			if tokens[i] != "--comment" {
				continue
			}
			val := tokens[i+1]
			if exact && val == comment || !exact && strings.HasPrefix(val, comment) {
				matched = true
				break
			}
		}
		if matched && len(tokens) > 2 {
			rules = append(rules, tokens[1:])
		}
	}
	return rules
}

func deleteInputRulesByComment(ctx context.Context, comment string, exact bool) error {
	if _, err := exec.LookPath("iptables"); err != nil {
		return nil
	}
	out, err := exec.CommandContext(ctx, "iptables", "-w", "4", "-S", "INPUT").CombinedOutput()
	if err != nil {
		return fmt.Errorf("udp2raw firewall list: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	var errs error
	for _, rule := range parseInputDeleteRules(string(out), comment, exact) {
		errs = errors.Join(errs, iptables(ctx, "-D", rule))
	}
	return errs
}

// CleanupFirewall removes any INPUT rule created for the named tunnel.
func CleanupFirewall(ctx context.Context, name string) error {
	return deleteInputRulesByComment(ctx, firewallComment(name), true)
}

// CleanupConnTestFirewalls removes stale temporary Connection Test udp2raw
// rules without touching production tunnel rules.
func CleanupConnTestFirewalls(ctx context.Context) error {
	return deleteInputRulesByComment(ctx, connTestFirewallCommentPrefix, false)
}

func CheckRuntime(c config.UDP2RawConfig) error {
	if c.Method == "easy-faketcp" || c.ManualFirewall {
		return nil
	}
	if _, err := exec.LookPath("iptables"); err != nil {
		return errors.New("udp2raw automatic firewall setup requires iptables on this server")
	}
	return nil
}

func iptables(ctx context.Context, op string, rule []string) error {
	args := append([]string{"-w", "4", op}, rule...)
	out, err := exec.CommandContext(ctx, "iptables", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("udp2raw firewall %s: %w (%s)", op, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func applyFirewall(ctx context.Context, name string, c config.UDP2RawConfig) (func() error, error) {
	rule := firewallRule(name, c)
	if len(rule) == 0 {
		return func() error { return nil }, nil
	}
	if iptables(ctx, "-C", rule) != nil {
		if err := iptables(ctx, "-I", rule); err != nil {
			return nil, err
		}
	}
	return func() error {
		cleanup, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if iptables(cleanup, "-C", rule) != nil {
			return nil
		}
		return iptables(cleanup, "-D", rule)
	}, nil
}

const maxLogPending = 64 * 1024

// The upstream startup banner includes the key at info level. Redact complete
// lines so an arbitrary split between child-process writes cannot leak it.
type redactedLog struct {
	out     io.Writer
	pending []byte
	secret  []byte
	line    func([]byte)
}

func (l *redactedLog) Write(p []byte) (int, error) {
	l.pending = append(l.pending, p...)
	i := bytes.LastIndexByte(l.pending, '\n')
	if i < 0 {
		if len(l.pending) > maxLogPending {
			keep := min(len(l.secret), len(l.pending))
			flush := len(l.pending) - keep
			if flush > 0 {
				if _, err := l.out.Write(bytes.ReplaceAll(l.pending[:flush], l.secret, []byte("[redacted]"))); err != nil {
					return 0, err
				}
				l.pending = append(l.pending[:0], l.pending[flush:]...)
			}
		}
		return len(p), nil
	}
	if l.line != nil {
		for line := range bytes.SplitSeq(l.pending[:i], []byte{'\n'}) {
			l.line(line)
		}
	}
	if _, err := l.out.Write(bytes.ReplaceAll(l.pending[:i+1], l.secret, []byte("[redacted]"))); err != nil {
		return 0, err
	}
	l.pending = append(l.pending[:0], l.pending[i+1:]...)
	if len(l.pending) == 0 && cap(l.pending) > maxLogPending {
		l.pending = nil
	}
	return len(p), nil
}

func Run(ctx context.Context, name string, c config.UDP2RawConfig) (runErr error) {
	tag, err := InstalledVersion()
	if err != nil {
		return err
	}
	body, err := Build(c)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "backpack-udp2raw-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	file := filepath.Join(work, "udp2raw.conf")
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		return err
	}
	cleanup, err := applyFirewall(ctx, name, c)
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, cleanup()) }()
	output := &redactedLog{out: os.Stdout, secret: []byte(c.Token)}
	if c.Side == "iran" {
		output.line = func(line []byte) {
			switch {
			case bytes.HasSuffix(line, []byte("to client_handshake2 to client_ready")):
				metrics.ReportPeer(c.KharejHost)
			case bytes.Contains(line, []byte("state back to client_idle")):
				metrics.ClearPeer()
			}
		}
		defer metrics.ClearPeer()
	}
	cmd := exec.Command(filepath.Join(versionDir(tag), engine), "--conf-file", file)
	cmd.Stdout, cmd.Stderr = output, output
	err = subproc.Run(ctx, cmd, 3*time.Second)
	if len(output.pending) > 0 {
		_, _ = output.Write([]byte("\n"))
	}
	if err != nil && ctx.Err() == nil {
		return fmt.Errorf("udp2raw engine stopped: %w", err)
	}
	return nil
}
