package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/pahlavi"
)

func runPahlavi(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if pahlavi.UpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "Pahlavi repository updates require Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		version, source, err := pahlavi.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(fmt.Sprintf("%s - %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the Pahlavi command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if pahlavi.RepositoryInstalled() {
			return ok("Pahlavi is already installed from Alfred-1313/Pahlavi-tunnel.\n")
		}
		release, err := pahlavi.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
	case len(args) == 2 && args[0] == "update" && pahlavi.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack pahlavi install, installed or update <version>\n")
	}
	if err := pahlavi.InstallUpdate(ctx, version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("Pahlavi %s installed from Alfred-1313/Pahlavi-tunnel.\nTunnels use this release the next time they start.\n", version))
}
