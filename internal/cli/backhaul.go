package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/backhaulpremium"
)

func runBackhaul(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if backhaulpremium.ForkUpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "Backhaul repository updates require Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		version, source, err := backhaulpremium.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(fmt.Sprintf("%s - %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the Backhaul command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if backhaulpremium.RepositoryInstalled() {
			return ok("Backhaul is already installed from Alfred-1313/Backhaul.\n")
		}
		release, err := backhaulpremium.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
	case len(args) == 2 && args[0] == "update" && backhaulpremium.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack backhaul install, installed or update <version>\n")
	}
	if err := backhaulpremium.InstallUpdate(ctx, version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("Backhaul %s installed from Alfred-1313/Backhaul.\nTunnels use this release the next time they start.\n", version))
}
