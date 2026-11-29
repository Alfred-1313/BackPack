package waterwall

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/app"
)

func TestWaterWallUpdateToken(t *testing.T) {
	tag, err := UpdateTag("ww1.v1.6.0")
	if err != nil || tag != Version || UpdateCommand(tag) != "sudo backpack waterwall update 'ww1.v1.6.0'" {
		t.Fatalf("unexpected token result %q, %v", tag, err)
	}
	for _, token := range []string{"v1.6.0", "ww1.v1.6.0/../../bin", "ww1.v1.6.1-rc1", "ww1." + Protocol17Version} {
		if _, err := UpdateTag(token); err == nil {
			t.Errorf("accepted invalid token %q", token)
		}
	}
}

func TestWaterWallReleaseHashesAreSignedAndBuildSpecific(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	previousKey := app.ReleasePublicKey
	t.Cleanup(func() { app.ReleasePublicKey = previousKey })
	app.ReleasePublicKey = base64.StdEncoding.EncodeToString(public)
	var manifest strings.Builder
	for _, b := range []build{compatible, standard} {
		fmt.Fprintf(&manifest, "%s  %s.zip\n# binary-sha256 %s.zip %s\n", b.archiveHash, b.name, b.name, b.binaryHash)
	}
	sums := []byte(manifest.String())
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(private, app.ReleaseSignedMessage("waterwall/"+Version, sums))))
	for _, b := range []build{compatible, standard} {
		archive, binary, err := releaseHashes(b, sums, sig)
		if err != nil || archive != b.archiveHash || binary != b.binaryHash {
			t.Errorf("%s read the wrong checksums: %s, %s, %v", b.name, archive, binary, err)
		}
	}
	for _, invalid := range []build{
		{version: Protocol17Version, name: compatible.name},
		{version: Version, name: "Waterwall-linux-gcc-arm64"},
	} {
		if _, _, err := releaseHashes(invalid, sums, sig); err == nil {
			t.Errorf("%s %s accepted an unrelated signature or asset", invalid.version, invalid.name)
		}
	}
	if _, _, err := releaseHashes(standard, append(sums, 'x'), sig); err == nil {
		t.Error("modified manifest accepted")
	}
}

func TestWaterWallChoosesCompatibleCoreAndKeepsProtocol17Pinned(t *testing.T) {
	if got := selectedBuild(true, DefaultProtocol); got != compatible {
		t.Fatalf("Iran selected %s", got.name)
	}
	want := compatible
	if standardCPU() {
		want = standard
	}
	if got := selectedBuild(false, DefaultProtocol); got != want {
		t.Fatalf("Kharej selected %s, want %s", got.name, want.name)
	}
	for _, iran := range []bool{true, false} {
		if got := selectedBuild(iran, TestProtocol); got != protocol17 {
			t.Fatalf("protocol 17 selected %s rather than its pinned helper", got.version)
		}
	}
}

func TestWaterWallUpdateRejectsInvalidExecutable(t *testing.T) {
	var buffer bytes.Buffer
	z := zip.NewWriter(&buffer)
	file, err := z.Create("Waterwall")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("not an elf executable")); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	b := build{version: "v1.99.0", name: compatible.name, archiveHash: compatible.archiveHash}
	if _, err := b.unpack(buffer.Bytes()); err == nil || !strings.Contains(err.Error(), "archive checksum") {
		t.Fatalf("wrong archive digest: %v", err)
	}
	b.archiveHash = fmt.Sprintf("%x", sha256.Sum256(buffer.Bytes()))
	if _, err := b.unpack(buffer.Bytes()); err == nil || !strings.Contains(err.Error(), "invalid WaterWall executable") {
		t.Fatalf("invalid executable: %v", err)
	}
}
