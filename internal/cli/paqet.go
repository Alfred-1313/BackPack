package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/paqetcore"
)

func runPaqet(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if paqetcore.UpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "Paqet repository updates require Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		version, source, err := paqetcore.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(fmt.Sprintf("%s - %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the Paqet command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if paqetcore.RepositoryInstalled() {
			return ok("Paqet is already installed from Alfred-1313/Paqet-Tunnel-Manager.\n")
		}
		release, err := paqetcore.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
	case len(args) == 2 && args[0] == "update" && paqetcore.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack paqet install, installed or update <version>\n")
	}
	if err := paqetcore.InstallUpdate(ctx, version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("Paqet %s installed from Alfred-1313/Paqet-Tunnel-Manager.\nTunnels use this release the next time they start.\n", version))
}
