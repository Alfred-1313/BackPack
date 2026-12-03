package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/wattunnelcore"
)

func runWatTunnel(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if wattunnelcore.Supported() {
			return ok("")
		}
		return fail(CodeFailed, "WatTunnel requires Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		v, err := wattunnelcore.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(v + "\n")
	}
	if !isRoot() {
		return fail(CodeFailed, "run the WatTunnel command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var err error
	switch {
	case len(args) == 1 && args[0] == "install":
		err = wattunnelcore.Ensure(ctx)
	case len(args) == 2 && args[0] == "update" && wattunnelcore.UpdateCommand(args[1]) != "":
		err = wattunnelcore.InstallUpdate(ctx, args[1])
	default:
		return fail(CodeUsage, "use backpack wattunnel install, installed or update <version>\n")
	}
	if err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	version, err := wattunnelcore.InstalledVersion()
	if err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("WatTunnel %s installed from %s.\n", version, wattunnelcore.Repository))
}
