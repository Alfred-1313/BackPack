package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/pengutunnel"
)

func runPenguTunnel(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if pengutunnel.ForkUpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "PenguTunnel repository updates require Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		version, source, err := pengutunnel.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(fmt.Sprintf("%s - %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the PenguTunnel command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if pengutunnel.RepositoryInstalled() {
			return ok("PenguTunnel is already installed from Alfred-1313/PenguTunnel.\n")
		}
		release, err := pengutunnel.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
	case len(args) == 2 && args[0] == "update" && pengutunnel.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack pengutunnel install, installed or update <version>\n")
	}
	if err := pengutunnel.InstallUpdate(ctx, version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("PenguTunnel %s installed from Alfred-1313/PenguTunnel.\nTunnels use this release the next time they start.\n", version))
}
