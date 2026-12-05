package manage

import (
	"context"
	"encoding/base64"
	"encoding/json"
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

// Follow the actual CLI link route with a pre-existing Kharej instance.
func TestEditedOmniGRESetupLinkUpdatesOnlyTheMatchingKharejTunnel(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires the isolated Linux fixture")
	}
	name := "gre-far-edit-regression"
	dir := omniGREDirectory(name)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("fixture name is already in use")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	conf := filepath.Join(dir, "instance.conf")
	original := "TYPE=gre\nROLE=server\nLOCAL_IP=198.51.100.4\nPEER_IP=192.0.2.12\nPORT=4512\nKEY=\nTUN_ADDR=10.10.7.2\nPEER_ADDR=10.10.7.1\nDEV=bpo-far-edit\nMTU=1400\n"
	if err := os.WriteFile(conf, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	forwards := filepath.Join(dir, "pf.conf")
	if err := os.WriteFile(forwards, []byte("tcp:48001:48002\n"), 0600); err != nil {
		t.Fatal(err)
	}
	oldRun, oldConfigure, oldState := omniGRECommand, omniGREConfigure, omniGREState
	defer func() { omniGRECommand, omniGREConfigure, omniGREState = oldRun, oldConfigure, oldState }()
	running := true
	var actions []string
	var applied omni.SetupOptions
	omniGREState = func(string) (bool, bool) { return running, true }
	omniGRECommand = func(_ context.Context, _ string, args ...string) (string, error) {
		actions = append(actions, args[0])
		return "", nil
	}
	omniGREConfigure = func(_ context.Context, _ string, options omni.SetupOptions, active bool) error {
		if active != running {
			t.Fatal("stopped tunnel must not be started by an edit")
		}
		applied = options
		return nil
	}
	iran := map[string]string{"TYPE": "gre", "LOCAL_IP": "192.0.2.12", "PEER_IP": "198.51.100.4", "PORT": "4513",
		"TUN_ADDR": "10.10.8.1", "PEER_ADDR": "10.10.8.2"}
	options := omni.SetupOptions{Queue: 4096, MTU: 1320}
	setup := func() string {
		data, err := json.Marshal(peerJoinResult{Driver: "omni", Mode: "gre", Name: name,
			Token: omniTokenFromInstance(name, iran), OmniOptions: options})
		if err != nil {
			t.Fatal(err)
		}
		return routedLinkScheme + base64.RawURLEncoding.EncodeToString(data)
	}
	out, err := applyRoutedLink(setup(), LinkApplyOptions{})
	if err != nil || !out.Active || !out.Updated || applied != options || strings.Join(actions, ",") != "stop,start" {
		t.Fatalf("edited Setup did not update the existing Kharej tunnel: %+v %v, %v", out, err, actions)
	}
	body, values, err := readOmniInstance(name)
	if err != nil || values["PORT"] != "4513" || values["MTU"] != "1320" ||
		values["TUN_ADDR"] != "10.10.8.2" || values["PEER_ADDR"] != "10.10.8.1" {
		t.Fatalf("settings did not reach Kharej: %s %v", body, err)
	}
	if got, _ := os.ReadFile(forwards); string(got) != "tcp:48001:48002\n" {
		t.Fatal("editing changed Kharej's own forwarding rules")
	}
	iran["LOCAL_IP"] = "192.0.2.13"
	if _, err := applyRoutedLink(setup(), LinkApplyOptions{}); err == nil || !strings.Contains(err.Error(), "Move On") {
		t.Fatalf("normal edit accepted an Iran address change: %v", err)
	}
	iran["LOCAL_IP"] = "192.0.2.12"
	iran["KEY"] = strings.Repeat("ab", 32)
	if _, err := applyRoutedLink(setup(), LinkApplyOptions{}); err == nil {
		t.Fatal("a different engine secret was accepted")
	}
	delete(iran, "KEY")
	running = false
	actions = nil
	options.MTU = 1350
	if out, err := applyRoutedLink(setup(), LinkApplyOptions{}); err != nil || out.Active || !out.Updated || len(actions) != 0 {
		t.Fatalf("stopped tunnel settings did not save without a restart: %+v %v", out, err)
	}
}

func TestOmniMTProxyForwardRollsBackWhenTheTunnelCannotRestart(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires the isolated Linux fixture")
	}
	name := "omni-mtp-rollback"
	dir := omniGREDirectory(name)
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	conf := "TYPE=gre\nROLE=client\nPEER_ADDR=10.10.7.2\n"
	const original = "udp:49003:49004\ntcp:49001:49002\n"
	for file, body := range map[string]string{"instance.conf": conf, "pf.conf": original} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	oldRun, oldState := omniGRECommand, omniGREState
	t.Cleanup(func() { omniGRECommand, omniGREState = oldRun, oldState })
	omniGREState = func(string) (bool, bool) { return true, true }
	var actions []string
	omniGRECommand = func(_ context.Context, _ string, args ...string) (string, error) {
		actions = append(actions, args[0])
		if len(actions) == 2 {
			return "", errors.New("fixture start failed")
		}
		return "", nil
	}
	err := ApplyOmniMTProxyForward(context.Background(), name, "49003=10.10.7.2:49004", false)
	if err == nil || !strings.Contains(err.Error(), "fixture start failed") {
		t.Fatalf("a failed start was not reported: %v", err)
	}
	pf, err := os.ReadFile(filepath.Join(dir, "pf.conf"))
	if err != nil || string(pf) != original || strings.Join(actions, ",") != "stop,start,stop,start" {
		t.Fatalf("forward rollback failed: %q %v %v", pf, actions, err)
	}
}
