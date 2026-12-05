package manage

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestOmniGRELinkMatchesOnlyTheExistingPeer(t *testing.T) {
	iran := map[string]string{"TYPE": "gre", "ROLE": "client", "LOCAL_IP": "192.0.2.12",
		"PEER_IP": "198.51.100.4", "PORT": "4512", "TUN_ADDR": "10.10.7.1", "PEER_ADDR": "10.10.7.2"}
	token := omniTokenFromInstance("backup-test", iran)
	data, err := json.Marshal(peerJoinResult{Driver: "omni", Mode: "gre", Name: "backup-test", Token: token})
	if err != nil {
		t.Fatal(err)
	}
	link := routedLinkScheme + base64.RawURLEncoding.EncodeToString(data)
	if got := FindSetupLink("sudo backpack link apply --move-peer '" + link + "'"); got != link {
		t.Fatal("the copyable transfer command did not preserve the complete link")
	}
	result, err := decodeRoutedLink(link)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := ctOmniTokenFields(result.Token)
	if err != nil || fields[6] != iran["PEER_ADDR"] || fields[7] != iran["TUN_ADDR"] {
		t.Fatalf("incorrect pair in generated Setup token: %v, %v", fields, err)
	}
	body := "TYPE=gre\nROLE=server\nLOCAL_IP=198.51.100.4\nPEER_IP=192.0.2.10\nPORT=4512\nKEY=\nTUN_ADDR=10.10.7.2\nPEER_ADDR=10.10.7.1\nMTU=1430\n"
	old := omniInstanceValues(body)
	changes, err := omniGREPeerChanges(old, fields, "192.0.2.12")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := replaceOmniValues(body, changes), strings.Replace(body, "192.0.2.10", "192.0.2.12", 1); got != want {
		t.Fatalf("move changed more than the peer address: %s", got)
	}
	for key, value := range map[string]string{"PORT": "4513", "PEER_ADDR": "10.10.8.1", "ROLE": "client"} {
		before := old[key]
		old[key] = value
		if _, err := omniGREPeerChanges(old, fields, "192.0.2.12"); err == nil {
			t.Errorf("accepted a nonmatching %s", key)
		}
		old[key] = before
	}
}

func TestOmniGREPrivateAddresses(t *testing.T) {
	a, b, err := validateOmniGREPair("10.10.2.1/30", "10.10.2.2")
	if err != nil || a != "10.10.2.1" || b != "10.10.2.2" {
		t.Fatalf("valid /30 refused: %q %q %v", a, b, err)
	}
	for _, test := range [][2]string{
		{"10.10.2.1/30", "10.10.2.1"}, {"10.10.2.1/30", "10.10.3.2"}, {"10.10.2.3/30", "10.10.2.2"},
		{"192.0.2.1/30", "192.0.2.2"}, {"fd00::1/30", "fd00::2"}, {"10.10.2.1/32", "10.10.2.2"},
	} {
		if _, _, err := validateOmniGREPair(test[0], test[1]); err == nil {
			t.Errorf("accepted invalid %q and %q", test[0], test[1])
		}
	}
}
