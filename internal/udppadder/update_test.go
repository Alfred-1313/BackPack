package udppadder

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/backpack/backpack/internal/app"
)

func TestUDPPadderSignedManifestRequiresBothExecutables(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	old := app.ReleasePublicKey
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(public)
	t.Cleanup(func() { app.ReleasePublicKey = old })

	const tag = "v1.8"
	sign := func(sums []byte) []byte {
		raw := ed25519.Sign(private, app.ReleaseSignedMessage("udp-padder/"+tag, sums))
		return []byte(base64.StdEncoding.EncodeToString(raw))
	}
	line := func(i int) string {
		helper := helpers[i]
		return fmt.Sprintf("%s  %s\n", helper.hash, helper.name)
	}
	sums := []byte(line(0) + line(1))
	digests, err := releaseDigests(tag, sums, sign(sums))
	if err != nil || digests[helpers[0].name] != helpers[0].hash || digests[helpers[1].name] != helpers[1].hash {
		t.Fatalf("could not verify the pair: %v", err)
	}
	if _, err := releaseDigests("v1.9", sums, sign(sums)); err == nil {
		t.Fatal("accepted a signature from a different release")
	}
	for _, malformed := range []string{line(0), line(0) + line(0)} {
		body := []byte(malformed)
		if _, err := releaseDigests(tag, body, sign(body)); err == nil {
			t.Fatal("accepted a signed manifest missing the depadder")
		}
	}
}
