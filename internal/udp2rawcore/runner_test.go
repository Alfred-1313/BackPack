package udp2rawcore

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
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
