package paqetcore

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/utils/network"
	"net"
	"strings"
	"testing"
)

func sample() config.PaqetConfig {
	return config.PaqetConfig{Side: "iran", IranHost: "192.0.2.1", KharejHost: "198.51.100.2", Port: 9000, Key: "sample-only-key-1234567890", Connections: 3, MTU: 1350, Mode: "fast", Cipher: "aes", Ports: []string{"2083=2503"}, AcceptUDP: true}
}
func TestPaqetPublisherConfigRolesAndForwards(t *testing.T) {
	c := sample()
	mac, _ := net.ParseMAC("02:00:00:00:00:01")
	path := &network.PckPath{Iface: "eth0", LocalIP: net.ParseIP(c.IranHost), NextHop: mac, Ethernet: true}
	raw, err := Build(c, path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["role"] != "client" || doc["listen"] != nil || doc["server"].(map[string]any)["addr"] != "198.51.100.2:9000" {
		t.Fatalf("incorrect dialing role: %s", raw)
	}
	f := doc["forward"].([]any)
	if len(f) != 2 || f[0].(map[string]any)["target"] != "127.0.0.1:2503" || f[1].(map[string]any)["protocol"] != "udp" {
		t.Fatalf("incorrect forwarding: %s", raw)
	}
	c.Side, c.Ports = "kharej", nil
	raw, err = Build(c, path)
	if err != nil {
		t.Fatal(err)
	}
	doc = map[string]any{}
	json.Unmarshal(raw, &doc)
	if doc["role"] != "server" || doc["forward"] != nil || doc["server"] != nil || doc["listen"].(map[string]any)["addr"] != ":9000" {
		t.Fatalf("incorrect listening role: %s", raw)
	}
}
func TestPaqetManualSettingsAndBounds(t *testing.T) {
	c := sample()
	zero := 0
	off := false
	c.Options.Nodelay = &zero
	c.Options.AckNoDelay = &off
	if Validate(c) == nil {
		t.Fatal("accepted hidden manual options in fast mode")
	}
	c.Mode = "manual"
	c.Options.Interval = 10
	c.Options.DataShards = 10
	c.Options.ParityShards = 3
	mac, _ := net.ParseMAC("02:00:00:00:00:01")
	raw, err := Build(c, &network.PckPath{Iface: "eth0", LocalIP: net.ParseIP(c.IranHost), NextHop: mac})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	json.Unmarshal(raw, &doc)
	k := doc["transport"].(map[string]any)["kcp"].(map[string]any)
	if k["nodelay"] != float64(0) || k["acknodelay"] != false || k["dshard"] != float64(10) {
		t.Fatalf("manual values changed: %s", raw)
	}
	c.MTU = 9999
	if Validate(c) == nil {
		t.Fatal("accepted unusable MTU")
	}
}
func TestPaqetSignedReleaseCannotUseAnotherCoreNamespace(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	old := app.ReleasePublicKey
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(pub)
	defer func() { app.ReleasePublicKey = old }()
	sums := []byte(strings.Repeat("a", 64) + "  paqet-linux-amd64\n")
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(key, app.ReleaseSignedMessage("paqet/"+Version, sums)))
	if _, err := releaseDigests(Version, sums, []byte(signature)); err != nil {
		t.Fatal(err)
	}
	signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, app.ReleaseSignedMessage("pahlavi/"+Version, sums)))
	if _, err := releaseDigests(Version, sums, []byte(signature)); err == nil {
		t.Fatal("accepted signature for another core")
	}
}
