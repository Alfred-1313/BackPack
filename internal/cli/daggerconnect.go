package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/backpack/backpack/internal/daggerconnect"
)

func runDaggerConnect(args []string) Result {
	if len(args) == 1 && args[0] == "installed" {
		version, managed := daggerconnect.InstalledFreeVersion()
		if version == "" {
			return fail(CodeNotFound, "DaggerConnect Free is not installed\n")
		}
		source := "Supplied Free core"
		if managed {
			source = "Installed from Alfred-1313/DaggerConnect"
		}
		return ok(fmt.Sprintf("%s · %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the DaggerConnect command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if len(args) == 1 && args[0] == "access" {
		info, err := os.Stdin.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice != 0 {
			return fail(CodeUsage, "supply a fine-grained read-only GitHub token through stdin\n")
		}
		token, err := io.ReadAll(io.LimitReader(os.Stdin, 1025))
		if err != nil || len(token) > 1024 {
			return fail(CodeUsage, "could not read the GitHub token from stdin\n")
		}
		if err := daggerconnect.SaveReleaseAccess(ctx, token); err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		return ok("DaggerConnect GitHub access verified and saved on this server.\n")
	}

	var version string
	switch {
	case len(args) == 1 && args[0] == "install":
		if _, managed := daggerconnect.InstalledFreeVersion(); managed {
			return ok("DaggerConnect Free is already installed from Alfred-1313/DaggerConnect.\n")
		}
		release, err := daggerconnect.CheckUpdate(ctx)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		version = release.Latest
	case len(args) == 2 && args[0] == "update" && daggerconnect.UpdateCommand(args[1]) != "":
		version = args[1]
	default:
		return fail(CodeUsage, "use backpack daggerconnect install, installed, access or update <version>\n")
	}
	if err := daggerconnect.InstallUpdate(ctx, version); err != nil {
		return fail(CodeFailed, "%v\n", err)
	}
	return ok(fmt.Sprintf("DaggerConnect %s installed from Alfred-1313/DaggerConnect.\nFree tunnels use this release the next time they start.\n", version))
}
