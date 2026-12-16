package webui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBBRModuleVersion(t *testing.T) {
	for raw, want := range map[string]string{"3\n": "3", "2": "2", "1": "1", "bbr": "", "6.12.0-xanmod": "", "": "", "3rd-party": ""} {
		if got := bbrModuleVersion(raw); got != want {
			t.Errorf("%q gives %q, want %q", raw, got, want)
		}
	}
}

func TestBBRKernelRequiresAllCPUs(t *testing.T) {
	const good = "flags : cx16 lahf_lm popcnt pni ssse3 sse4_1 sse4_2\n"
	if !supportsBBRKernel(good + good) {
		t.Fatal("compatible CPUs rejected")
	}
	for _, cpu := range []string{"", good + "flags: cx16", "flags : cx16 lahf_lm popcnt pni ssse3 sse4_1 sse4_2_invalid"} {
		if supportsBBRKernel(cpu) {
			t.Fatal("accepted missing or incompatible flags")
		}
	}
}

func TestBBRKernelReview(t *testing.T) {
	for _, c := range []struct {
		id, suite string
		ok        bool
	}{{"ubuntu", "noble", true}, {"debian", "trixie", true}, {"ubuntu", "", false}, {"ubuntu", "sid", false}, {"alpine", "noble", false}} {
		s, err := xanSuite("ID=" + c.id + "\nVERSION_CODENAME=" + c.suite + "\n")
		if (err == nil) != c.ok || c.ok && s != c.suite {
			t.Fatal(c, err)
		}
	}
	const rel = "7.3.9-x64v2-xanmod1"
	dep := "Depends: linux-image-" + rel + ", linux-headers-" + rel + "\n"
	if got, err := xanRelease(dep, xanMain); err != nil || got != rel {
		t.Fatal(got, err)
	}
	lts := strings.ReplaceAll(dep, "x64v2", "x64v1")
	if _, err := xanRelease(lts, xanLTS); err != nil {
		t.Fatal(err)
	}
	if _, err := xanRelease(dep, xanLTS); err == nil {
		t.Fatal("accepted MAIN on an LTS-only CPU")
	}
	for _, bad := range []string{lts, "", strings.Replace(dep, "headers", "other", 1), strings.ReplaceAll(dep, "x64v2", "x64v3"), strings.ReplaceAll(dep, "7.3", "../")} {
		if _, err := xanRelease(bad, xanMain); err == nil {
			t.Fatal(bad)
		}
	}
	boot := t.TempDir()
	if err := os.Mkdir(filepath.Join(boot, "grub"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"vmlinuz-" + rel, "initrd.img-" + rel, "grub/grub.cfg"} {
		if verifyBootFiles(boot, rel) == nil {
			t.Fatal("missing", f)
		}
		if err := os.WriteFile(filepath.Join(boot, f), []byte("linux /boot/vmlinuz-"+rel+"\ninitrd /boot/initrd.img-"+rel+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := verifyBootFiles(boot, rel); err != nil {
		t.Fatal(err)
	}
}

func TestBBRPanelGuards(t *testing.T) {
	s := &server{}
	j := &s.netSpeed
	j.transient, j.loaded = true, true
	j.state.ID = 12
	j.choice = bbr3Action
	post := func(body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		s.handleNetSpeed(w, httptest.NewRequest(http.MethodPost, "/api/network/netspeed", strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s: got %d instead of %d", body, w.Code, want)
		}
	}
	post(`{"action":"start","answer":"bbr3"}`, http.StatusBadRequest)
	post(`{"action":"start","answer":"11"}`, http.StatusBadRequest)
	post(`{"action":"install-bbr3","id":11,"answer":"bbr3"}`, http.StatusConflict)
	post(`{"action":"install-bbr3","id":12,"answer":"4"}`, http.StatusConflict)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	j.cancel = cancel
	j.state.Phase = "running"
	post(`{"action":"stop","id":12}`, http.StatusConflict)
	if ctx.Err() != nil {
		t.Fatal("interrupted dpkg")
	}
	j.state.Phase = "downloading"
	post(`{"action":"stop","id":12}`, http.StatusOK)
	if ctx.Err() == nil {
		t.Fatal("ignored stop during download")
	}
}
func TestBBRBootRequiresVersion(t *testing.T) {
	for _, c := range []struct{ version, algorithm, phase, message string }{
		{"", "bbr", "failed", "did not report"}, {"1", "bbr", "failed", "did not report"},
		{"3", "cubic", "finished", "Enable BBRv3"}, {"3", "bbr", "finished", "is active"},
	} {
		got, msg := bbrBootResult("test", c.version, c.algorithm)
		if got != c.phase || !strings.Contains(msg, c.message) {
			t.Fatal(c, got, msg)
		}
	}
}
func TestBBRCompatibleModules(t *testing.T) {
	block := netSpeedCompatibility("6.8.0-155-generic", "bbr", []string{"bbr", "tsunami"}, "ID=ubuntu", false, func(name string) bool { return name == "tcp_nanqinlang" })
	if block["4"] != "" || block["5"] != "" || block["6"] != "" || block["7"] == "" || block["2"] == "" {
		t.Fatal(block)
	}
}

func TestBBRBootEntryIsExact(t *testing.T) {
	const k = "6.18.68-x64v1-xanmod1"
	for _, cfg := range []string{"# linux /vmlinuz-" + k + "\ninitrd /initrd.img-" + k,
		"linux /vmlinuz-" + k + "0\ninitrd /initrd.img-" + k,
		"linux /vmlinuz-" + k + "\nmenuentry other {\ninitrd /initrd.img-" + k,
		"linux /vmlinuz-" + k + "\ninitrd /initrd.img-other"} {
		if grubHasKernel(cfg, k) {
			t.Fatal(cfg)
		}
	}
	if !grubHasKernel("linuxefi /vmlinuz-"+k+" root=abc\ninitrdefi /intel-ucode.img /initrd.img-"+k, k) {
		t.Fatal("valid EFI entry rejected")
	}
}
