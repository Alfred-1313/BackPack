package network

import (
	"os"
	"slices"
	"strings"
	"syscall"

	"github.com/backpack/backpack/internal/optimize"
)

// A managed default applies to new sockets. Do not force BBR back on
// after an operator disables it or selects a different algorithm.
// CongestionControl is a net.Dialer or net.ListenConfig Control that asks for
// TCPCongestion, as every tunnel socket does, for a socket opened outside the
// tunnel's own dialers. Sockets a listener accepts inherit it. Best effort,
// like setCongestion; it never fails the socket.
func CongestionControl(_, _ string, c syscall.RawConn) error {
	_ = c.Control(func(fd uintptr) { setCongestion(fd, TCPCongestion) })
	return nil
}

// TunnelCongestion reports the congestion control algorithm the tunnel's TCP
// sockets end up running under, and the one they asked for.
//
// An empty active value means the question could not be answered — the tunnel
// is not on Linux, or /proc is not readable — which is reported as unknown
// rather than guessed at.
func TunnelCongestion() (active, requested string) {
	if optimize.TCPManaged() {
		actual := procSysctl("net/ipv4/tcp_congestion_control")
		return actual, actual
	}
	requested = TCPCongestion

	available := procSysctl("net/ipv4/tcp_available_congestion_control")
	if available == "" {
		return "", requested
	}
	// The per-socket request succeeds exactly when the kernel offers the
	// algorithm, so this is the same answer setCongestion would get.
	if slices.Contains(strings.Fields(available), requested) {
		return requested, requested
	}
	// It does not, so the sockets keep the system default.
	return procSysctl("net/ipv4/tcp_congestion_control"), requested
}

// procSysctl reads a kernel parameter straight from /proc, returning "" when it
// cannot be read. Reading the file rather than shelling out to sysctl keeps
// this cheap enough to call on every stats poll.
func procSysctl(key string) string {
	b, err := os.ReadFile("/proc/sys/" + key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
