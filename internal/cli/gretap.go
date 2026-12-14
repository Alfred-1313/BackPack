package cli

import (
	"context"
	"fmt"

	"github.com/backpack/backpack/internal/gretapcore"
)

func runGretap(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if gretapcore.Supported() {
			return ok("")
		}
		return fail(CodeFailed, "Gretap requires Linux\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		version, err := gretapcore.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(version + "\n")
	}
	if !(len(args) == 1 && args[0] == "install" || len(args) == 2 && args[0] == "update" && gretapcore.UpdateCommand(args[1]) != "") {
		return fail(CodeUsage, "use backpack gretap install, installed or update %s\n", gretapcore.Version)
	}
	ctx, cancel := context.WithTimeout(context.Background(), gretapcore.InstallTimeout)
	defer cancel()
	if err := gretapcore.InstallUpdate(ctx, gretapcore.Version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("Gretap %s installed from %s.\n", gretapcore.Version, gretapcore.Repository))
}
