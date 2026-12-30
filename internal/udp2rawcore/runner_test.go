package udp2rawcore

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
)

func TestUDP2RawScopedRulesAndConfig(t *testing.T) {
	for _, mode := range Options() {
		method := strings.TrimPrefix(mode.ID, Prefix)
		c := config.UDP2RawConfig{Side: "iran", Method: method, TunnelPort: 4096, Listen: "127.0.0.1:3333",
			Target: "127.0.0.1:7777", IranHost: "192.0.2.10", KharejHost: "198.51.100.10",
			Token: strings.Repeat("ab", 32), Cipher: "aes128cbc", BufferKiB: 1024, MTUWarning: 1375}
		body, err := Build(c)
		if err != nil || !strings.Contains(body, "-c\n-l 127.0.0.1:3333\n-r 198.51.100.10:4096") {
			t.Fatalf("%s client configuration: %v", method, err)
		}
		c.Side = "kharej"
		body, err = Build(c)
		if err != nil || !strings.Contains(body, "-s\n-l 0.0.0.0:4096\n-r 127.0.0.1:7777") {
			t.Fatalf("%s server configuration: %v", method, err)
		}
		rule := firewallRule("test", c)
		if (len(rule) == 0) != (method == "easy-faketcp") || len(rule) > 0 && !slices.Contains(rule, c.IranHost) {
			t.Fatalf("%s rule is not limited to the paired source", method)
		}
		c.ManualFirewall = true
		if len(firewallRule("test", c)) != 0 {
			t.Fatal("manual firewall changed host rules")
		}
	}
}

func TestUDP2RawRedactsSplitKeys(t *testing.T) {
	var out bytes.Buffer
	log := redactedLog{out: &out, secret: []byte("sample-key")}
	for _, chunk := range []string{"vars: key=samp", "le-key more=data\nsecond line\n"} {
		if n, err := log.Write([]byte(chunk)); err != nil || n != len(chunk) {
			t.Fatal(n, err)
		}
	}
	if got := out.String(); got != "vars: key=[redacted] more=data\nsecond line\n" {
		t.Fatal("incomplete key redaction")
	}
}

func TestFirewallCommentConnTestScoping(t *testing.T) {
	t.Setenv(app.ConnTestParentPipe, "")
	prod := firewallComment("prod-tunnel")
	if !strings.HasPrefix(prod, firewallCommentPrefix) || strings.HasPrefix(prod, connTestFirewallCommentPrefix) {
		t.Fatalf("unexpected production comment: %q", prod)
	}
	ctByName := firewallComment("bpct0123456789ab")
	if !strings.HasPrefix(ctByName, connTestFirewallCommentPrefix) {
		t.Fatalf("expected conntest prefix for bpct name, got %q", ctByName)
	}
	t.Setenv(app.ConnTestParentPipe, "1")
	ctByEnv := firewallComment("test")
	if !strings.HasPrefix(ctByEnv, connTestFirewallCommentPrefix) {
		t.Fatalf("expected conntest prefix with parent pipe env, got %q", ctByEnv)
	}
}

func TestParseInputDeleteRules(t *testing.T) {
	sample := strings.Join([]string{
		"-P INPUT ACCEPT",
		"-A INPUT -s 198.51.100.10/32 -p icmp -m icmp --icmp-type 0 -m comment --comment backpack-udp2raw-1111111122222222 -j DROP",
		"-A INPUT -s 198.51.100.20/32 -p tcp -m tcp --sport 30611 -m comment --comment backpack-udp2raw-ct-aaaaaaaabbbbbbbb -j DROP",
		`-A INPUT -s 198.51.100.30/32 -p udp -m udp --sport 23779 -m comment --comment "backpack-udp2raw-ct-ccccccccdddddddd" -j DROP`,
		"-A INPUT -s 198.51.100.40/32 -p tcp -m tcp --dport 22 -j ACCEPT",
	}, "\n")

	ctRules := parseInputDeleteRules(sample, connTestFirewallCommentPrefix, false)
	if len(ctRules) != 2 {
		t.Fatalf("expected 2 conntest rules, got %d: %v", len(ctRules), ctRules)
	}
	if !slices.Contains(ctRules[0], "backpack-udp2raw-ct-aaaaaaaabbbbbbbb") || !slices.Contains(ctRules[1], "backpack-udp2raw-ct-ccccccccdddddddd") {
		t.Fatalf("unexpected conntest rules: %v", ctRules)
	}

	exactRules := parseInputDeleteRules(sample, "backpack-udp2raw-1111111122222222", true)
	if len(exactRules) != 1 || !slices.Contains(exactRules[0], "198.51.100.10/32") {
		t.Fatalf("unexpected exact match rules: %v", exactRules)
	}
}

func TestUDP2RawRedactedLogBoundsMemoryWithoutNewline(t *testing.T) {
	secret := "super-secret-udp2raw-key-12345678"
	var out bytes.Buffer
	log := redactedLog{out: &out, secret: []byte(secret)}
	prefix := strings.Repeat("a", maxLogPending-10)
	chunk := prefix + secret + strings.Repeat("b", 128*1024)
	if n, err := log.Write([]byte(chunk)); err != nil || n != len(chunk) {
		t.Fatalf("Write failed: %d %v", n, err)
	}
	if len(log.pending) > maxLogPending {
		t.Fatalf("pending buffer exceeded bound: %d > %d", len(log.pending), maxLogPending)
	}
	if _, err := log.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), secret) {
		t.Fatal("secret leaked across bounded flush")
	}
	if !strings.Contains(out.String(), "[redacted]") {
		t.Fatal("expected redacted marker in output")
	}
	if log.pending != nil {
		t.Fatalf("expected oversized backing array to be released, got cap=%d len=%d", cap(log.pending), len(log.pending))
	}
}
