package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/easytier"
)

func runEasyMesh(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if easytier.UpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "Easy-Mesh v2 repository updates require Linux amd64 or arm64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		version, source, err := easytier.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(fmt.Sprintf("%s - %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the Easy-Mesh v2 command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if easytier.RepositoryInstalled() {
			return ok("Easy-Mesh v2 is already installed from Alfred-1313/Easy-Mesh.\n")
		}
		release, err := easytier.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
	case len(args) == 2 && args[0] == "update" && easytier.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack easy-mesh install, installed or update <version>\n")
	}
	if err := easytier.InstallUpdate(ctx, version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("Easy-Mesh v2 %s installed from Alfred-1313/Easy-Mesh.\nTunnels use this release the next time they start.\n", version))
}
