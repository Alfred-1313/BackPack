package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/udppadder"
)

func runUDPPadder(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if udppadder.UpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "UDP Padder repository updates require Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		version, source, err := udppadder.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(fmt.Sprintf("%s - %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the UDP Padder command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if udppadder.RepositoryInstalled() {
			return ok("UDP Padder is already installed from Alfred-1313/UDP-Padder.\n")
		}
		release, err := udppadder.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
	case len(args) == 2 && args[0] == "update" && udppadder.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack udp-padder install, installed or update <version>\n")
	}
	if err := udppadder.InstallUpdate(ctx, version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("UDP Padder %s installed from Alfred-1313/UDP-Padder.\nTunnels use this release the next time they start.\n", version))
}
