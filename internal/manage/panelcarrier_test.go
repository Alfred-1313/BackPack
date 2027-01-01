package manage

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPanelCarrierPairedSettings(t *testing.T) {
	for _, tr := range []string{"sni", "spoof"} {
		t.Run(tr, func(t *testing.T) {
			n := NewDirectTunnel{Side: "iran", Carrier: tr, Name: "peer1", PeerAddr: "192.0.2.45", Token: strings.Repeat("a", 64), Ports: "2083", TunnelPort: "5900", SNIDomain: "Peer.Example.org", Spoof: &SpoofTune{Profile: "udp"}}
			if err := preparePanelCarrier(&n); err != nil {
				t.Fatal(err)
			}
			if n.PeerAddr != "" || n.SetupFamily != "ipv4" {
				t.Fatal("did not use automatic peer discovery")
			}
			n.PeerAddr = "192.0.2.2"
			spec, err := n.spec()
			if err != nil {
				t.Fatal(err)
			}
			link, err := DecodeShareLink(pendingShareLinkFrom(spec, "192.0.2.1", linkExtras{}))
			if err != nil {
				t.Fatal(err)
			}
			remote, err := MirrorForPeer(link).ToNewDirectTunnel().spec()
			if err != nil {
				t.Fatal(err)
			}
			if remote.Carrier != tr {
				t.Fatal("lost carrier")
			}
			if tr == "sni" && remote.SNIDomain != "peer.example.org" {
				t.Fatal("lost SNI")
			}
			if tr == "spoof" && (remote.Spoof.SpoofPeerIP != "192.0.2.1" || remote.Spoof.SpoofProfile != "udp" || remote.Spoof.SpoofSrcIP != "") {
				t.Fatal("bad peer address, source or packet profile")
			}
		})
	}
}
func TestPanelCarrierValidation(t *testing.T) {
	for _, name := range []string{"https://example.org", "a..com", "127.0.0.1", "abc", ".org", strings.Repeat("a", 64) + ".com", "a.example:22", strings.Repeat("a.", 110) + "com"} {
		if validatePanelSNI(name) == nil {
			t.Errorf("accepted invalid hostname %q", name)
		}
	}
	for _, tune := range []SpoofTune{{SrcIPs: "127.0.0.1"}, {SrcIPs: "0.0.0.0"}, {SrcIPs: "192.0.2.1,192.0.2.2"}, {SrcIPs: "192.0.2.0/24"}, {PeerSrcIP: "192.0.2.3"}, {PeerIP: "192.0.2.3"}, {Profile: "oops"}, {FakeTLS: true}} {
		if validateLocalProfile(&tune) == nil {
			t.Errorf("accepted invalid paired profile %+v", tune)
		}
	}
}
func TestPairedConnectionTestUsesTunnelCases(t *testing.T) {
	o, err := ConnTestSelection("direct", "latency", ConnTestProtocols{Direct: []string{"spoof", "sni"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = o.SetPairedTestOptions("Peer.Example.org", "udp", ""); err != nil {
		t.Fatal(err)
	}
	o.Host = "127.0.0.1"
	s, _, err := StartConnTestIran(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.link.SpoofSrc != "" || len(s.cases) != 2 {
		t.Fatal("unexpected legacy probe or case count")
	}
	for _, c := range s.cases {
		if c.kind != "direct" {
			t.Fatal("not a direct tunnel")
		}
		if !s.root {
			continue
		}
		if c.skip != "" || c.link.Tr != c.tr {
			t.Fatalf("%s not staged: %s", c.tr, c.skip)
		}
		c.link.Host = o.Host
		paired, err := MirrorForPeer(c.link).ToNewDirectTunnel().spec()
		if err != nil {
			t.Fatal(err)
		}
		if c.tr == "sni" && paired.SNIDomain != "peer.example.org" {
			t.Error("wrong hostname")
		}
		if c.tr == "spoof" && paired.Spoof.SpoofPeerIP != o.Host {
			t.Error("peer not bound")
		}
	}
}

// Run in a disposable, offline pair of Linux namespaces. The second namespace
// redeems the generated Connection Test link with the normal backpack binary.
func TestPanelCarrierIsolatedPath(t *testing.T) {
	if os.Getenv("BP_PAIR_LAB") != "1" {
		t.Skip("requires a second isolated namespace")
	}
	oldBinary, oldSoak := connTestBinary, connTestSoak
	defer func() { connTestBinary, connTestSoak = oldBinary, oldSoak }()
	connTestBinary = func() (string, error) { return "/usr/local/bin/backpack", nil }
	connTestSoak = 6
	o, err := ConnTestSelection("direct", "latency", ConnTestProtocols{Direct: []string{"sni", "spoof"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	o.Host = "192.0.2.1"
	if err = o.SetPairedTestOptions("peer.example.org", "udp", ""); err != nil {
		t.Fatal(err)
	}
	s, raw, err := StartConnTestIran(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = os.WriteFile("/tmp/pair-lab.link", []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove("/tmp/pair-lab.link")
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	select {
	case <-s.Joined():
	case <-ctx.Done():
		t.Fatal("remote panel did not join")
	}
	rows := s.Run(ctx, nil)
	if len(rows) != 2 {
		t.Fatalf("expected 2 results, got %d", len(rows))
	}
	for _, r := range rows {
		t.Logf("QA tunnel %s: %s (%d replies) %s", r.Transport, r.Status, r.OK, r.Detail)
		if r.OK == 0 {
			t.Errorf("%s did not echo", r.Transport)
		}
	}
}

// Optional QA fixture. Read browser-generated forms in the disposable VM and
// render both ends through the same config and share-link code as Setup.
func TestPanelCarrierBrowserConfigs(t *testing.T) {
	dir := os.Getenv("BP_PAIR_FORMS")
	if dir == "" {
		t.Skip("requires captured local panel fixtures")
	}
	for _, key := range []string{"sni", "spoof", "sni-edit", "spoof-edit"} {
		t.Run(key, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(dir, key+".json"))
			if err != nil {
				t.Fatal(err)
			}
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			var n NewDirectTunnel
			if err = dec.Decode(&n); err != nil {
				t.Fatal(err)
			}
			if err = preparePanelCarrier(&n); err != nil {
				t.Fatal(err)
			}
			n.PeerAddr = "192.0.2.2"
			local, err := n.spec()
			if err != nil {
				t.Fatal(err)
			}
			link, err := DecodeShareLink(pendingShareLinkFrom(local, "192.0.2.1", linkExtras{}))
			if err != nil {
				t.Fatal(err)
			}
			remote, err := MirrorForPeer(link).ToNewDirectTunnel().spec()
			if err != nil {
				t.Fatal(err)
			}
			for side, spec := range map[string]l3Spec{"iran": local, "peer": remote} {
				_, body, err := directBodyFromSpec(spec)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, key+"-"+side+".toml"), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
