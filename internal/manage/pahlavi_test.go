package manage

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/pahlavi"
)

func TestPahlaviPairedSetupAndEditing(t *testing.T) {
	c := config.PahlaviConfig{Role: "server", IranHost: "192.0.2.1", Port: 7000, SyncPort: 7001, Pool: 128, Ports: []string{"2083"}, Preset: "turbo", Token: "management-pair-identity"}
	l := pahlaviShare("pahlavi-test", c)
	raw, err := l.Encode()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	peer := pahlaviPeer(decoded, 7000)
	if peer.Role != "client" || peer.Port != c.Port || peer.SyncPort != c.SyncPort || peer.Pool != c.Pool || peer.IranHost != c.IranHost || len(peer.Ports) != 0 || peer.AutoSync {
		t.Fatalf("paired roles/config changed: %+v", peer)
	}
	if err := pahlavi.Validate(peer); err != nil {
		t.Fatal(err)
	}
	_, settings := helperSettings(config.Config{Pahlavi: c})
	if settings.Family != "Pahlavi" {
		t.Fatal("missing edit fields")
	}
	original := "[pahlavi]\nrole=\"server\"\niran_host=\"192.0.2.1\"\nport=7000\nsync_port=7001\npool=128\npreset=\"turbo\"\nports=[\"2083\"]\n"
	changes := map[string]json.RawMessage{"pool": json.RawMessage("64")}
	body, _, after, _, err := prepareHelperEdit("pahlavi-test", original, changes, false)
	if err != nil || after.Pahlavi.Pool != 64 || after.Pahlavi.Port != 7000 || !strings.Contains(body, "pahlavi") {
		t.Fatalf("edit changed paired setup: %v (%s)", err, body)
	}
	id, side := peerRemovalIdentity(Tunnel{Role: "server"}, config.Config{Pahlavi: c})
	if id == "" || side != "iran" {
		t.Fatal("missing remote removal identity")
	}
	if !strings.Contains(raw, "backpack://") {
		t.Fatal("missing setup link")
	}
}
func TestPahlaviIncludedOnceInReverseConnectionTest(t *testing.T) {
	found := 0
	for _, o := range ConnTestTransportOptions("reverse") {
		if o.ID == pahlavi.Transport {
			found++
		}
	}
	if found != 1 || ctCoreID(pahlavi.Transport) != "pahlavi" {
		t.Fatal("missing or duplicated Pahlavi test")
	}
	for _, o := range ConnTestTransportOptions("direct") {
		if o.ID == pahlavi.Transport {
			t.Fatal("reverse transport listed as direct")
		}
	}
}

func TestPahlaviForwardMappingValidation(t *testing.T) {
	raw := []byte("[pahlavi]\nrole=\"server\"\niran_host=\"192.0.2.1\"\nport=7000\nsync_port=7001\npool=128\nports=[\"2083\"]\n")
	tunnel := Tunnel{Role: "server"}
	if body, err := mtProxyForwardBody(raw, tunnel, "2083", false); err != nil || body != string(raw) {
		t.Fatal("existing rule is not idempotent", err)
	}
	if _, err := mtProxyForwardBody(raw, tunnel, "2084=2503", false); err == nil {
		t.Fatal("accepted different target port")
	}
}
