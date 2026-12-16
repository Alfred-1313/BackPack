package webui

import (
	"context"
	"errors"
	"io"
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
	for _, tc := range []struct {
		replies        string
		fail, commands int
	}{
		{"", 0, 0}, {"n\n", 0, 0}, {"y\n", 0, 2}, {"yes\nno\n", 0, 2}, {"y\ny\n", 1, 1}, {"y\ny\n", 2, 2}, {"y\ny\n", 3, 3}, {"yes\ny\n", 0, 3},
	} {
		var cmds []string
		err := reviewBBRKernel(context.Background(), strings.NewReader(tc.replies), io.Discard, func(args ...string) error {
			cmds = append(cmds, strings.Join(args, " "))
			if len(cmds) == tc.fail {
				return errors.New("apt failed")
			}
			return nil
		})
		if len(cmds) != tc.commands || (err != nil) != (tc.fail != 0) {
			t.Fatalf("%+v got %v %v", tc, cmds, err)
		}
		if len(cmds) > 1 && cmds[1] != "-s --no-remove install linux-xanmod-x64v2" {
			t.Fatal(cmds)
		}
		if len(cmds) > 2 && cmds[2] != "--no-remove -o APT::Get::AllowUnauthenticated=false install linux-xanmod-x64v2" {
			t.Fatal(cmds)
		}
	}
}
