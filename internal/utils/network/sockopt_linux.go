//go:build linux

package network

import (
	"github.com/backpack/backpack/internal/optimize"
	"golang.org/x/sys/unix"
)

// Keep the legacy best-effort per-socket default only on unmanaged hosts.
func setCongestion(fd uintptr, algo string) {
	if optimize.TCPManaged() {
		return
	}
	_ = unix.SetsockoptString(int(fd), unix.IPPROTO_TCP, unix.TCP_CONGESTION, algo)
}
