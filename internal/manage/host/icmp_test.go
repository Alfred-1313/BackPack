package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestICMPEchoMappingAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "icmp_echo_ignore_all")
	if err := os.WriteFile(path, []byte("0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{true, false, false, true} {
		actual, err := writeICMPEcho(path, enabled)
		if err != nil || actual != enabled {
			t.Fatalf("toggle %t: %t %v", enabled, actual, err)
		}
		raw, _ := os.ReadFile(path)
		want := "1\n"
		if enabled {
			want = "0\n"
		}
		if string(raw) != want {
			t.Fatalf("wrong kernel value: %q", raw)
		}
	}
	if _, err := writeICMPEcho(filepath.Join(t.TempDir(), "absent"), false); err == nil {
		t.Fatal("created a missing kernel setting")
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readICMPEcho(path); err == nil {
		t.Fatal("malformed kernel value silently accepted")
	}
}
func TestICMPEchoTokenOnlyAcceptsItsVersionAndBoolean(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		token := ICMPEchoToken(enabled)
		actual, err := ParseICMPEchoToken(token)
		if err != nil || actual != enabled {
			t.Fatal("token changed setting", err)
		}
		if !strings.Contains(ICMPEchoCommand(enabled), "'"+token+"'") {
			t.Fatal("missing token in command")
		}
	}
	for _, token := range []string{"", "bp-icmp://2.AQE", "bp-icmp://1.AQI", "bp-icmp://1.AgE", "bp-icmp://1.AQF", "bp-icmp://1.AQEA", "bp-icmp://1.AQE'", strings.Repeat("x", 10000)} {
		if _, err := ParseICMPEchoToken(token); err == nil {
			t.Fatalf("accepted invalid token: %.30s", token)
		}
	}
}
