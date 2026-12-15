package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/cptunnelcore"
)

func runCPTunnel(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if cptunnelcore.Supported() {
			return ok("")
		}
		return fail(CodeFailed, "CP-Tunnel requires Linux amd64 or arm64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		v, err := cptunnelcore.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(v + "\n")
	}
	if !isRoot() {
		return fail(CodeFailed, "run the CP-Tunnel command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var err error
	switch {
	case len(args) == 1 && args[0] == "install":
		err = cptunnelcore.Ensure(ctx)
	case len(args) == 2 && args[0] == "update" && cptunnelcore.UpdateCommand(args[1]) != "":
		err = cptunnelcore.InstallUpdate(ctx, args[1])
	default:
		return fail(CodeUsage, "use backpack cptunnel install, installed or update <version>\n")
	}
	if err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	version, err := cptunnelcore.InstalledVersion()
	if err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("CP-Tunnel %s installed from %s.\n", version, cptunnelcore.Repository))
}
