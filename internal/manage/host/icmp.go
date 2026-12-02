package host

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
)

const icmpEchoPath = "/proc/sys/net/ipv4/icmp_echo_ignore_all"
const icmpTokenPrefix = "bp-icmp://1."

var icmpMu sync.Mutex

// ICMPEchoReplies reads the live kernel setting. Enabled means the machine
// replies to IPv4 Echo Requests, the inverse of icmp_echo_ignore_all.
func ICMPEchoReplies() (bool, error) {
	if runtime.GOOS != "linux" {
		return false, errors.New("IPv4 ping controls require Linux")
	}
	icmpMu.Lock()
	defer icmpMu.Unlock()
	return readICMPEcho(icmpEchoPath)
}
func readICMPEcho(path string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("read IPv4 ping setting: %w", err)
	}
	switch strings.TrimSpace(string(raw)) {
	case "0":
		return true, nil
	case "1":
		return false, nil
	}
	return false, errors.New("unrecognized IPv4 ping setting")
}

// SetICMPEchoReplies matches writing 0 or 1 to /proc. It deliberately changes
// only the running kernel, without creating a sysctl.d file or firewall rule.
func SetICMPEchoReplies(enabled bool) (bool, error) {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return false, errors.New("changing IPv4 ping replies requires root on Linux")
	}
	icmpMu.Lock()
	defer icmpMu.Unlock()
	return writeICMPEcho(icmpEchoPath, enabled)
}
func writeICMPEcho(path string, enabled bool) (bool, error) {
	current, err := readICMPEcho(path)
	if err != nil {
		return false, err
	}
	if current == enabled {
		return current, nil
	}
	value := "1\n"
	if enabled {
		value = "0\n"
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return current, fmt.Errorf("change IPv4 ping setting: %w", err)
	}
	n, writeErr := io.WriteString(f, value)
	closeErr := f.Close()
	if writeErr == nil && n != len(value) {
		writeErr = io.ErrShortWrite
	}
	if err := errors.Join(writeErr, closeErr); err != nil {
		return current, fmt.Errorf("change IPv4 ping setting: %w", err)
	}
	actual, err := readICMPEcho(path)
	if err != nil {
		return false, err
	}
	if actual != enabled {
		return actual, errors.New("the kernel did not apply the IPv4 ping setting")
	}
	return actual, nil
}

// The token contains only a version and the requested boolean, not executable
// commands or a credential. Applying it still requires an explicit root action.
func ICMPEchoToken(enabled bool) string {
	value := byte(0)
	if enabled {
		value = 1
	}
	return icmpTokenPrefix + base64.RawURLEncoding.EncodeToString([]byte{1, value})
}
func ParseICMPEchoToken(token string) (bool, error) {
	body, ok := strings.CutPrefix(token, icmpTokenPrefix)
	if !ok || len(body) != 3 {
		return false, errors.New("invalid IPv4 ping token; copy the command from Overview")
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(body)
	if err != nil || len(raw) != 2 || raw[0] != 1 || raw[1] > 1 {
		return false, errors.New("invalid IPv4 ping token; copy the command from Overview")
	}
	return raw[1] == 1, nil
}
func ICMPEchoCommand(enabled bool) string {
	return "sudo backpack network icmp apply '" + ICMPEchoToken(enabled) + "'"
}
