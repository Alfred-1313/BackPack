package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/gostcore"
)

func runGostCore(engine gostcore.Engine, args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if gostcore.UpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "%s repository updates require Linux amd64 or arm64\n", engine.Label())
	}
	if len(args) == 1 && args[0] == "installed" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		version, source, err := engine.InstalledVersion(ctx)
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(fmt.Sprintf("%s - %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the %s command with sudo\n", engine.Label())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if engine.RepositoryInstalled() {
			return ok(fmt.Sprintf("%s is already installed from %s.\n", engine.Label(), engine.Repository()))
		}
		release, err := engine.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
	case len(args) == 2 && args[0] == "update" && engine.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack %s install, installed or update <version>\n", engine.ID())
	}
	if err := engine.InstallUpdate(ctx, version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("%s %s installed from %s.\nTunnels use this release the next time they start.\n", engine.Label(), version, engine.Repository()))
}
