package menu

import (
	"fmt"
	"net"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/sysstat"
	"github.com/backpack/backpack/internal/tui"
	"github.com/backpack/backpack/internal/webui"
)

func liveTunnelTelemetry(title string, showMetrics bool) {
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	defer signal.Stop(interrupt)
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()

	for {
		rows := webui.LocalTunnelReadings()
		tui.Clear()
		tui.Title(title)
		if len(rows) == 0 {
			tui.Warn("No Tunnels Yet.")
			tui.PressEnter()
			return
		}
		fmt.Printf("  Updated %s  ?  Ctrl+C to return\n\n", time.Now().Format("15:04:05"))
		for _, row := range rows {
			peerPing := -1
			if showMetrics && row.Ping < 0 {
				peerPing = webui.TerminalPeerPing(row)
			}
			fmt.Print(terminalTunnel(row, showMetrics, peerPing))
		}
		select {
		case <-interrupt:
			fmt.Println()
			return
		case <-tick.C:
		}
	}
}

func terminalTunnel(row webui.TunnelInfo, showMetrics bool, peerPing int) string {
	var out strings.Builder
	carrier := row.Carrier
	if carrier == "" {
		carrier = row.Transport
	}
	if row.Direction != "" {
		carrier = row.Direction + " / " + carrier
	}
	fmt.Fprintf(&out, "  %s  ?  %s / %s  ?  %s\n", row.Name, row.Role, carrier, row.State)
	peer := row.PeerIP
	if peer == "" {
		peer = row.Addr
	} else if row.TunnelPort != "" {
		peer = net.JoinHostPort(peer, row.TunnelPort)
	}
	if peer != "" {
		fmt.Fprintf(&out, "    Endpoint    %s\n", peer)
	}
	if row.Interface != "" {
		fmt.Fprintf(&out, "    Interface   %s\n", row.Interface)
	}
	if row.Ports != "" {
		fmt.Fprintf(&out, "    Ports       %s\n", row.Ports)
	}
	switch {
	case row.Ping >= 0:
		fmt.Fprintf(&out, "    Latency     %d ms\n", row.Ping)
	case showMetrics:
		fmt.Fprintln(&out, "    Latency     No reading")
	}
	if row.Ping < 0 && peerPing >= 0 {
		fmt.Fprintf(&out, "    Public peer %d ms (ICMP)\n", peerPing)
	}
	if row.HasInterfaceTraffic || row.BytesTotal != "" {
		fmt.Fprintf(&out, "    Traffic     ? %s   ? %s\n", sysstat.HumanBytes(row.InBytes), sysstat.HumanBytes(row.OutBytes))
	} else if showMetrics {
		fmt.Fprintln(&out, "    Traffic     No counters available")
	}
	if showMetrics {
		if row.Uptime != "" {
			fmt.Fprintf(&out, "    Uptime      %s\n", row.Uptime)
		}
		if len(row.Rates) == 0 {
			if row.HasInterfaceTraffic || row.BytesTotal != "" {
				fmt.Fprintln(&out, "    Rate        Waiting for samples")
			}
		} else {
			fmt.Fprintf(&out, "    Receive     %s\n    Transmit    %s\n", terminalRate(row.Rates, false), terminalRate(row.Rates, true))
		}
		if k := row.KCP; k != nil {
			fmt.Fprintf(&out, "    KCP         %d packets in / %d out ? %.2f%% needed repair\n", k.PacketsIn, k.PacketsOut, k.LossPercent())
			fmt.Fprintf(&out, "    Repair      %d resent ? %d lost ? %d duplicated\n", k.Retransmitted, k.Lost, k.Duplicated)
			fmt.Fprintf(&out, "    FEC         %d rebuilt ? %d damaged groups\n", k.FECRecovered, k.FECErrors)
		}
	}
	for _, detail := range []string{row.Unrunnable, row.StateDetail, row.ServiceDown} {
		if detail != "" {
			fmt.Fprintf(&out, "    %s\n", detail)
		}
	}
	out.WriteByte('\n')
	return out.String()
}

func terminalRoutedOptions() []manage.AdditionalTunnel {
	var options []manage.AdditionalTunnel
	for _, row := range webui.TerminalRoutedTunnels() {
		options = append(options, manage.AdditionalTunnel{
			Option: tui.Option{Title: row.Name, Desc: row.Role + " / " + row.Carrier},
			Open:   func() { terminalRoutedMenu(row) },
		})
	}
	return options
}

func terminalRoutedMenu(row webui.TunnelInfo) {
	options := []tui.Option{{Title: "Start"}, {Title: "Stop"}, {Title: "Restart"}, {Title: "Live Log", Desc: "Ctrl+C to return"}}
	actions := []string{"start", "stop", "restart", "logs"}
	for {
		tui.Clear()
		tui.Title("Tunnel: " + row.Name)
		idx := tui.ChooseOpt("Action", options)
		if idx < 0 {
			return
		}
		if err := webui.TerminalRoutedAction(row.RoutedID, actions[idx]); err != nil {
			tui.Error(err.Error())
		} else if actions[idx] != "logs" {
			tui.Success("Done.")
		} else {
			continue
		}
		tui.PressEnter()
	}
}

func terminalRate(points []webui.RatePoint, send bool) string {
	const width = 24
	if len(points) > width {
		points = points[len(points)-width:]
	}
	value := func(p webui.RatePoint) float64 {
		if send {
			return p.Out
		}
		return p.In
	}
	var peak float64
	for _, p := range points {
		peak = max(peak, value(p))
	}
	var graph strings.Builder
	bars := []rune("????????")
	for _, p := range points {
		level := 0
		if peak > 0 {
			level = int(value(p) / peak * float64(len(bars)-1))
		}
		graph.WriteRune(bars[level])
	}
	return fmt.Sprintf("%s  %s/s", graph.String(), sysstat.HumanBytes(uint64(value(points[len(points)-1]))))
}
