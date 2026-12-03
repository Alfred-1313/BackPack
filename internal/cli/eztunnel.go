package cli

import (
	"context"
	"fmt"

	"github.com/backpack/backpack/internal/eztunnelcore"
)

func runEZTunnel(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if eztunnelcore.Supported() {
			return ok("")
		}
		return fail(CodeFailed, "EZTunnel requires Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		v, err := eztunnelcore.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(v + "\n")
	}
	if !isRoot() {
		return fail(CodeFailed, "run the EZTunnel command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), eztunnelcore.InstallTimeout)
	defer cancel()
	var err error
	switch {
	case len(args) == 1 && args[0] == "install":
		err = eztunnelcore.Ensure(ctx)
	case len(args) == 2 && args[0] == "update" && eztunnelcore.UpdateCommand(args[1]) != "":
		err = eztunnelcore.InstallUpdate(ctx, args[1])
	default:
		return fail(CodeUsage, "use backpack eztunnel install, installed or update <version>\n")
	}
	if err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	version, err := eztunnelcore.InstalledVersion()
	if err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("EZTunnel %s installed from %s.\n", version, eztunnelcore.Repository))
}
