package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/backpack/backpack/internal/waterwall"
)

func runWaterWall(args []string) Result {
	if len(args) == 1 && args[0] == "supported" {
		if waterwall.UpdatesSupported() {
			return ok("")
		}
		return fail(CodeFailed, "WaterWall requires Linux amd64\n")
	}
	if len(args) == 1 && args[0] == "installed" {
		version, managed := waterwall.InstalledVersionSource(true)
		if version == "" {
			version, managed = waterwall.InstalledVersionSource(false)
		}
		if version == "" {
			return fail(CodeNotFound, "WaterWall is not installed\n")
		}
		source := "Verified local core"
		if managed {
			source = "Installed from " + waterwall.Repository
		}
		return ok(fmt.Sprintf("%s - %s\n", version, source))
	}
	if !isRoot() {
		return fail(CodeFailed, "run the WaterWall install or update command with sudo\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if len(args) == 1 && args[0] == "install" {
		if err := waterwall.InstallLatest(ctx, func(string) {}); err != nil {
			return fail(CodeFailed, "could not install WaterWall: %v\n", err)
		}
		version, _ := waterwall.InstalledVersionSource(true)
		return ok(fmt.Sprintf("WaterWall %s installed from %s.\n", version, waterwall.Repository))
	}
	if len(args) != 2 || args[0] != "update" {
		return fail(CodeUsage, "use backpack waterwall install, installed or update '<update token>'\n")
	}
	tag, err := waterwall.UpdateTag(args[1])
	if err != nil {
		return fail(CodeUsage, "%v\n", err)
	}
	asset, err := waterwall.InstallUpdate(ctx, tag, false, func(string) {})
	if err != nil {
		return fail(CodeFailed, "could not install WaterWall %s: %v\n", tag, err)
	}
	return ok(fmt.Sprintf("WaterWall %s is ready on Kharej (%s).\nRunning tunnels use it the next time they start.\n", tag, asset))
}
