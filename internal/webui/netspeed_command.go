package webui

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const netSpeedTokenPrefix = "bp-netspeed://1."

// An older binary must reject a restore token rather than run its broad reset.
const netSpeedRestoreToken = "bp-netspeed://2.Agk"

var netSpeedActionNames = [...]string{"", "BBR kernel", "BBRplus kernel", "LotServer kernel", "BBR",
	"Modified BBR", "Aggressive BBR", "BBRplus", "LotServer", "Restore server defaults", "System tuning"}

// Maintenance commands are independent of the selected kernel. Older
// action tokens remain readable but are never generated for BBR setup.
func netSpeedMaintenanceCommand(choice string) string {
	switch choice {
	case "9":
		return "sudo backpack network netspeed apply '" + netSpeedRestoreToken + "'"
	case "10":
		token := netSpeedTokenPrefix + base64.RawURLEncoding.EncodeToString([]byte{1, 10})
		return "sudo backpack network netspeed apply '" + token + "'"
	}
	return ""
}

func parseNetSpeedToken(token string) (string, error) {
	if token == netSpeedRestoreToken {
		return "9", nil
	}
	body, ok := strings.CutPrefix(token, netSpeedTokenPrefix)
	if ok && len(body) == 3 {
		raw, err := base64.RawURLEncoding.Strict().DecodeString(body)
		if err == nil && len(raw) == 2 && raw[0] == 1 && raw[1] > 0 && int(raw[1]) < len(netSpeedActionNames) {
			return strconv.Itoa(int(raw[1])), nil
		}
	}
	return "", errors.New("invalid TCP acceleration token; copy the command from Overview")
}

func lockNetSpeed() (*os.File, error) {
	lock, err := os.OpenFile(filepath.Join(filepath.Dir(netSpeedStatePath), "netspeed.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open TCP acceleration lock: %w", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("TCP acceleration is already running on this server")
		}
		return nil, fmt.Errorf("lock TCP acceleration: %w", err)
	}
	return lock, nil
}

// NetSpeedCommand applies an Overview token against the receiving server's
// kernel. Installation and reboot decisions belong to that server's operator.
func NetSpeedCommand(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) == 1 && (args[0] == "enable" || args[0] == "disable") {
		if runtime.GOOS != "linux" || os.Geteuid() != 0 {
			return errors.New("TCP acceleration requires root on Linux")
		}
		lock, err := lockNetSpeedCLI()
		if err != nil {
			return err
		}
		defer lock.Close()
		choice := "4"
		if args[0] == "disable" {
			if !isBBR(netSpeedCongestion()) {
				fmt.Fprintln(out, "BBR is already off.")
				return nil
			}
			choice = disableBBR
		} else if err := prepareCurrentBBR(ctx); err != nil {
			return err
		}
		j := netSpeedRunner{choice: choice, transient: true}
		if err := j.applyTCPDefaults(ctx); err != nil {
			return err
		}
		fmt.Fprintln(out, "TCP acceleration ·", netSpeedCongestion())
		return nil
	}
	if len(args) == 1 && args[0] == "bbr3" {
		return installBBR3(ctx, in, out)
	}
	if len(args) != 2 || args[0] != "apply" {
		return errors.New("use backpack network netspeed apply '<token>'")
	}
	if strings.HasPrefix(args[1], bbrPeerPrefix) {
		p, err := parseBBRSelection(args[1])
		if err != nil {
			return err
		}
		return applyBBRPeer(ctx, p, in, out)
	}
	choice, err := parseNetSpeedToken(args[1])
	if err != nil {
		return err
	}
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return errors.New("TCP acceleration requires root on Linux")
	}
	lease, err := lockNetSpeedCLI()
	if err != nil {
		return err
	}
	defer lease.Close()

	n, _ := strconv.Atoi(choice)
	name := netSpeedActionNames[n]
	fmt.Fprintf(out, "TCP acceleration · %s\n", name)
	active, reason := netSpeedActionStatus(choice)
	if active {
		fmt.Fprintf(out, "%s is already active on this server.\n", name)
		return nil
	}
	if reason != "" {
		return errors.New(reason)
	}
	input := bufio.NewScanner(in)
	switch choice {
	case "9":
		content, _ := os.ReadFile(netSpeedTCPPath)
		restore := netSpeedRestorePreview(string(content), netSpeedKernel(), netSpeedTCPDefaults{netSpeedCongestion(), netSpeedQdisc()})
		fmt.Fprintf(out, "Restore TCP %s and queue %s on this server.\n", restore.Algorithm, restore.Queue)
		if !netSpeedTerminalYes(ctx, input, out, "Restore these settings?") {
			return ctx.Err()
		}
	case "10":
		if !netSpeedTerminalYes(ctx, input, out, "Apply these system settings?") {
			return ctx.Err()
		}
	}
	j := &netSpeedRunner{transient: true}
	state, err := j.runNetSpeedTerminal(ctx, choice, input, out)
	if err != nil {
		return err
	}
	if !canRebootNetSpeed(state) {
		return nil
	}
	if !netSpeedTerminalYes(ctx, input, out, "Reboot this server now? Active connections will pause.") {
		return ctx.Err()
	}
	if err := scheduleNetSpeedReboot(); err != nil {
		return fmt.Errorf("schedule the server reboot: %w", err)
	}
	fmt.Fprintln(out, "Server reboot scheduled in 5 seconds.")
	return nil
}

func netSpeedTerminalYes(ctx context.Context, input *bufio.Scanner, out io.Writer, question string) bool {
	fmt.Fprintf(out, "%s [y/N] ", question)
	answer := make(chan bool, 1)
	go func() {
		if !input.Scan() {
			answer <- false
			return
		}
		text := strings.TrimSpace(input.Text())
		answer <- strings.EqualFold(text, "y") || strings.EqualFold(text, "yes")
	}()
	select {
	case <-ctx.Done():
		return false
	case yes := <-answer:
		return yes && ctx.Err() == nil
	}
}

func (j *netSpeedRunner) runNetSpeedTerminal(ctx context.Context, choice string, input *bufio.Scanner, out io.Writer) (netSpeedState, error) {
	run := j.beginLocked(ctx, choice)
	done := make(chan struct{})
	go func() {
		defer close(done)
		j.run(run)
	}()
	if netSpeedNativeTCP(choice) {
		fmt.Fprintln(out, "Applying and saving TCP defaults...")
	} else {
		fmt.Fprintln(out, "Downloading verified Linux-NetSpeed script…")
	}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	installing := netSpeedNativeTCP(choice)
	for {
		select {
		case <-done:
			state := j.state
			if state.Phase == "failed" || state.Phase == "stopped" {
				state.Output = netSpeedDisplay(state.Output)
				for _, line := range netSpeedErrorDetails(state) {
					fmt.Fprintln(out, line)
				}
				return state, errors.New(state.Message)
			}
			fmt.Fprintln(out, state.Message)
			return state, nil
		case <-tick.C:
			j.mu.Lock()
			state := j.state
			j.mu.Unlock()
			if state.Phase == "running" && !installing {
				fmt.Fprintln(out, "Applying the selected action…")
				installing = true
			}
			if state.Prompt != "confirm" || run.Err() != nil {
				continue
			}
			prompt := strings.TrimSpace(netSpeedDisplay(state.Output))
			question := prompt[strings.LastIndexByte(prompt, '\n')+1:]
			answer := "n"
			if netSpeedTerminalYes(run, input, out, question) {
				answer = "y"
			}
			j.mu.Lock()
			if j.state.Prompt == "confirm" && j.pty != nil && run.Err() == nil {
				if _, err := io.WriteString(j.pty, answer+"\n"); err != nil {
					j.cancel()
				}
				j.state.Prompt = ""
			}
			j.mu.Unlock()
		}
	}
}
