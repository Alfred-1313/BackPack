package easytier

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// Label is the project name BackPack shows for its EasyTier-backed setup.
const Label = "Easy-Mesh v2"

// ReleaseVersion is the version pinned by the installer.
const ReleaseVersion = "v2.6.4"

// EncryptedMTUOverhead is what the pinned helper reserves from --mtu when
// creating its encrypted TUN interface.
const EncryptedMTUOverhead = 20

// TestInterfaceStartupTimeout allows EasyTier to initialize its TUN under load.
const TestInterfaceStartupTimeout = 30 * time.Second

// Protocol validates the outer carrier used by both EasyTier endpoints.
func Protocol(value string) (string, error) {
	switch scheme := strings.ToLower(strings.TrimSpace(value)); scheme {
	case "":
		return "tcp", nil
	case "tcp", "udp", "ws", "wss":
		return scheme, nil
	default:
		return "", fmt.Errorf("invalid EasyTier protocol %q (use TCP, UDP, WS or WSS)", value)
	}
}

var installMu sync.Mutex

func Binary() (string, error) {
	path, _, _, err := installedCore()
	if err != nil {
		return "", fmt.Errorf("the verified EasyTier helper is unavailable: %w", err)
	}
	return path, nil
}

// Ensure installs the signed core when a machine does not have one yet.
func Ensure(ctx context.Context) error {
	installMu.Lock()
	defer installMu.Unlock()
	if _, _, _, err := installedCore(); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	build, err := platform()
	if err != nil {
		return err
	}
	check, err := CheckUpdate(ctx)
	if err != nil {
		return err
	}
	return installRepository(ctx, build, check.Latest)
}
