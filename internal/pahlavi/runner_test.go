package pahlavi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
)

func sample() config.PahlaviConfig {
	return config.PahlaviConfig{Role: "server", IranHost: "192.0.2.1", Port: 7000, SyncPort: 7001, Pool: 128, Ports: []string{"2083", "443=127.0.0.1:443"}}
}
func TestPahlaviOriginalMenuInput(t *testing.T) {
	c := sample()
	got, err := Input(c)
	if err != nil || got != "2\n7000\n7001\nn\n2083,443\n" {
		t.Fatalf("manual menu mismatch: %q %v", got, err)
	}
	c.AutoSync = true
	got, err = Input(c)
	if err != nil || got != "2\n7000\n7001\ny\n" {
		t.Fatal(got, err)
	}
	c.Role, c.Ports = "client", nil
	got, err = Input(c)
	if err != nil || got != "1\n192.0.2.1\n7000\n7001\n" {
		t.Fatal(got, err)
	}
}
func TestPahlaviRejectsUnsupportedSetup(t *testing.T) {
	for _, change := range []func(*config.PahlaviConfig){func(c *config.PahlaviConfig) { c.IranHost = "2001:db8::1" }, func(c *config.PahlaviConfig) { c.Ports = []string{"2083=2503"} }, func(c *config.PahlaviConfig) { c.Ports = []string{"udp:2083"} }, func(c *config.PahlaviConfig) { c.Port = c.SyncPort }, func(c *config.PahlaviConfig) { c.Pool = 0 }, func(c *config.PahlaviConfig) { c.Ports = []string{"127.0.0.1:2083=2083"} }} {
		c := sample()
		change(&c)
		if Validate(c) == nil {
			t.Fatalf("unsupported setup accepted: %+v", c)
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := sample()
	c.Port = uint16(l.Addr().(*net.TCPAddr).Port)
	c.Ports = []string{"2083"}
	err = Run(context.Background(), "unused", c)
	if err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("busy bridge was not a setup failure: %v", err)
	}
}
func TestPahlaviReleaseTagAndSignature(t *testing.T) {
	for _, tag := range []string{Version, "v1.2.3"} {
		if UpdateCommand(tag) == "" {
			t.Fatal(tag)
		}
	}
	for _, tag := range []string{"../evil", "r123", "v1.2.3;id", ""} {
		if UpdateCommand(tag) != "" {
			t.Fatal(tag)
		}
	}
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	previous := app.ReleasePublicKey
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(pub)
	defer func() { app.ReleasePublicKey = previous }()
	sums := []byte(strings.Repeat("a", 64) + "  Pahlavi.py\n")
	signed := base64.StdEncoding.EncodeToString(ed25519.Sign(key, app.ReleaseSignedMessage("pahlavi/"+Version, sums)))
	digests, err := releaseDigests(Version, sums, []byte(signed))
	if err != nil || digests["Pahlavi.py"] != strings.Repeat("a", 64) {
		t.Fatal(digests, err)
	}
	sums[0] = 'b'
	if _, err := releaseDigests(Version, sums, []byte(signed)); err == nil {
		t.Fatal("modified manifest accepted")
	}
	if err := verifyBytes("Pahlavi.py", []byte("#!/usr/bin/env python3\n"+strings.Repeat("x", 80)), fmt.Sprintf("%064d", 0)); err == nil {
		t.Fatal("modified core accepted")
	}
}
