package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/backpack/backpack/internal/manage"
)

const coresUsage = "Usage: sudo backpack cores update --all | <core>\nRun backpack commands to list core names.\n"

func CommandGuide() string {
	var guide strings.Builder
	guide.WriteString(`UPDATES

  sudo backpack -update              BackPack and web panel
  sudo backpack cores update --all   Installed cores, then BackPack

  Use a core name to install or update it to the latest stable release.
  Updated helpers are used the next time their tunnels start. A new BackPack
  build restarts its active tunnels.

`)
	for _, core := range manage.CoreUpdateCommands() {
		if core.ID != "backpack" {
			fmt.Fprintf(&guide, "  %-20s sudo backpack cores update %s\n", core.Name, core.ID)
		}
	}
	guide.WriteString(`
TUNNELS

  backpack tunnel list                       List tunnels
  backpack tunnel status <name>              Show tunnel status
  backpack check -c <file>                   Validate a configuration
  sudo backpack link apply '<setup link>'   Set up the peer
  sudo backpack link update '<edit link>'   Update the peer
  sudo backpack link remove '<remove link>' Remove the peer
  backpack version                           Show the installed version
`)
	return guide.String()
}

func runCoreUpdate(args []string) Result {
	if len(args) == 0 || len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		return ok(coresUsage)
	}
	if len(args) != 2 || args[0] != "update" {
		return fail(CodeUsage, "%s", coresUsage)
	}
	target := args[1]
	known := target == "--all"
	for _, core := range manage.CoreUpdateCommands() {
		known = known || target == core.ID
	}
	if !known {
		return fail(CodeUsage, "Unknown core %q. Run backpack commands.\n", target)
	}
	if !isRoot() {
		return fail(CodeFailed, "Run sudo backpack cores update %s.\n", target)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var output strings.Builder
	err := manage.UpdateCores(ctx, target, func(line string) {
		if Progress != nil {
			Progress(line + "\n")
		} else {
			fmt.Fprintln(&output, line)
		}
	})
	result := ok(output.String())
	if err != nil {
		result.Code = CodeFailed
		if ctx.Err() != nil {
			result.Code = 130
		}
		result.Err = err.Error() + "\n"
	}
	return result
}
