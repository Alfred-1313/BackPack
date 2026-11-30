package daggerconnect

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// The supplied core suppresses automatic kernel echo replies. Its broad DROP
// also catches raw ICMP written by other tunnels. Keep the suppression for
// packets without a userspace socket owner and leave other engines' data alone.
// The same transformation applies to add, check and delete, so core cleanup
// continues to remove precisely the rule it installed.
const scopedFirewall = `#!/bin/sh
set -eu
output= protocol= kind= target=
previous=
for arg in "$@"; do
 case "$previous:$arg" in
  -A:OUTPUT|-I:OUTPUT|-C:OUTPUT|-D:OUTPUT) output=1 ;;
  -p:icmp|--protocol:icmp) protocol=1 ;;
  --icmp-type:0|--icmp-type:0/0|--icmp-type:echo-reply) kind=1 ;;
  -j:DROP|--jump:DROP) target=1 ;;
 esac
 previous=$arg
done
if [ -n "$output" ] && [ -n "$protocol" ] && [ -n "$kind" ] && [ -n "$target" ]; then
 set -- "$@" -m owner ! --uid-owner 0-4294967294
fi
exec "$BACKPACK_DAGGER_IPTABLES" "$@"
`

func firewallEnvironment() ([]string, func(), error) {
	iptables, err := exec.LookPath("iptables")
	if err != nil {
		return nil, nil, fmt.Errorf("DaggerConnect firewall: %w", err)
	}
	dir, err := os.MkdirTemp("", "backpack-dagger-fw-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	if err := os.WriteFile(filepath.Join(dir, "iptables"), []byte(scopedFirewall), 0700); err != nil {
		cleanup()
		return nil, nil, err
	}
	return []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "BACKPACK_DAGGER_IPTABLES=" + iptables}, cleanup, nil
}
