package manage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/omni"
)

var omniGREEditMu sync.Mutex
var omniGRECommand = ctOmniRun
var omniGREConfigure = omni.SaveServiceOptions
var omniGREState = coreServiceState

func omniGREDirectory(name string) string {
	return filepath.Join(app.ConfigDir, "omnitunnel", "inst", name)
}

func ReadOmniGRE(name string) (RebuildInfo, error) {
	omniGREEditMu.Lock()
	defer omniGREEditMu.Unlock()
	return readOmniGRE(name)
}

func readOmniGRE(name string) (RebuildInfo, error) {
	body, values, err := readOmniInstance(name)
	if err != nil {
		return RebuildInfo{}, err
	}
	if values["TYPE"] != "gre" || values["ROLE"] != "client" {
		return RebuildInfo{}, errors.New("edit this GRE tunnel from its Iran end")
	}
	dir := omniGREDirectory(name)
	pf, err := os.ReadFile(filepath.Join(dir, "pf.conf"))
	if err != nil {
		return RebuildInfo{}, err
	}
	saved, _ := os.ReadFile(filepath.Join(dir, "panel-settings.json"))
	tune, _ := os.ReadFile(filepath.Join(app.ServiceDir, omni.ServiceName(name)+".d", "backpack-tuning.conf"))
	var state struct{ Preset string }
	_ = json.Unmarshal(saved, &state)
	options := omni.ReadSetupOptions(name)
	if options.Queue == 0 {
		options.Queue = 1000
	}
	mtu := options.MTU
	if mtu == 0 {
		mtu, _ = strconv.Atoi(values["MTU"])
	}
	info := RebuildInfo{Name: name, Direction: "direct", Transport: "omni-gre",
		Revision: helperEditRevision(body + "\x00" + string(pf) + "\x00" + string(tune) + "\x00" + string(saved)),
		Tuning:   savedSetupTuning("omni-gre", state.Preset, options.Queue, mtu)}
	seen := map[string]bool{}
	for line := range strings.SplitSeq(string(pf), "\n") {
		parts := strings.Split(line, ":")
		if len(parts) < 2 {
			continue
		}
		if parts[0] == "udp" {
			info.AcceptUDP = true
		}
		if parts[0] != "tcp" && parts[0] != "udp" {
			continue
		}
		port := parts[1]
		if len(parts) > 2 && parts[2] != "" && parts[2] != port {
			port += "=" + parts[2]
		}
		if !seen[port] {
			seen[port] = true
			info.Ports = append(info.Ports, port)
		}
	}
	info.OmniGRE = &RoutedPeerForm{Transport: "gre", Name: name, PeerAddr: values["PEER_IP"],
		GREKey: values["PORT"], LocalIP: values["TUN_ADDR"] + "/30", PeerIP: values["PEER_ADDR"],
		Ports: strings.Join(info.Ports, ", "), AcceptUDP: info.AcceptUDP, Tuning: *info.Tuning}
	return info, nil
}

func SaveOmniGRE(ctx context.Context, name, revision string, form RoutedPeerForm) (SetupLinkInfo, error) {
	omniGREEditMu.Lock()
	defer omniGREEditMu.Unlock()
	if !routedSetupName.MatchString(name) || form.Name != name || form.Transport != "gre" {
		return SetupLinkInfo{}, errors.New("edit the current OmniTunnel GRE transport")
	}
	lock, err := os.OpenFile(filepath.Join(app.ConfigDir, "omnitunnel", "inst", ".alloc.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return SetupLinkInfo{}, errors.New("OmniTunnel setup is busy; try again shortly")
	}
	before, err := readOmniGRE(name)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	if before.Revision != revision {
		return SetupLinkInfo{}, errors.New("this tunnel changed; reopen Edit and try again")
	}
	a, b, err := validateOmniGREPair(form.LocalIP, form.PeerIP)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	if !validPort(form.GREKey) {
		return SetupLinkInfo{}, errors.New("enter a GRE key from 1 to 65535")
	}
	if form.PeerAddr != "" && form.PeerAddr != before.OmniGRE.PeerAddr {
		return SetupLinkInfo{}, errors.New("use Move On to transfer this tunnel to another server")
	}
	forward, err := routedForwardPorts(form.Ports)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	conflicts := CheckForwardPorts(ForwardPortCheck{Ports: form.Ports, TCP: true, UDP: form.AcceptUDP,
		Previous: &ForwardPortCheck{Ports: before.OmniGRE.Ports, TCP: true, UDP: before.AcceptUDP}})
	if conflicts.Ports != "" {
		return SetupLinkInfo{}, errors.New(conflicts.Ports)
	}
	options, err := omniSetupOptions("gre", form.Tuning)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	if options.MTU == 0 {
		options.MTU = 1400
	}
	// Reject overlaps with a different interface before changing the running pair.
	entries, _ := filepath.Glob(filepath.Join(app.ConfigDir, "omnitunnel", "inst", "*", "instance.conf"))
	for _, file := range entries {
		otherName := filepath.Base(filepath.Dir(file))
		if otherName == name {
			continue
		}
		_, other, e := readOmniInstance(otherName)
		if e == nil && (other["TUN_ADDR"] == a || other["TUN_ADDR"] == b || other["PEER_ADDR"] == a || other["PEER_ADDR"] == b) {
			return SetupLinkInfo{}, errors.New("this private network belongs to another OmniTunnel")
		}
	}
	dir := omniGREDirectory(name)
	confPath := filepath.Join(dir, "instance.conf")
	pfPath := filepath.Join(dir, "pf.conf")
	settingsPath := filepath.Join(dir, "panel-settings.json")
	unit := omni.ServiceName(name)
	unitPath := filepath.Join(app.ServiceDir, unit)
	tunePath := filepath.Join(app.ServiceDir, unit+".d", "backpack-tuning.conf")
	paths := []string{confPath, pfPath, settingsPath, unitPath, tunePath}
	old := make(map[string][]byte)
	for _, file := range paths {
		data, e := os.ReadFile(file)
		if e == nil {
			old[file] = data
		} else if !errors.Is(e, os.ErrNotExist) {
			return SetupLinkInfo{}, e
		}
	}
	active, _ := omniGREState(unit)
	newStartAttempted := false
	restore := func(cause error) (SetupLinkInfo, error) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 65*time.Second)
		defer cancel()
		// Remove any new interface and forwards using the new configuration
		// before restoring the old addresses and port mappings.
		if newStartAttempted {
			_, e := omniGRECommand(cleanup, "", "stop", name)
			cause = errors.Join(cause, e)
		}
		for _, file := range paths {
			var e error
			if data, ok := old[file]; ok {
				e = app.WriteFileAtomic(file, data, 0600)
			} else {
				e = os.Remove(file)
				if errors.Is(e, os.ErrNotExist) {
					e = nil
				}
			}
			cause = errors.Join(cause, e)
		}
		_, e := Systemctl("daemon-reload")
		cause = errors.Join(cause, e)
		if active {
			_, e = omniGRECommand(cleanup, "", "start", name)
			cause = errors.Join(cause, e)
		}
		return SetupLinkInfo{}, cause
	}
	// Stop first so the manager removes the old GRE link and firewall rules.
	if active {
		if _, err = omniGRECommand(ctx, "", "stop", name); err != nil {
			return SetupLinkInfo{}, err
		}
	}
	updated := replaceOmniValues(string(old[confPath]), map[string]string{
		"TUN_ADDR": a, "PEER_ADDR": b, "PORT": form.GREKey, "MTU": strconv.Itoa(options.MTU)})
	if err = app.WriteFileAtomic(confPath, []byte(updated), 0600); err != nil {
		return restore(err)
	}
	var mappings strings.Builder
	for _, mapping := range forward {
		mappings.WriteString("tcp:" + mapping + "\n")
		if form.AcceptUDP {
			mappings.WriteString("udp:" + mapping + "\n")
		}
	}
	if err = app.WriteFileAtomic(pfPath, []byte(mappings.String()), 0600); err != nil {
		return restore(err)
	}
	settings, _ := json.Marshal(struct{ Preset string }{Preset: form.Tuning.Preset})
	if err = app.WriteFileAtomic(settingsPath, settings, 0600); err != nil {
		return restore(err)
	}
	if active {
		newStartAttempted = true
		if _, err = omniGRECommand(ctx, "", "start", name); err != nil {
			return restore(err)
		}
	}
	if err = omniGREConfigure(ctx, name, options, active); err != nil {
		return restore(err)
	}
	info, err := RoutedSetupLinkFor(name, "omni", "gre")
	if err != nil {
		return restore(err)
	}
	return info, nil
}
