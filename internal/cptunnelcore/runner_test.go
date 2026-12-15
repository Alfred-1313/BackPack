package cptunnelcore

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
)

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestValidate(t *testing.T) {
	valid := config.CPTunnelConfig{
		Side:       "iran",
		Method:     "xhttp",
		IranHost:   "198.51.100.10",
		KharejHost: "203.0.113.20",
		Port:       9443,
		Token:      testToken,
		Profile:    "turbo",
		AcceptUDP:  true,
		Ports:      []string{"443=443", "2053"},
	}
	if err := Validate(valid); err != nil {
		t.Fatalf("valid iran config rejected: %v", err)
	}
	kharej := valid
	kharej.Side, kharej.Ports = "kharej", nil
	if err := Validate(kharej); err != nil {
		t.Fatalf("valid kharej config rejected: %v", err)
	}
	if got := EffectiveDownloadPort(valid); got != 9444 {
		t.Fatalf("EffectiveDownloadPort = %d, want 9444", got)
	}

	bad := valid
	bad.DownloadPort = bad.Port
	if err := Validate(bad); err == nil {
		t.Fatal("expected download_port == port to fail validation")
	}
	bad = valid
	bad.BackhaulMaxAge = 15
	if err := Validate(bad); err == nil {
		t.Fatal("expected backhaul_max_age < 30 to fail validation")
	}
	bad = valid
	bad.KharejHost = "2001:db8::2"
	if err := Validate(bad); err == nil {
		t.Fatal("expected mismatched IPv4/IPv6 endpoints to fail validation")
	}
}

func TestDeriveCertsDeterministicAndVerified(t *testing.T) {
	a, err := DeriveCerts(testToken, "cdn.example.org", "203.0.113.20")
	if err != nil {
		t.Fatalf("DeriveCerts(a): %v", err)
	}
	b, err := DeriveCerts(testToken, "cdn.example.org", "203.0.113.20")
	if err != nil {
		t.Fatalf("DeriveCerts(b): %v", err)
	}
	if !bytes.Equal(a.CAPEM, b.CAPEM) || !bytes.Equal(a.UploadCertPEM, b.UploadCertPEM) ||
		!bytes.Equal(a.ExitCertPEM, b.ExitCertPEM) || !bytes.Equal(a.PublicCertPEM, b.PublicCertPEM) {
		t.Fatal("DeriveCerts is not deterministic across repeated calls")
	}
	if a.UUID != b.UUID || a.Path != b.Path || !strings.HasPrefix(a.Path, "/connect/") {
		t.Fatalf("unexpected deterministic identity: uuid=%q path=%q", a.UUID, a.Path)
	}

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(a.CAPEM) {
		t.Fatal("failed to parse CA PEM")
	}
	for _, tc := range []struct {
		name string
		pem  []byte
		dns  string
	}{
		{"upload", a.UploadCertPEM, "cp-upload.internal"},
		{"exit", a.ExitCertPEM, "cp-exit.internal"},
		{"public", a.PublicCertPEM, "cdn.example.org"},
	} {
		blk, _ := pem.Decode(tc.pem)
		if blk == nil {
			t.Fatalf("%s PEM decode failed", tc.name)
		}
		cert, err := x509.ParseCertificate(blk.Bytes)
		if err != nil {
			t.Fatalf("%s parse: %v", tc.name, err)
		}
		if _, err := cert.Verify(x509.VerifyOptions{Roots: pool, DNSName: tc.dns}); err != nil {
			t.Fatalf("%s verify for %s failed: %v", tc.name, tc.dns, err)
		}
	}

	// Token rotation must invalidate old certs/CA.
	c, err := DeriveCerts(strings.Repeat("f", 64), "cdn.example.org", "203.0.113.20")
	if err != nil {
		t.Fatalf("DeriveCerts(rotated): %v", err)
	}
	if bytes.Equal(a.CAPEM, c.CAPEM) || a.UUID == c.UUID || a.Path == c.Path {
		t.Fatal("token rotation did not rotate CA/UUID/Path")
	}
}

func TestBuildConfigs(t *testing.T) {
	c := config.CPTunnelConfig{
		Side:         "iran",
		Method:       "xhttp",
		IranHost:     "198.51.100.10",
		KharejHost:   "203.0.113.20",
		Port:         9443,
		DownloadPort: 9444,
		Token:        testToken,
		Profile:      "aggressive",
		SNI:          "cdn.example.org",
		AcceptUDP:    true,
		Ports:        []string{"8443=443"},
	}
	bundle, err := DeriveCerts(c.Token, EffectiveSNI(c), c.KharejHost)
	if err != nil {
		t.Fatal(err)
	}
	nodeBytes, err := BuildNodeJSON(c, bundle, "127.0.0.1:41001", "", "127.0.0.1:19081", "127.0.0.1:41002")
	if err != nil {
		t.Fatal(err)
	}
	var nj nodeJSON
	if err := json.Unmarshal(nodeBytes, &nj); err != nil {
		t.Fatal(err)
	}
	if nj.Role != "upload" || nj.Backhaul != "203.0.113.20:9443" || nj.Download != "203.0.113.20:9444" || nj.BackhaulMaxAgeSeconds != 60 {
		t.Fatalf("unexpected iran node.json: %+v", nj)
	}
	exCfg := c
	exCfg.Side, exCfg.Ports = "kharej", nil
	exitNodeBytes, err := BuildNodeJSON(exCfg, bundle, ":9444", ":9443", "127.0.0.1:41004", "127.0.0.1:41005")
	if err != nil {
		t.Fatal(err)
	}
	var exNJ nodeJSON
	if err := json.Unmarshal(exitNodeBytes, &exNJ); err != nil {
		t.Fatal(err)
	}
	if exNJ.Role != "exit" || exNJ.Upload != "198.51.100.10:9443" || exNJ.PublicListen != ":9444" || exNJ.BackListen != ":9443" || exNJ.BackhaulMaxAgeSeconds != 0 {
		t.Fatalf("unexpected exit node.json: %+v", exNJ)
	}
	iranXray, err := BuildIranXrayJSON(c, bundle, 41001, 41003, 45000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(iranXray), `"downloadSettings"`) || !strings.Contains(string(iranXray), `"cdn.example.org"`) || !strings.Contains(string(iranXray), `"xmux"`) {
		t.Fatalf("iran xray JSON missing split-path downloadSettings or extra.xmux: %s", iranXray)
	}
	var iranDoc struct {
		Outbounds []struct {
			StreamSettings struct {
				XHTTPSettings struct {
					Extra struct {
						XMux map[string]any `json:"xmux"`
					} `json:"extra"`
				} `json:"xhttpSettings"`
			} `json:"streamSettings"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(iranXray, &iranDoc); err != nil || len(iranDoc.Outbounds) == 0 || iranDoc.Outbounds[0].StreamSettings.XHTTPSettings.Extra.XMux["maxConcurrency"] != "1" {
		t.Fatalf("expected extra.xmux.maxConcurrency=1 in iran xray JSON: %s", iranXray)
	}
	exitXray, err := BuildExitXrayJSON(bundle, 41004)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(exitXray), `"finalRules"`) || !strings.Contains(string(exitXray), bundle.UUID) {
		t.Fatalf("exit xray JSON missing finalRules or UUID: %s", exitXray)
	}
}

func TestReleaseSignatureVerification(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	old := app.ReleasePublicKey
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { app.ReleasePublicKey = old })

	sums := []byte(strings.Repeat("a", 64) + "  cptunnel-linux-amd64\n")
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, app.ReleaseSignedMessage("cptunnel/v1.0.2", sums))) + "\n")
	got, err := digests("v1.0.2", sums, sig, "cptunnel-linux-amd64")
	if err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if got["cptunnel-linux-amd64"] != strings.Repeat("a", 64) {
		t.Fatalf("unexpected hash: %q", got["cptunnel-linux-amd64"])
	}
	if _, err := digests("v1.0.3", sums, sig, "cptunnel-linux-amd64"); err == nil {
		t.Fatal("expected wrong tag to fail signature verification")
	}
}
