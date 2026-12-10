package gostdirect

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/app"
)

func TestPeerSwitchPreservesExistingForwardsAndRotatesIdentity(t *testing.T) {
	for _, test := range []struct {
		name, prefix, body string
		version            int
	}{
		{"v2", "bpgost2.", `{"ServeNodes":["tcp://0.0.0.0:8443/127.0.0.1:9000"],"ChainNodes":["relay+tls://backpack:old@192.0.2.1:7443?secure=true"],"extra":{"keep":true}}`, 2},
		{"v3", "bpgost1.", `{"services":[{"addr":"0.0.0.0:8443"}],"chains":[{"hops":[{"nodes":[{"addr":"192.0.2.1:7443","dialer":{"type":"tls","tls":{"serverName":"192.0.2.1"}},"connector":{"type":"relay","auth":{"password":"old"}}}]}]}],"extra":{"keep":true}}`, 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			name := "test-instance"
			dir := filepath.Join(root, name)
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			oldCert, oldKey, err := relayTLSIdentity(netip.MustParseAddr("192.0.2.1"))
			if err != nil {
				t.Fatal(err)
			}
			tokenBody, err := json.Marshal(map[string]any{
				"name": name, "peer": "192.0.2.1", "port": 7443, "target": 9000,
				"certificate": string(oldCert), "key": string(oldKey), "password": "old", "version": test.version,
			})
			if err != nil {
				t.Fatal(err)
			}
			token := test.prefix + base64.StdEncoding.EncodeToString(tokenBody)
			for file, body := range map[string][]byte{"gost.json": []byte(test.body), "cert.pem": oldCert, "setup-token": []byte(token)} {
				if err := os.WriteFile(filepath.Join(dir, file), body, 0600); err != nil {
					t.Fatal(err)
				}
			}
			plan, err := PreparePeerSwitch(root, name, test.version, netip.MustParseAddr("192.0.2.2"))
			if err != nil || !plan.MatchesToken(token) {
				t.Fatalf("prepare switch: %v", err)
			}
			if err := plan.CheckUnchanged(); err != nil {
				t.Fatal(err)
			}
			if err := plan.Save(); err != nil {
				t.Fatal(err)
			}
			if err := plan.CheckUnchanged(); err == nil {
				t.Fatal("the saved operation is still valid against the new configuration")
			}
			info, err := ReadStatus(root, name)
			if err != nil || info.Endpoint != "192.0.2.2:7443" || info.ListenerPort != "8443" || info.peerKey == [32]byte{} {
				t.Fatalf("the local relay or forwarding port was lost: %v", err)
			}
			if bytes.Equal(info.Certificate, oldCert) {
				t.Fatal("the old relay certificate was kept")
			}
			payload, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(plan.SetupToken, test.prefix))
			if err != nil {
				t.Fatal(err)
			}
			var next struct{ Certificate, Key, Password string }
			if err := json.Unmarshal(payload, &next); err != nil {
				t.Fatal(err)
			}
			pair, err := tls.X509KeyPair([]byte(next.Certificate), []byte(next.Key))
			if err != nil || next.Password == "old" || next.Password == "" {
				t.Fatalf("the new Kharej has invalid credentials: %v", err)
			}
			if err := pair.Leaf.VerifyHostname("192.0.2.2"); err != nil {
				t.Fatal(err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(oldCert) {
				t.Fatal("old test certificate was invalid")
			}
			if _, err := pair.Leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "192.0.2.2"}); err == nil {
				t.Fatal("the previous certificate still trusts the relay")
			}
			raw, err := os.ReadFile(filepath.Join(dir, "gost.json"))
			if err != nil || !bytes.Contains(raw, []byte(`"keep": true`)) {
				t.Fatal("extra configuration was lost")
			}
			if err := app.WriteFileAtomic(filepath.Join(dir, "gost.json"), []byte(test.body), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := PreparePeerSwitch(root, name, test.version, netip.MustParseAddr("192.0.2.3")); err == nil {
				t.Fatal("an inconsistent token was accepted")
			}
		})
	}
}
