package cli

import (
	"context"
	"fmt"

	"github.com/backpack/backpack/internal/vortexl2"
)

func runVortexL2(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if vortexl2.Supported() {
			return ok("")
		}
		return fail(CodeFailed, "VortexL2 requires Linux\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		version, err := vortexl2.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(version + "\n")
	}
	if !(len(args) == 1 && args[0] == "install" || len(args) == 2 && args[0] == "update" && vortexl2.UpdateCommand(args[1]) != "") {
		return fail(CodeUsage, "use backpack vortexl2 install, installed or update %s\n", vortexl2.Version)
	}
	ctx, cancel := context.WithTimeout(context.Background(), vortexl2.InstallTimeout)
	defer cancel()
	if err := vortexl2.InstallUpdate(ctx, vortexl2.Version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("VortexL2 %s installed from %s.\n", vortexl2.Version, vortexl2.Repository))
}
