package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/daggerconnect"
)

func runDaggerConnect(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if daggerconnect.ForkUpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "DaggerConnect Free requires Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		version, managed := daggerconnect.InstalledFreeVersion()
		if version == "" {
			return fail(CodeNotFound, "DaggerConnect Free is not installed\n")
		}
		source := "Supplied Free core"
		if managed {
			source = "Installed from Alfred-1313/DaggerConnect"
		}
		return ok(fmt.Sprintf("%s Â· %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the DaggerConnect command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if _, managed := daggerconnect.InstalledFreeVersion(); managed {
			return ok("DaggerConnect Free is already installed from Alfred-1313/DaggerConnect.\n")
		}
		release, err := daggerconnect.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
	case len(args) == 2 && args[0] == "update" && daggerconnect.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack daggerconnect install, installed or update <version>\n")
	}
	if err := daggerconnect.InstallUpdate(ctx, version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("DaggerConnect %s installed from Alfred-1313/DaggerConnect.\nFree tunnels use this release the next time they start.\n", version))
}
