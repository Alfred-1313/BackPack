package cli

import (
	"context"
	"fmt"

	"github.com/backpack/backpack/internal/xraycore"
)

func runXray(args []string) Result {
	if len(args) != 1 {
		return fail(CodeUsage, "use backpack xray install or installed\n")
	}
	ctx := context.Background()
	switch args[0] {
	case "supported":
		if xraycore.UpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "Xray repository updates require Linux amd64 or arm64\n")
	case "installed":
		version, err := xraycore.InstalledVersion(ctx)
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(fmt.Sprintf("%s - Installed from %s\n", version, xraycore.Repository))
	case "install":
		if !isRoot() {
			return fail(CodeFailed, "run the Xray command with sudo\n")
		}
		if version, err := xraycore.InstalledVersion(ctx); err == nil {
			return ok(fmt.Sprintf("Xray %s is already installed.\n", version))
		}
		if err := xraycore.InstallLatest(ctx, func(string) {}); err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version, err := xraycore.InstalledVersion(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		return ok(fmt.Sprintf("Xray %s installed from %s.\n", version, xraycore.Repository))
	default:
		return fail(CodeUsage, "use backpack xray install or installed\n")
	}
}
