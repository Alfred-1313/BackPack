package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// EnsureNFT installs the small runtime dependency used to bind unkeyed or
// licensed listeners to their authenticated Setup peer. Existing rules stay intact.
func EnsureNFT(parent context.Context) error {
	if _, err := exec.LookPath("nft"); err == nil {
		return nil
	}
	if os.Geteuid() != 0 {
		return errors.New("install nftables as root before switching this tunnel's peer")
	}
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	for _, manager := range []string{"apt-get", "dnf", "yum", "apk"} {
		path, err := exec.LookPath(manager)
		if err != nil {
			continue
		}
		args := []string{"install", "-y", "nftables"}
		if manager == "apt-get" {
			args = []string{"install", "-y", "--no-install-recommends", "nftables"}
		}
		if manager == "apk" {
			args = []string{"add", "--no-cache", "nftables"}
		}
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("install nftables: %w: %.500s", err, out)
		}
		if _, err := exec.LookPath("nft"); err != nil {
			return errors.New("nftables was installed but nft is unavailable")
		}
		return nil
	}
	return errors.New("install nftables before switching this tunnel's peer")
}
