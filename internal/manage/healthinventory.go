package manage

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/tui"
)

func printHealthInventory(checks []Check) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	section := func(title string) *tabwriter.Writer {
		fmt.Printf("\n  %s%s%s\n\n", tui.Bold+tui.White, title, tui.Reset)
		return tabwriter.NewWriter(os.Stdout, 0, 4, 3, ' ', 0)
	}

	w := section("Tunnel engines")
	fmt.Fprintln(w, "  CORE\tVERSION\tINSTALLED")
	for _, engine := range EngineChecks(ctx) {
		installed := "Yes"
		if engine.Level == "fail" {
			installed = "No"
		}
		fmt.Fprintf(w, "  %s\t%s\t%s\n", engine.Name, core.OrDefault(engine.Version, "—"), installed)
	}
	w.Flush()

	w = section("Running engines")
	fmt.Fprintln(w, "  PID\tEXECUTABLE")
	processes, _ := os.ReadDir("/proc")
	found := false
	for _, entry := range processes {
		if _, err := strconv.Atoi(entry.Name()); err != nil || entry.Name() == strconv.Itoa(os.Getpid()) {
			continue
		}
		path, err := os.Readlink(filepath.Join("/proc", entry.Name(), "exe"))
		if err != nil || !healthEngineProcess(path) {
			continue
		}
		fmt.Fprintf(w, "  %s\t%s\n", entry.Name(), ctTerminalClean(path))
		found = true
	}
	if !found {
		fmt.Fprintln(w, "  —\tNo running tunnel engines detected")
	}
	w.Flush()

	w = section("Tunnels")
	fmt.Fprintln(w, "  NAME\tPROTOCOL\tSERVICE\tPEER\tINTERFACE\tENDPOINT\tFORWARDED PORTS")
	listed := make(map[string]bool)
	for _, tunnel := range core.List() {
		listed[tunnel.Service] = true
		state, iface, service := "Unknown", "—", "Stopped"
		if core.IsActive(tunnel.Service) {
			service = "Running"
		}
		for _, check := range checks {
			if check.Group != "Tunnel: "+tunnel.Name {
				continue
			}
			if check.Name == "State" {
				if strings.HasPrefix(check.Detail, "online") {
					state = "Online"
				} else if check.Level == CheckFail {
					state = "Offline"
				}
			}
			if check.Name == "Interface" {
				if fields := strings.Fields(check.Detail); len(fields) > 0 {
					iface = fields[0]
				}
			}
		}
		fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t%s\t%s\t%s\n", ctTerminalClean(tunnel.Name), ctTerminalClean(tunnel.Transport),
			service, state, ctTerminalClean(iface), ctTerminalClean(tunnel.Addr), ctTerminalClean(strings.Join(tunnel.Ports, ", ")))
	}
	// A running unit can outlive its config file. Keep it visible so the
	// inventory includes tunnels which can no longer be loaded from disk.
	units := exec.CommandContext(ctx, "systemctl", "list-units", "--type=service", "--state=running",
		"--plain", "--no-legend", "--no-pager", "backpack-*.service")
	if output, err := units.Output(); err == nil {
		for _, line := range strings.Split(string(output), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 5 || listed[fields[0]] || !strings.Contains(line, "Backpack Tunnel (") {
				continue
			}
			name := strings.TrimSuffix(strings.TrimPrefix(fields[0], "backpack-"), ".service")
			fmt.Fprintf(w, "  %s\tConfig unavailable\tRunning\tUnknown\t—\t—\t—\n", ctTerminalClean(name))
		}
	}
	w.Flush()

	w = section("Network interfaces")
	fmt.Fprintln(w, "  INTERFACE\tSTATUS\tMTU\tADDRESSES")
	interfaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range interfaces {
			state := "Down"
			if iface.Flags&net.FlagUp != 0 {
				state = "Up"
			}
			addrs, _ := iface.Addrs()
			addresses := make([]string, 0, len(addrs))
			for _, addr := range addrs {
				addresses = append(addresses, addr.String())
			}
			fmt.Fprintf(w, "  %s\t%s\t%d\t%s\n", iface.Name, state, iface.MTU, strings.Join(addresses, ", "))
		}
	} else {
		fmt.Fprintln(w, "  Unable to read network interfaces")
	}
	w.Flush()

	w = section("Listening ports")
	fmt.Fprintln(w, "  PROTOCOL\tLOCAL ADDRESS\tPROCESS")
	cmd := exec.CommandContext(ctx, "ss", "-H", "-lntup")
	output, err := cmd.Output()
	if err == nil {
		for _, line := range strings.Split(string(output), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 6 {
				continue
			}
			fmt.Fprintf(w, "  %s\t%s\t%s\n", fields[0], fields[4], ctTerminalClean(strings.Join(fields[6:], " ")))
		}
	} else {
		fmt.Fprintln(w, "  Unable to read sockets. Install iproute2 and run Health Check as root.")
	}
	w.Flush()
}

func healthEngineProcess(path string) bool {
	name := strings.TrimSuffix(filepath.Base(path), " (deleted)")
	switch strings.ToLower(name) {
	case "backpack", "backhaul", "backhaul_premium", "waterwall", "daggerconnect", "daggerlauncher",
		"pengutunnel", "paqet", "pahlavi", "udp_padder2", "udp_depadder2", "omnitun", "omnistripe",
		"omniackless", "hysteria", "chisel", "easytier-core", "tincd", "gost", "xray", "sing-box", "naive":
		return true
	default:
		return false
	}
}
