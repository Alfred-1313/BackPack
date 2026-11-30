//go:build linux

package l3

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWaterWallTestFilterSurvivesDSCPRewrite(t *testing.T) {
	tools := t.TempDir()
	// The wrapper is tested at the real command boundary, without installing a
	// host rule or requiring root. Include a fake removal for deferred cleanup.
	if err := os.WriteFile(filepath.Join(tools, "iptables"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+":"+os.Getenv("PATH"))
	for _, tc := range []struct {
		name string
		port int
		dscp bool
	}{{"isolated test", 23456, false}, {"permanent tunnel", 0, true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			env, cleanup, err := waterWallFirewall(dir, tc.port, "192.0.2.2")
			if err != nil {
				t.Fatal(err)
			}
			defer cleanup()
			cmd := exec.Command(filepath.Join(dir, "iptables"), "-I", "INPUT", "-s", "192.0.2.1", "-j", "NFQUEUE", "--queue-num", "123")
			cmd.Env = append(os.Environ(), env...)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("wrapper: %v %s", err, out)
			}
			args := string(out)
			for _, want := range []string{"raw\n-I\nPREROUTING", "192.0.2.1", "192.0.2.2", "NFQUEUE\n--queue-num\n123"} {
				if !strings.Contains(args, want) {
					t.Errorf("missing %q: %s", want, args)
				}
			}
			if strings.Contains(args, "--dscp") != tc.dscp {
				t.Fatalf("incorrect DSCP dependency: %s", args)
			}
			if tc.port != 0 && (!strings.Contains(args, "--bytecode") || !strings.Contains(args, "23456")) {
				t.Fatalf("test lost its port filter: %s", args)
			}
		})
	}
}
