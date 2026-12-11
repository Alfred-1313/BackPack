package manage

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"reflect"
	"testing"
)

func TestKharejHysteriaIdentityNamesOnlyTheSelectedPeer(t *testing.T) {
	cert, key, err := newHysteriaIdentity("192.0.2.3")
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(cert) {
		t.Fatal("invalid trust certificate")
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "192.0.2.3"}); err != nil {
		t.Fatal("new Hysteria destination is not trusted", err)
	}
	if err := leaf.VerifyHostname("192.0.2.2"); err == nil {
		t.Fatal("old peer still matches the certificate")
	}
	again, _, err := newHysteriaIdentity("192.0.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if string(cert) == string(again) {
		t.Fatal("a replacement reused its TLS identity")
	}
	if _, _, err := newHysteriaIdentity("0.0.0.0"); err == nil {
		t.Fatal("invalid peer accepted")
	}
}

func TestKharejOmniReverseMuxRevokesOnlyTheOldLogin(t *testing.T) {
	rules := []string{`^R:0[.]0[.]0[.]0:[0-9]+$`}
	before, _ := json.Marshal(map[string][]string{"backpack:previous-key": rules})
	after, err := rotatedOmniMuxAuth(before, "previous-key", "next-key")
	if err != nil {
		t.Fatal(err)
	}
	var users map[string][]string
	if json.Unmarshal(after, &users) != nil || len(users) != 1 ||
		!reflect.DeepEqual(users["backpack:next-key"], rules) {
		t.Fatal("Reverse Mux must keep the original allowed forwards and replace its login")
	}
	if _, err := rotatedOmniMuxAuth(after, "previous-key", "third-key"); err == nil {
		t.Fatal("a stale Setup must not replace a more recent transfer")
	}
	for _, invalid := range []string{`{}`, `{"backpack:previous-key":[],"another":[".*"]}`, `{"backpack:previous-key":[".*"],"another":[".*"]}`} {
		if _, err := rotatedOmniMuxAuth([]byte(invalid), "previous-key", "next-key"); err == nil {
			t.Fatal("an unrelated or incomplete auth file must not be overwritten")
		}
	}
}
