package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/udp2rawcore"
)

func runUDP2Raw(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if udp2rawcore.Supported() {
			return ok("")
		}
		return fail(CodeFailed, "udp2raw requires Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		v, err := udp2rawcore.InstalledVersion()
		if err != nil {
			return fail(CodeNotFound, "%v\n", err)
		}
		return ok(v + "\n")
	}
	if !isRoot() {
		return fail(CodeFailed, "run the udp2raw command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var err error
	switch {
	case len(args) == 1 && args[0] == "install":
		err = udp2rawcore.Ensure(ctx)
	case len(args) == 2 && args[0] == "update" && udp2rawcore.UpdateCommand(args[1]) != "":
		err = udp2rawcore.InstallUpdate(ctx, args[1])
	default:
		return fail(CodeUsage, "use backpack udp2raw install, installed or update <version>\n")
	}
	if err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	version, err := udp2rawcore.InstalledVersion()
	if err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("udp2raw %s installed from %s.\n", version, udp2rawcore.Repository))
}
