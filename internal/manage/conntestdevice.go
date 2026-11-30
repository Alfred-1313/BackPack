package manage

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/utils/network"
	"golang.org/x/sys/unix"
)

var ctOmniDeviceName = regexp.MustCompile(`^bpo[A-Za-z0-9_-]{1,12}$`)

// Bind both the probe and echo socket to the test's actual device. A legacy
// tunnel can have the same private address; an unbound socket would follow
// that older route and measure an unrelated tunnel or report a false timeout.
func ctOmniTestDevice(name string) (string, error) {
	if !ctExtraTestName.MatchString(name) {
		return "", errors.New("invalid temporary OmniTunnel name")
	}
	body, err := os.ReadFile(filepath.Join(app.ConfigDir, "omnitunnel", "inst", name, "instance.conf"))
	if err != nil {
		return "", err
	}
	return ctOmniDeviceFromConfig(string(body))
}

func ctOmniDeviceFromConfig(body string) (string, error) {
	for _, line := range strings.Split(body, "\n") {
		if dev, ok := strings.CutPrefix(line, "DEV="); ok && ctOmniDeviceName.MatchString(dev) {
			return dev, nil
		}
	}
	return "", errors.New("OmniTunnel did not report its temporary test interface")
}

func ctTestDeviceControl(device string) func(string, string, syscall.RawConn) error {
	return func(proto, addr string, raw syscall.RawConn) error {
		if err := network.CongestionControl(proto, addr, raw); err != nil {
			return err
		}
		var bound error
		if err := raw.Control(func(fd uintptr) { bound = unix.BindToDevice(int(fd), device) }); err != nil {
			return err
		}
		return bound
	}
}

func ctTestListener(device string) net.ListenConfig {
	return net.ListenConfig{Control: ctTestDeviceControl(device)}
}
