package manage

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/omni"
)

func TestRoutedRemovalKeepsLocalWhenPeerCannotBeIdentified(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires an isolated BackPack configuration directory")
	}
	const name = "qa-removal-no-peer"
	dir := filepath.Join(routedRemovalDir("omni"), name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "instance.conf")
	const conf = "TYPE=mux\nROLE=client\nLOCAL_IP=192.0.2.10\nPORT=7020\n"
	if err := os.WriteFile(path, []byte(conf), 0600); err != nil {
		t.Fatal(err)
	}
	if link, err := DeleteRoutedTunnel(context.Background(), "omni", name, true); link != "" || err == nil || !strings.Contains(err.Error(), "could not identify the Kharej end") {
		t.Fatalf("expected a missing peer error, got %v", err)
	}
	if saved, err := os.ReadFile(path); err != nil || string(saved) != conf {
		t.Fatalf("the local config was not preserved: %v", err)
	}
}

func TestRoutedRemovalIdentifiesEveryOmniMode(t *testing.T) {
	for _, option := range omni.Options() {
		mode := option["value"]
		t.Run(mode, func(t *testing.T) {
			key := ""
			if option["secret"] != "" {
				key = strings.Repeat("f", 64)
			}
			iran := map[string]string{"ROLE": "client", "TYPE": mode, "KEY": key, "PORT": "2443",
				"LOCAL_IP": "192.0.2.10", "PEER_IP": "192.0.2.20", "TUN_ADDR": "10.201.25.1", "PEER_ADDR": "10.201.25.2"}
			kharej := map[string]string{"ROLE": "server", "TYPE": mode, "KEY": key, "PORT": "2443",
				"LOCAL_IP": "192.0.2.20", "PEER_IP": "192.0.2.10", "TUN_ADDR": "10.201.25.2", "PEER_ADDR": "10.201.25.1"}
			id, side := omniRemovalIdentity(iran)
			peer, peerSide := omniRemovalIdentity(kharej)
			if id == "" || id != peer || side != "iran" || peerSide != "kharej" {
				t.Fatal("the two configs did not identify the same tunnel")
			}
			kharej["PEER_IP"] = "192.0.2.40"
			if other, _ := omniRemovalIdentity(kharej); other == id {
				t.Fatal("matched a tunnel after its Iran endpoint moved")
			}
		})
	}
}

func TestRoutedRemovalLinkIncludesOnlyFingerprint(t *testing.T) {
	id := removalFingerprint("omni", "test-credential")
	want := removalLink{Name: "example", ID: id, Driver: "omni"}
	token, err := encodeRemovalLink(want)
	if err != nil {
		t.Fatal(err)
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, removalScheme))
	if err != nil || strings.Contains(string(data), "test-credential") {
		t.Fatal("removal link exposed the underlying credential")
	}
	if got, err := parseRemovalLink(token); err != nil || got != want {
		t.Fatalf("link parse: %+v %v", got, err)
	}
	for _, invalid := range []removalLink{
		{Name: "example", ID: id, Driver: "unknown"},
		{Name: "..", ID: id, Driver: "gost"},
		{Name: "bpct0123456789ab", ID: id, Driver: "omni"},
	} {
		link, _ := encodeRemovalLink(invalid)
		if _, err := parseRemovalLink(link); err == nil {
			t.Fatalf("accepted unsupported target: %+v", invalid)
		}
	}
}

func TestRoutedRemovalMatchesBothGOSTConfigVersions(t *testing.T) {
	fixtures := []struct{ version, iran, kharej string }{
		{"2", `{"ServeNodes":["tcp://0.0.0.0:2444/127.0.0.1:8080"],"ChainNodes":["relay+tls://backpack:abc@192.0.2.10:2443?secure=true"]}`,
			`{"ServeNodes":["relay+tls://backpack:abc@:2443?whitelist=tcp%3A127.0.0.1%3A8080"]}`},
		{"3", `{"services":[{"addr":"0.0.0.0:2444"}],"chains":[{"hops":[{"nodes":[{"addr":"192.0.2.10:2443","connector":{"auth":{"username":"backpack","password":"abc"}}}]}]}]}`,
			`{"services":[{"addr":"0.0.0.0:2443","handler":{"auth":{"username":"backpack","password":"abc"}}}]}`},
	}
	var previous string
	for _, tc := range fixtures {
		iran := gostRemovalFixture(t, t.TempDir(), tc.iran, "b25l")
		kharej := gostRemovalFixture(t, t.TempDir(), tc.kharej, "b25l")
		id, side := gostRemovalIdentity(iran)
		peer, peerSide := gostRemovalIdentity(kharej)
		if id == "" || id != peer || side != "iran" || peerSide != "kharej" || id == previous {
			t.Fatalf("unexpected match for GOST %s", tc.version)
		}
		other := gostRemovalFixture(t, t.TempDir(), tc.kharej, "dHdv")
		if otherID, _ := gostRemovalIdentity(other); otherID == id {
			t.Fatal("matched a different certificate and shared password")
		}
		previous = id
	}
}

func gostRemovalFixture(t *testing.T, dir, config, cert string) string {
	t.Helper()
	for file, content := range map[string]string{
		"gost.json": config, "cert.pem": "-----BEGIN CERTIFICATE-----\n" + cert + "\n-----END CERTIFICATE-----\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
