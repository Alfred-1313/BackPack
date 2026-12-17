package webui

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestBBRDisableChoosesWorkingNonBBR(t *testing.T) {
	for _, tc := range []struct{ saved, available, want string }{
		{"vegas", "cubic vegas", "vegas"},
		{"bbr", "bbr cubic reno", "cubic"},
		{"bbr", "bbr reno", "reno"},
		{"bad value", "cubic", "cubic"},
		{"bbr", "bbr", ""},
	} {
		got, err := disabledAlgorithm(tc.saved, func(name string) bool { return slices.Contains(strings.Fields(tc.available), name) })
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%+v got %q %v", tc, got, err)
		}
	}
	for _, name := range netSpeedAlgorithms {
		if got, _ := disabledAlgorithm(name, func(string) bool { return true }); got != "cubic" {
			t.Errorf("restored %q instead of disabling %q", got, name)
		}
	}
}

func TestBBRSelectExactGrubEntry(t *testing.T) {
	const k = "6.8.0-155-generic"
	const grub = `submenu 'Advanced options for Ubuntu' $menuentry_id_option 'gnulinux-advanced-00ab' {
  menuentry Linux --id 'gnulinux-6.8.0-155-generic-advanced-00ab' {
   linux /boot/vmlinuz-6.8.0-155-generic root=UUID=a
   initrd /intel-ucode.img /boot/initrd.img-6.8.0-155-generic
  }
}`
	id := bootMenuID(grub, k)
	if id != "gnulinux-advanced-00ab>gnulinux-"+k+"-advanced-00ab" || !defaultMatches("  set default=\""+id+"\"", id) {
		t.Fatal(id)
	}
	for _, bad := range []string{
		strings.Replace(grub, "generic-advanced", "generic-recovery", 1),
		strings.Replace(grub, "root=", "recovery root=", 1),
		strings.Replace(grub, "initrd.img-", "initrd.img-1", 1),
		strings.Replace(grub, "vmlinuz-", "vmlinuz-1", 1),
		strings.Replace(grub, "00ab", "$bad", 1),
		strings.Replace(grub, "submenu", "menuentry", 1),
		strings.Replace(grub, "initrd /", "}\n  initrd /", 1),
	} {
		if got := bootMenuID(bad, k); got != "" {
			t.Errorf("accepted %q for %s", got, bad)
		}
	}
}

func TestBBRSwitchRollback(t *testing.T) {
	for _, exists := range []bool{false, true} {
		for _, failStage := range []bool{false, true} {
			path := filepath.Join(t.TempDir(), "override.cfg")
			old := grubManaged + "GRUB_DEFAULT='old'\n"
			if exists {
				if err := os.WriteFile(path, []byte(old), 0644); err != nil {
					t.Fatal(err)
				}
			}
			failure := errors.New("fixture")
			count := 0
			err := withBootDefault(path, "new", func() error {
				count++
				if !failStage && count == 1 {
					return failure
				}
				return nil
			}, func() error {
				if !failStage {
					t.Fatal("staged after generator failed")
				}
				return failure
			})
			b, e := os.ReadFile(path)
			if !errors.Is(err, failure) || count != 2 || (exists && (e != nil || string(b) != old)) || (!exists && !errors.Is(e, os.ErrNotExist)) {
				t.Fatal(err, count, e, string(b))
			}
		}
	}
	path := filepath.Join(t.TempDir(), "override.cfg")
	if err := os.WriteFile(path, []byte("GRUB_DEFAULT='manually-edited'"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := withBootDefault(path, "new", nil, nil); err == nil {
		t.Fatal("replaced unmanaged file")
	}
}

func TestBBRXanModRemovalScope(t *testing.T) {
	const stock = "6.8.0-155-generic"
	const k = "7.3.9-x64v2-xanmod1"
	const lts = "6.18.68-x64v1-xanmod1"
	image := "linux-image-" + k
	pkgs := map[string]string{image: "", "linux-headers-" + k: "", xanMain: image + " (= 1), linux-headers-" + k, xanLTS: "linux-image-" + lts, "linux-image-" + stock: "", "linux-image-" + lts: ""}
	plan, err := xanRemovalPlan(stock, k, pkgs)
	if err != nil || !slices.Equal(plan, []string{xanMain, "linux-headers-" + k, image}) {
		t.Fatal(plan, err)
	}
	for _, pair := range [][2]string{{k, k}, {lts, k}, {stock, stock}, {"", k}, {stock, k + ";bad"}, {stock, k + "2"}} {
		if plan, err := xanRemovalPlan(pair[0], pair[1], pkgs); err == nil {
			t.Fatal(pair, plan)
		}
	}
}

func TestBBRPendingAndVerifiedCommands(t *testing.T) {
	s := netSpeedState{Phase: "reboot-required", Choice: switchKernel, RebootRequired: true, BootID: "old", TargetKernel: "6.8.0-155-generic"}
	if !pendingBBRBoot(s, "old") || pendingBBRBoot(s, "new") {
		t.Fatal("wrong boot guard")
	}
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		cmd := verifiedPeerCommands(s)[switchKernel]
		if !strings.HasPrefix(cmd, "sudo backpack network netspeed apply '") {
			t.Fatal(cmd)
		}
		p, err := parseBBRSelection(strings.Split(cmd, "'")[1])
		if err != nil || p.kernel != s.TargetKernel || p.version != "" {
			t.Fatal(p, err)
		}
	}
	s.Choice = cancelBoot
	if len(verifiedPeerCommands(s)) != 0 || pendingBBRBoot(s, "old") {
		t.Fatal("cancelled switch is still offered")
	}
	s = netSpeedState{Choice: disableBBR, Phase: "finished", Congestion: "cubic"}
	if verifiedPeerCommands(s)[disableBBR] != "sudo backpack network netspeed disable" {
		t.Fatal("missing disable command")
	}
	s.Congestion = "bbr"
	if len(verifiedPeerCommands(s)) != 0 {
		t.Fatal("offered unverified command")
	}
}

func TestBBRLifecycleStaleRequest(t *testing.T) {
	s := &server{}
	s.netSpeed.loaded = true
	s.netSpeed.state.ID = 2
	for _, a := range []string{disableBBR, switchKernel, cancelBoot, removeXan} {
		w := httptest.NewRecorder()
		s.handleNetSpeed(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(fmt.Sprintf(`{"action":%q,"id":1,"answer":"bbr"}`, a))))
		if w.Code != http.StatusConflict || s.netSpeed.state.ID != 2 {
			t.Fatal(a, w.Code)
		}
	}
}
