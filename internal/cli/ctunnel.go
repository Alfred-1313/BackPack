package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/ctunnelcore"
)

func runCTunnel(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if ctunnelcore.Supported() {
			return ok("")
		}
		return fail(CodeFailed, "C-Tunnel requires Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		v, err := ctunnelcore.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(v + "\n")
	}
	if !isRoot() {
		return fail(CodeFailed, "run the C-Tunnel command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var err error
	switch {
	case len(args) == 1 && args[0] == "install":
		err = ctunnelcore.Ensure(ctx)
	case len(args) == 2 && args[0] == "update" && ctunnelcore.UpdateCommand(args[1]) != "":
		err = ctunnelcore.InstallUpdate(ctx, args[1])
	default:
		return fail(CodeUsage, "use backpack ctunnel install, installed or update <version>\n")
	}
	if err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	version, err := ctunnelcore.InstalledVersion()
	if err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("C-Tunnel %s installed from %s.\n", version, ctunnelcore.Repository))
}
