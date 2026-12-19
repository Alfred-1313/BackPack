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

const coresUsage = `Usage:
  sudo backpack cores download --all | <core>
  sudo backpack cores update --all | <core>

Download installs missing helpers. Update checks for a newer release.
Run backpack commands to list core names.
`

func CommandGuide() string {
	var guide strings.Builder
	guide.WriteString(`BACKPACK UPDATE

  sudo backpack -update                  Update BackPack and the web panel
  backpack version                       Show the installed BackPack version

CORE DOWNLOADS AND UPDATES

  sudo backpack cores download --all     Download and install missing cores
  sudo backpack cores download <core>    Download and install one missing core
  sudo backpack cores update --all       Update installed cores, then BackPack
  sudo backpack cores update <core>      Install or update one core

  Run these commands on the server you want to maintain.
  Updated helpers are used the next time their tunnels start. A new BackPack
  build restarts its active tunnels.

  Download a missing core                     Update a core

`)
	for _, core := range manage.CoreUpdateCommands() {
		if core.ID != "backpack" {
			download := "sudo backpack cores download " + core.ID
			fmt.Fprintf(&guide, "  %-43s  sudo backpack cores update %s\n", download, core.ID)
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
`)
	return guide.String()
}

func runCores(args []string) Result {
	if len(args) == 0 || len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		return ok(coresUsage)
	}
	if len(args) != 2 || (args[0] != "update" && args[0] != "download") {
		return fail(CodeUsage, "%s", coresUsage)
	}
	action, target := args[0], args[1]
	if action == "download" && target == "backpack" {
		return fail(CodeUsage, "BackPack is already installed. Run sudo backpack -update.\n")
	}
	known := target == "--all"
	for _, core := range manage.CoreUpdateCommands() {
		known = known || target == core.ID
	}
	if !known {
		return fail(CodeUsage, "Unknown core %q. Run backpack commands.\n", target)
	}
	if !isRoot() {
		return fail(CodeFailed, "Run sudo backpack cores %s %s.\n", action, target)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var output strings.Builder
	log := func(line string) {
		if Progress != nil {
			Progress(line + "\n")
		} else {
			fmt.Fprintln(&output, line)
		}
	}
	var err error
	if action == "download" {
		err = runCoreDownload(ctx, target, log, manage.DownloadCores)
	} else {
		err = manage.UpdateCores(ctx, target, log)
	}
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

func runCoreDownload(ctx context.Context, target string, log func(string),
	download func(context.Context, string, func(manage.CoreDownloadBatch), func(string)) (manage.CoreDownloadBatch, error)) error {
	states := make(map[string]string)
	batch, err := download(ctx, target, func(batch manage.CoreDownloadBatch) {
		for i, item := range batch.Items {
			if states[item.ID] == item.State {
				continue
			}
			states[item.ID] = item.State
			var status string
			switch item.State {
			case "installing":
				status = "Downloading"
			case "installed":
				status = "Installed"
			case "present":
				status = "Already installed"
			case "failed":
				status = "Failed"
			case "stopped":
				status = "Stopped"
			default:
				continue
			}
			log(fmt.Sprintf("[%d/%d] %s  %s", i+1, len(batch.Items), item.Name, status))
		}
	}, log)
	if err == nil && len(batch.Items) == 0 {
		if target == "--all" {
			log("All supported cores are already installed.")
		} else {
			log(target + " is already installed.")
		}
	}
	return err
}
