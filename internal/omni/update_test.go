package omni

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/backpack/backpack/internal/app"
)

func TestOmniForkReleaseSignatureBindsTagAndAsset(t *testing.T) {
	key, secret, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	stock := app.ReleasePublicKey
	t.Cleanup(func() { app.ReleasePublicKey = stock })
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(key)
	digest := sha256.Sum256([]byte("bundle fixture"))
	sums := []byte(fmt.Sprintf("%x  %s\n", digest, releaseAsset))
	signature := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(secret, app.ReleaseSignedMessage("omnitunnel/v0.1.0", sums))))
	if got, err := signedAssetDigest("v0.1.0", sums, signature); string(got) != string(digest[:]) || err != nil {
		t.Fatalf("verified asset digest %x, error %v", got, err)
	}
	if _, err := signedAssetDigest("v0.1.1", sums, signature); err == nil {
		t.Fatal("another release tag accepted the signature")
	}
	sums[0] ^= 1
	if _, err := signedAssetDigest("v0.1.0", sums, signature); err == nil {
		t.Fatal("modified checksum accepted the signature")
	}
}

func TestOmniForkReleaseActivationKeepsPreviousBundle(t *testing.T) {
	if !ForkUpdatesSupported() {
		t.Skip("independent OmniTunnel releases use Linux amd64")
	}
	root := t.TempDir()
	names := []string{"manager", "LICENSE"}
	for _, engine := range engines {
		names = append(names, "bin/"+engine)
	}
	archive := bundleFixture(t, names).Bytes()
	if err := activateRelease(root, "v0.1.0", archive); err != nil {
		t.Fatal(err)
	}
	old, _ := activeRelease(root)
	if err := activateRelease(root, "v0.1.1", []byte("bad archive")); err == nil {
		t.Fatal("invalid update was accepted")
	}
	if _, tag := activeRelease(root); tag != "v0.1.0" {
		t.Fatalf("failed update changed the active release to %s", tag)
	}
	if err := activateRelease(root, "v0.1.1", archive); err != nil {
		t.Fatal(err)
	}
	if manager, tag := activeRelease(root); manager == old || tag != "v0.1.1" {
		t.Fatalf("unexpected active release %s at %s", tag, manager)
	}
	if _, err := os.Stat(filepath.Dir(old)); err != nil {
		t.Fatal("the previous bundle is still used by running tunnels", err)
	}
}
