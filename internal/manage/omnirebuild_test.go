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

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/omni"
)

func omniRebuildFixture(t *testing.T, name, role string) string {
	t.Helper()
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires the isolated Linux fixture")
	}
	dir := omniGREDirectory(name)
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("fixture name is already in use")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	conf := "TYPE=gre\nROLE=" + role + "\nLOCAL_IP=192.0.2.12\nPEER_IP=198.51.100.4\nPORT=4512\nKEY=\nTUN_ADDR=10.10.71.1\nPEER_ADDR=10.10.71.2\nDEV=bpo-regression\nMTU=1400\n"
	files := map[string]string{filepath.Join(dir, "instance.conf"): conf, filepath.Join(dir, "pf.conf"): "tcp:48001:48002\n",
		filepath.Join(dir, "panel-settings.json"): `{"Preset":"balance"}`, filepath.Join(app.ServiceDir, omni.ServiceName(name)): "[Service]\nExecStart=/bin/true\n",
		filepath.Join(app.ServiceDir, omni.ServiceName(name)+".d", "backpack-tuning.conf"): "[Service]\nExecStartPost=-/bin/ip link set dev bpo-regression txqueuelen 512 mtu 1400\n"}
	for path, text := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		os.RemoveAll(dir)
		os.Remove(filepath.Join(app.ServiceDir, omni.ServiceName(name)))
		os.RemoveAll(filepath.Join(app.ServiceDir, omni.ServiceName(name)+".d"))
		os.Remove(app.ConfigPath(name))
		os.Remove(filepath.Join(app.ServiceDir, app.ServiceName(name)))
	})
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\ncase \"$1\" in\nshow) case \"$*\" in *--property=LoadState,ActiveState,MainPID*) printf \"%s\\n\" LoadState=loaded ActiveState=inactive MainPID=0;; *) echo 777;; esac;;\nis-active) echo active;;\nis-enabled) echo enabled;;\nesac\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return conf
}

func TestOmniTransportReplacementPreservesSettingsAndRollsBack(t *testing.T) {
	for _, external := range []bool{false, true} {
		for _, fail := range []bool{false, true} {
			t.Run(map[bool]string{false: "native", true: "omni"}[external]+map[bool]string{false: "-success", true: "-failure"}[fail], func(t *testing.T) {
				name := "qa-rebuild"
				sibling := "qa-unrelated"
				siblingBody := omniRebuildFixture(t, sibling, "client")
				original := omniRebuildFixture(t, name, "client")
				oldRun, oldState := omniGRECommand, omniGREState
				oldRemove := removeRebuildDestination
				t.Cleanup(func() { omniGRECommand, omniGREState = oldRun, oldState; removeRebuildDestination = oldRemove })
				// The setup fixture represents the manager's files but does not install
				// real interfaces. Model only the manager's scoped removal.
				removeRebuildDestination = func(_ context.Context, driver, target string) error {
					if target != name || driver != "omni" {
						t.Fatalf("unrelated removal: %s %s", driver, target)
					}
					return os.RemoveAll(omniGREDirectory(target))
				}
				var actions []string
				omniGREState = func(string) (bool, bool) { return true, true }
				omniGRECommand = func(_ context.Context, _ string, args ...string) (string, error) {
					if len(args) < 2 || args[1] != name {
						t.Fatalf("unrelated service action: %v", args)
					}
					actions = append(actions, args[0])
					return "", nil
				}
				info, err := ReadOmniGRE(name)
				if err != nil {
					t.Fatal(err)
				}
				plan, err := PrepareOmniGRERebuild(name, info.Revision)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := PrepareOmniGRERebuild(name, "stale"); err == nil {
					t.Fatal("stale editor accepted")
				}
				err = plan.replace(external, func() error {
					if update, err := lockUpdate(); err == nil {
						update.Close()
						t.Fatal("updater entered during replacement")
					}
					if _, err := os.Stat(omniGREDirectory(name)); !errors.Is(err, os.ErrNotExist) {
						t.Fatal("old instance not staged")
					}
					if external {
						os.MkdirAll(omniGREDirectory(name), 0700)
						os.WriteFile(filepath.Join(omniGREDirectory(name), "instance.conf"), []byte(strings.Replace(strings.Replace(original, "TYPE=gre", "TYPE=udp", 1), "KEY=\n", "KEY="+strings.Repeat("a", 64)+"\n", 1)), 0600)
					} else {
						os.WriteFile(app.ConfigPath(name), []byte("new native config"), 0600)
						os.WriteFile(filepath.Join(app.ServiceDir, app.ServiceName(name)), []byte("new native unit"), 0644)
					}
					if fail {
						return errors.New("fixture install failure")
					}
					return nil
				})
				if fail {
					if err == nil || !strings.Contains(err.Error(), "fixture install failure") {
						t.Fatalf("failure hidden: %v", err)
					}
					body, _ := os.ReadFile(filepath.Join(omniGREDirectory(name), "instance.conf"))
					if string(body) != original {
						t.Fatalf("old config not restored after replacement failure: %v", err)
					}
					saved, e := ReadOmniGRE(name)
					if e != nil || saved.Revision != info.Revision {
						t.Fatalf("forwards or tuning were not restored: %v", e)
					}
					if strings.Join(actions, ",") != "stop,start" {
						t.Fatalf("old service not restarted: %v", actions)
					}
					if _, e := os.Stat(app.ConfigPath(name)); !errors.Is(e, os.ErrNotExist) {
						t.Fatal("partial native config remained")
					}
				} else if err != nil {
					t.Fatal(err)
				}
				if body, err := os.ReadFile(filepath.Join(omniGREDirectory(sibling), "instance.conf")); err != nil || string(body) != siblingBody {
					t.Fatal("unrelated tunnel config changed", err)
				}
				if _, err := os.Stat(filepath.Join(app.ServiceDir, omni.ServiceName(sibling))); err != nil {
					t.Fatal("unrelated service disappeared", err)
				}
				backups, _ := filepath.Glob(filepath.Join(app.ConfigDir, ".rebuild-omni-*"))
				if len(backups) != 0 {
					t.Fatalf("abandoned snapshots: %v", backups)
				}
			})
		}
	}
}

func TestReplacementLinksDoNotCollideWithRoutedSetupAndKeepLegacyLinks(t *testing.T) {
	inner, _ := json.Marshal(peerJoinResult{Driver: "omni", Mode: "gre", Name: "example", Token: base64.StdEncoding.EncodeToString([]byte("example|gre|198.51.100.4|192.0.2.12|4512||10.10.71.2|10.10.71.1|none|16|"))})
	routed := routedLinkScheme + base64.RawURLEncoding.EncodeToString(inner)
	if !isCompleteSetupLink(routed) {
		t.Fatal("routed link no longer recognized")
	}
	if _, err := decodeRebuildLink(routed); err == nil {
		t.Fatal("routed link mistaken for a replacement")
	}
	peer, _ := encodeRemovalLink(removalLink{Name: "example", ID: strings.Repeat("a", 64), Driver: "omni"})
	plan := RebuildPlan{peer: peer}
	info, err := plan.SetupCommand(SetupLinkInfo{Link: routed})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(info.Link, "backpack://b.") || !isCompleteSetupLink(info.Link) {
		t.Fatal("replacement link not recognized")
	}
	legacy := strings.Replace(info.Link, rebuildScheme, routedLinkScheme, 1)
	for _, raw := range []string{info.Link, legacy} {
		decoded, err := decodeRebuildLink(raw)
		if err != nil || decoded.Setup != routed {
			t.Fatalf("replacement decode: %+v %v", decoded, err)
		}
		if FindSetupLink("sudo backpack link apply '"+raw+"'") != raw {
			t.Fatal("CLI lost replacement token")
		}
	}
}

func TestOmniReplacementCommandChangesOnlyItsMatchingKharej(t *testing.T) {
	name := "qa-replace-kharej"
	omniRebuildFixture(t, name, "server")
	oldRun, oldState := omniGRECommand, omniGREState
	t.Cleanup(func() { omniGRECommand, omniGREState = oldRun, oldState })
	omniGREState = func(string) (bool, bool) { return true, true }
	omniGRECommand = func(context.Context, string, ...string) (string, error) { return "", nil }
	id, side := routedRemovalIdentity("omni", name)
	if side != "kharej" || id == "" {
		t.Fatal("missing fixture fingerprint")
	}
	peer, err := encodeRemovalLink(removalLink{Name: name, ID: id, Driver: "omni"})
	if err != nil {
		t.Fatal(err)
	}
	setup, err := (ShareLink{V: 1, Kind: "reverse", From: "iran", Name: name, Tr: "tcp", Tok: strings.Repeat("x", 32), Host: "127.0.0.1", Port: "24445", Preset: "turbo"}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := (RebuildPlan{peer: peer}).SetupCommand(SetupLinkInfo{Link: setup})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySetupLink(wrapped.Link, LinkApplyOptions{Name: "unrelated"}); err == nil {
		t.Fatal("replacement accepted another tunnel name")
	}
	if _, err := os.Stat(filepath.Join(omniGREDirectory(name), "instance.conf")); err != nil {
		t.Fatal("rejected command changed the old tunnel")
	}
	out, err := ApplySetupLink(wrapped.Apply, LinkApplyOptions{})
	if err != nil || !out.Updated || !out.Active || out.Name != name {
		t.Fatalf("actual replacement command failed: %+v %v", out, err)
	}
	if _, err := os.Stat(omniGREDirectory(name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("old OmniTunnel instance remained after replacement")
	}
	if _, err := os.Stat(app.ConfigPath(name)); err != nil {
		t.Fatal("new BackPack config is missing")
	}
}
