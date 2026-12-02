package manage

import (
	"encoding/json"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/paqetcore"
	"reflect"
	"testing"
)

func TestPaqetPairedSetupPreservesCoreSettings(t *testing.T) {
	n := 1
	c := config.PaqetConfig{Side: "iran", IranHost: "192.0.2.1", KharejHost: "198.51.100.2", Port: 9000, Key: "test-shared-key-only", Connections: 3, MTU: 1300, Mode: "manual", Cipher: "aes", Ports: []string{"2083=2503"}, Options: config.PaqetOptions{Nodelay: &n, Interval: 10, DataShards: 10, ParityShards: 3}}
	raw, err := paqetShare("paqet-test", c).Encode()
	if err != nil {
		t.Fatal(err)
	}
	l, err := DecodeShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := paqetPeer(l, c.Port)
	if err != nil {
		t.Fatal(err)
	}
	if peer.Side != "kharej" || peer.Port != c.Port || peer.Key != c.Key || peer.Mode != c.Mode || peer.Cipher != c.Cipher || peer.Connections != c.Connections || !reflect.DeepEqual(peer.Options, c.Options) || len(peer.Ports) != 0 {
		t.Fatal("paired core settings changed")
	}
	id, side := peerRemovalIdentity(Tunnel{}, config.Config{Paqet: c})
	pid, pside := peerRemovalIdentity(Tunnel{}, config.Config{Paqet: peer})
	if id == "" || id != pid || side != "iran" || pside != "kharej" {
		t.Fatal("incorrect removal pairing")
	}
}
func TestPaqetListedAsDirectOnlyOnce(t *testing.T) {
	for _, kind := range []string{"direct", "reverse"} {
		found := 0
		for _, o := range ConnTestTransportOptions(kind) {
			if o.ID == paqetcore.Transport {
				found++
			}
		}
		want := 0
		if kind == "direct" {
			want = 1
		}
		if found != want {
			t.Fatalf("%s has %d Paqet entries", kind, found)
		}
	}
	if ctCoreID(paqetcore.Transport) != "paqet" {
		t.Fatal("Paqet core preparation missing")
	}
}
func TestPaqetEditKeepsDirectionAndAppliesPreset(t *testing.T) {
	raw := "[paqet]\nside='iran'\niran_host='192.0.2.1'\nkharej_host='198.51.100.2'\nport=9000\nkey='test-shared-key-only'\nports=['2083']\nconnections=3\nmtu=1350\nmode='fast'\ncipher='aes'\npreset='turbo'\n"
	_, _, after, _, err := prepareHelperEdit("paqet-test", raw, map[string]json.RawMessage{"preset": json.RawMessage(`"balance"`)}, false)
	if err != nil || after.Paqet.Connections != 1 || after.Paqet.Side != "iran" || after.Paqet.MTU != 1350 {
		t.Fatal("incorrect Paqet edit", err)
	}
}
