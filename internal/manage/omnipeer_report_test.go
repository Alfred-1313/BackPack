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

// The VM provides a local manager and systemctl fixture. Exercise the actual
// authenticated temporary Setup route, including token decoding and join.
func TestOmniPeerSetupKeepsTheIranAddressInEveryMode(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" || os.Getenv("BP_TEST_OMNI_HELPER") != "1" {
		t.Skip("requires the isolated Linux manager fixture")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\nprintf 'active\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for _, mode := range omni.Options() {
		t.Run(mode["value"], func(t *testing.T) {
			name := "qa-report-" + mode["value"]
			iran := "194.107.116.21"
			fields := []string{name, mode["value"], "198.51.100.2", iran, "2443", "",
				"10.201.24.2", "10.201.24.1", "none", "16", ""}
			token := base64.StdEncoding.EncodeToString([]byte(strings.Join(fields, "|")))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			info, err := startPeerJoin(ctx, "127.0.0.1", name, mode["direction"],
				func(context.Context, string, string) (peerJoinResult, error) {
					return peerJoinResult{Driver: "omni", Name: name, Mode: mode["value"], Token: token}, nil
				}, func() {})
			if err != nil {
				t.Fatal(err)
			}
			done, err := ApplySetupLink(FindSetupLink(info.Apply), LinkApplyOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if done.Peer != iran || done.Kind != mode["direction"] || done.Name != name || !done.Active {
				t.Fatalf("wrong peer setup report: %+v", done)
			}
			if (done.AwaitPeer != nil) != (mode["value"] != "hysteria") {
				t.Fatalf("wrong connection probe for %s", mode["value"])
			}
		})
	}
}
