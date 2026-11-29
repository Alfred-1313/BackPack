package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/matrix"
)

func runMatrix(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if matrix.UpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "Matrix (Tinc) repository updates require Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		version, source, err := matrix.InstalledVersion(ctx)
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(fmt.Sprintf("%s - %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the Matrix (Tinc) command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if matrix.RepositoryInstalled() {
			return ok("Matrix (Tinc) is already installed from Alfred-1313/Matrix-Network.\n")
		}
		release, err := matrix.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
	case len(args) == 2 && args[0] == "update" && matrix.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack matrix install, installed or update <version>\n")
	}
	if err := matrix.InstallUpdate(ctx, version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("Matrix (Tinc) %s installed from Alfred-1313/Matrix-Network.\nTunnels use this release the next time they start.\n", version))
}
