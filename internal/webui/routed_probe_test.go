package webui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestTunnelPingToleratesAnIsolatedLostEcho(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux ping integration")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "arguments")
	script := `#!/bin/sh
printf '%s\n' "$@" > "$BP_PING_ARGS"
# Model a real path with one lost echo, followed by replies in the same burst.
count=0
while [ "$#" -gt 0 ]; do
 if [ "$1" = -c ]; then shift; count="$1"; fi
 shift
done
if [ "$count" -lt 3 ]; then
 printf '1 packets transmitted, 0 received, 100%% packet loss\n'
 exit 1
fi
printf '64 bytes from 10.201.16.2: icmp_seq=2 ttl=64 time=87.6 ms\n'
printf '64 bytes from 10.201.16.2: icmp_seq=3 ttl=64 time=88.3 ms\n'
printf '3 packets transmitted, 2 received, 33%% packet loss\n'
# iputils may report a failed deadline despite these valid replies.
exit 1
`
	if err := os.WriteFile(filepath.Join(dir, "ping"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("BP_PING_ARGS", log)
	if got := tunnelPing("bpo-test", "10.201.16.2"); got != 88 {
		t.Fatalf("isolated echo loss reported a disconnect: %d", got)
	}
	args, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "-I\nbpo-test\n") || !strings.HasSuffix(string(args), "10.201.16.2\n") {
		t.Fatalf("probe left the configured tunnel: %q", args)
	}
	// A genuinely silent path must turn offline, despite an active local service.
	if err := os.WriteFile(filepath.Join(dir, "ping"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := tunnelPing("bpo-test", "10.201.16.2"); got != -1 {
		t.Fatalf("silent tunnel reported healthy: %d", got)
	}
	// Invalid targets/devices must never reach an executable.
	os.Remove(log)
	for _, pair := range [][2]string{{"bad;dev", "10.201.16.2"}, {"bpo-test", "not-an-ip"}} {
		if got := tunnelPing(pair[0], pair[1]); got != -1 {
			t.Fatalf("invalid probe: %d", got)
		}
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatal("invalid target executed ping")
	}
}

func TestRemovedTunnelDoesNotReuseItsLastHealthyProbe(t *testing.T) {
	probeMu.Lock()
	key := "tunnel-icmp\x00bpo-absent37\x0010.201.16.2"
	probes[key] = &probeEntry{val: 40, at: time.Now()}
	probeMu.Unlock()
	defer func() { probeMu.Lock(); delete(probes, key); probeMu.Unlock() }()
	if got, ready := tunnelPingCached(&TunnelInfo{}, "bpo-absent37", "10.201.16.2"); got != -1 || !ready {
		t.Fatalf("missing interface reused old health: %d, %v", got, ready)
	}
}
