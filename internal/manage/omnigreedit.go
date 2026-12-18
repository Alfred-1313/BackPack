package manage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return RebuildInfo{}, err
	}
	saved, savedErr := os.ReadFile(filepath.Join(dir, "panel-settings.json"))
	if savedErr != nil && !errors.Is(savedErr, os.ErrNotExist) {
		return RebuildInfo{}, savedErr
	}
	tune, _ := os.ReadFile(filepath.Join(app.ServiceDir, omni.ServiceName(name)+".d", "backpack-tuning.conf"))
	var state struct{ Preset string }
	if len(saved) != 0 {
		if err := json.Unmarshal(saved, &state); err != nil {
			return RebuildInfo{}, fmt.Errorf("invalid saved OmniTunnel settings: %w", err)
		}
	}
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
	// The editor has one row per public port. When TCP and UDP have
	// different destinations, show the TCP mapping and retain the actual file
	// if the operator only edits other settings.
	byPort := make(map[string]int)
	tcp := make(map[string]bool)
	for line := range strings.SplitSeq(string(pf), "\n") {
		protocol, public, dest, ok := parseOmniForward(line)
		if !ok {
			continue
		}
		info.AcceptUDP = info.AcceptUDP || protocol == "udp"
		port := public
		if dest != public {
			port += "=" + dest
		}
		if i, exists := byPort[public]; exists {
			if protocol == "tcp" && !tcp[public] {
				info.Ports[i] = port
			}
		} else {
			byPort[public] = len(info.Ports)
			info.Ports = append(info.Ports, port)
		}
		tcp[public] = tcp[public] || protocol == "tcp"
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
	unlock, err := lockOmniInstances()
	if err != nil {
		return SetupLinkInfo{}, err
	}
	defer unlock()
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
		return SetupLinkInfo{}, errors.New("the existing Kharej address cannot be changed in this edit")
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
		options.MTU = omni.GREDefaultMTU
	}
	if err := checkOmniGREPair(name, a, b); err != nil {
		return SetupLinkInfo{}, err
	}
	dir := omniGREDirectory(name)
	conf, _, err := readOmniInstance(name)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	key, _ := strconv.Atoi(form.GREKey)
	updated := replaceOmniValues(conf, map[string]string{
		"TUN_ADDR": a, "PEER_ADDR": b, "PORT": strconv.Itoa(key), "MTU": strconv.Itoa(options.MTU)})
	settings, _ := json.Marshal(struct{ Preset string }{Preset: form.Tuning.Preset})
	files := []omniGREFile{
		{filepath.Join(dir, "instance.conf"), []byte(updated)},
		{filepath.Join(dir, "panel-settings.json"), settings},
	}
	if strings.Join(parsePorts(form.Ports), ", ") != before.OmniGRE.Ports || form.AcceptUDP != before.AcceptUDP {
		var mappings strings.Builder
		for _, mapping := range forward {
			mappings.WriteString("tcp:" + mapping + "\n")
			if form.AcceptUDP {
				mappings.WriteString("udp:" + mapping + "\n")
			}
		}
		files = append(files, omniGREFile{filepath.Join(dir, "pf.conf"), []byte(mappings.String())})
	}
	var info SetupLinkInfo
	_, err = saveOmniGREFiles(ctx, name, files, &options, func() error {
		var err error
		info, err = RoutedSetupLinkFor(name, "omni", "gre")
		return err
	})
	return info, err
}

func lockOmniInstances() (func(), error) {
	lock, err := os.OpenFile(filepath.Join(app.ConfigDir, "omnitunnel", "inst", ".alloc.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, errors.New("OmniTunnel setup is busy; try again shortly")
	}
	return func() { lock.Close() }, nil
}

func checkOmniGREPair(name, a, b string) error {
	entries, _ := filepath.Glob(filepath.Join(app.ConfigDir, "omnitunnel", "inst", "*", "instance.conf"))
	for _, file := range entries {
		other := filepath.Base(filepath.Dir(file))
		if other == name {
			continue
		}
		_, values, err := readOmniInstance(other)
		if err == nil && (values["TUN_ADDR"] == a || values["TUN_ADDR"] == b || values["PEER_ADDR"] == a || values["PEER_ADDR"] == b) {
			return fmt.Errorf("this private network is already used by %s", other)
		}
	}
	return nil
}

type omniGREFile struct {
	path string
	data []byte
}

// saveOmniGREFiles runs under the instance allocation lock on either end.
// Validate the result while the old files can still be restored.
func saveOmniGREFiles(ctx context.Context, name string, files []omniGREFile, options *omni.SetupOptions, validate func() error) (bool, error) {
	maintenance, err := lockTunnelChange()
	if err != nil {
		return false, err
	}
	defer maintenance.Close()
	unit := omni.ServiceName(name)
	unitPath := filepath.Join(app.ServiceDir, unit)
	tunePath := filepath.Join(app.ServiceDir, unit+".d", "backpack-tuning.conf")
	paths := make([]string, 0, len(files)+2)
	for _, file := range files {
		paths = append(paths, file.path)
	}
	paths = append(paths, unitPath, tunePath)
	old := make(map[string][]byte)
	for _, file := range paths {
		data, e := os.ReadFile(file)
		if e == nil {
			old[file] = data
		} else if !errors.Is(e, os.ErrNotExist) {
			return false, e
		}
	}
	active, _ := omniGREState(unit)
	newStartAttempted := false
	restore := func(cause error) (bool, error) {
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
				mode := os.FileMode(0600)
				if file == unitPath || file == tunePath {
					mode = 0644
				}
				e = app.WriteFileAtomic(file, data, mode)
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
		return false, cause
	}
	// Stop first so the manager removes the old GRE link and firewall rules.
	if active {
		if _, err := omniGRECommand(ctx, "", "stop", name); err != nil {
			return false, err
		}
	}
	for _, file := range files {
		if err := app.WriteFileAtomic(file.path, file.data, 0600); err != nil {
			return restore(err)
		}
	}
	if active {
		newStartAttempted = true
		if _, err := omniGRECommand(ctx, "", "start", name); err != nil {
			return restore(err)
		}
	}
	if options != nil {
		if err := omniGREConfigure(ctx, name, *options, active); err != nil {
			return restore(err)
		}
	}
	if validate != nil {
		if err := validate(); err != nil {
			return restore(err)
		}
	}
	return active, nil
}

// applyOmniGREEdit updates an existing Kharej instance only for its current
// public endpoints and engine secret. Moving Iran stays an explicit operation.
func applyOmniGREEdit(ctx context.Context, result peerJoinResult, fields []string) (LinkApplied, bool, error) {
	name := result.Name
	if _, err := os.Stat(filepath.Join(omniGREDirectory(name), "instance.conf")); errors.Is(err, os.ErrNotExist) {
		return LinkApplied{}, false, nil
	} else if err != nil {
		return LinkApplied{}, true, err
	}
	unlock, err := lockOmniInstances()
	if err != nil {
		return LinkApplied{}, true, err
	}
	defer unlock()
	body, old, err := readOmniInstance(name)
	if err != nil {
		return LinkApplied{}, true, err
	}
	if old["TYPE"] != "gre" || old["ROLE"] != "server" || old["LOCAL_IP"] != fields[2] || old["KEY"] != fields[5] {
		return LinkApplied{}, true, errors.New("a different tunnel already uses this name on Kharej")
	}
	if old["PEER_IP"] != fields[3] {
		return LinkApplied{}, true, errors.New("an existing GRE tunnel points to another Iran address; use Move On in the panel")
	}
	options := result.OmniOptions
	if old["PORT"] == fields[4] && old["TUN_ADDR"] == fields[6] && old["PEER_ADDR"] == fields[7] &&
		(options.MTU == 0 || old["MTU"] == strconv.Itoa(options.MTU)) &&
		(options == (omni.SetupOptions{}) || options == omni.ReadSetupOptions(name)) {
		// The original join handles unchanged links, including starting a
		// previously stopped service when explicitly applying its Setup link.
		return LinkApplied{}, false, nil
	}
	a, b, err := validateOmniGREPair(fields[6]+"/30", fields[7])
	if err != nil {
		return LinkApplied{}, true, err
	}
	if !validPort(fields[4]) || options.MTU != 0 && (options.MTU < 576 || options.MTU > omni.GREMaxMTU) ||
		options.Queue < 0 || options.Queue > 16384 || options.RestartSeconds != 0 || options.Connections != 0 || options.BandwidthMbps != 0 {
		return LinkApplied{}, true, errors.New("invalid GRE key or interface settings in the Setup link")
	}
	if err := checkOmniGREPair(name, a, b); err != nil {
		return LinkApplied{}, true, err
	}
	values := map[string]string{"TUN_ADDR": a, "PEER_ADDR": b, "PORT": fields[4]}
	if options.MTU != 0 {
		values["MTU"] = strconv.Itoa(options.MTU)
	}
	files := []omniGREFile{{filepath.Join(omniGREDirectory(name), "instance.conf"), []byte(replaceOmniValues(body, values))}}
	active, err := saveOmniGREFiles(ctx, name, files, &options, nil)
	if err != nil {
		return LinkApplied{}, true, err
	}
	return LinkApplied{Name: name, Service: omni.ServiceName(name), Kind: "direct", Transport: omni.Label("gre"),
		Peer: fields[3], Active: active, External: true, Updated: true, AwaitPeer: routedPeerProbe(a, b)}, true, nil
}
