package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/singboxcore"
)

func runSingBox(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if singboxcore.UpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "sing-box repository updates require Linux amd64 or arm64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		version, source, err := singboxcore.InstalledVersion(ctx)
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(fmt.Sprintf("%s - %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the sing-box command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if singboxcore.RepositoryInstalled() {
			return ok("sing-box is already installed from " + singboxcore.Repository + ".\n")
		}
		release, err := singboxcore.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
		if release.Installed != "" {
			version = release.Installed
		}
	case len(args) == 2 && args[0] == "update" && singboxcore.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack sing-box install, installed or update <version>\n")
	}
	tag, err := singboxcore.NormalizeTag(version)
	if err != nil {
		return fail(CodeUsage, "%v\n", err)
	}
	if err := singboxcore.Install(ctx, tag, func(string) {}); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("sing-box %s installed from %s.\nTunnels use this release the next time they start.\n", tag, singboxcore.Repository))
}
