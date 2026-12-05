package manage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/omni"
)

func TestOmniGREEditPersistsAndRollsBackTheActualFiles(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires the isolated Linux fixture")
	}
	name := "gre-edit-regression"
	dir := omniGREDirectory(name)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("fixture name is already in use")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	original := "TYPE=gre\nROLE=client\nLOCAL_IP=192.0.2.12\nPEER_IP=198.51.100.4\nPORT=4512\nKEY=\nTUN_ADDR=10.10.7.1\nPEER_ADDR=10.10.7.2\nDEV=bpo-regression\nMTU=1400\n"
	for file, body := range map[string]string{"instance.conf": original, "pf.conf": "tcp:48001:48002\n"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	oldRun, oldConfigure, oldState := omniGRECommand, omniGREConfigure, omniGREState
	defer func() { omniGRECommand, omniGREConfigure, omniGREState = oldRun, oldConfigure, oldState }()
	var actions []string
	omniGREState = func(string) (bool, bool) { return true, true }
	omniGRECommand = func(_ context.Context, _ string, args ...string) (string, error) {
		actions = append(actions, args[0])
		return "", nil
	}
	var options omni.SetupOptions
	omniGREConfigure = func(_ context.Context, _ string, next omni.SetupOptions, active bool) error {
		options = next
		return nil
	}
	before, err := ReadOmniGRE(name)
	if err != nil {
		t.Fatal(err)
	}
	form := *before.OmniGRE
	form.GREKey = "4513"
	form.Ports = "48003=48004"
	form.AcceptUDP = true
	mtu := 1320
	form.Tuning = SetupTuning{Preset: "aggressive", MTU: &mtu}
	if _, err := SaveOmniGRE(context.Background(), name, before.Revision, form); err != nil {
		t.Fatal(err)
	}
	if strings.Join(actions, ",") != "stop,start" || options.MTU != 1320 || options.Queue != 4096 {
		t.Fatalf("did not apply real settings: %v %+v", actions, options)
	}
	pf, _ := os.ReadFile(filepath.Join(dir, "pf.conf"))
	if string(pf) != "tcp:48003:48004\nudp:48003:48004\n" {
		t.Fatalf("wrong port forward: %s", pf)
	}
	saved, err := ReadOmniGRE(name)
	if err != nil || saved.OmniGRE.GREKey != "4513" || !saved.AcceptUDP || saved.Tuning.Preset != "aggressive" {
		t.Fatalf("settings disappeared after reopening: %+v %v", saved, err)
	}
	if _, err := SaveOmniGRE(context.Background(), name, before.Revision, form); err == nil {
		t.Fatal("stale save was accepted")
	}
	prior, _ := os.ReadFile(filepath.Join(dir, "instance.conf"))
	omniGREConfigure = func(context.Context, string, omni.SetupOptions, bool) error {
		return errors.New("fixture apply failed")
	}
	form.GREKey = "4514"
	if _, err := SaveOmniGRE(context.Background(), name, saved.Revision, form); err == nil {
		t.Fatal("failed apply was reported as saved")
	}
	after, _ := os.ReadFile(filepath.Join(dir, "instance.conf"))
	if string(after) != string(prior) {
		t.Fatal("failed edit did not restore the old tunnel configuration")
	}
	if strings.Join(actions, ",") != "stop,start,stop,start,stop,start" {
		t.Fatalf("failed edit did not remove the new link before restoring the old one: %v", actions)
	}
}
