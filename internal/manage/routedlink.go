package manage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/gostdirect"
	"github.com/backpack/backpack/internal/omni"
)

const routedLinkScheme = "backpack://r."

func readOmniInstance(name string) (string, map[string]string, error) {
	if !routedSetupName.MatchString(name) {
		return "", nil, errors.New("invalid OmniTunnel name")
	}
	body, err := os.ReadFile(filepath.Join(app.ConfigDir, "omnitunnel", "inst", name, "instance.conf"))
	if err != nil {
		return "", nil, err
	}
	if len(body) > 8192 {
		return "", nil, errors.New("invalid OmniTunnel configuration size")
	}
	return string(body), omniInstanceValues(string(body)), nil
}

func omniInstanceValues(body string) map[string]string {
	fields := make(map[string]string)
	for line := range strings.SplitSeq(body, "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			fields[key] = value
		}
	}
	return fields
}

func omniTokenFromInstance(name string, fields map[string]string) string {
	// The manager's token describes the Kharej side, with the private IPs swapped.
	kind := fields["TYPE"]
	mode := ""
	if kind == "reverse-mux" {
		mode = "reply"
	}
	values := []string{name, kind, fields["PEER_IP"], fields["LOCAL_IP"], fields["PORT"], fields["KEY"],
		fields["PEER_ADDR"], fields["TUN_ADDR"], orDefault(fields["SHAPE"], "none"),
		orDefault(fields["NCONN"], "16"), mode}
	if kind == "stripe" {
		values = append(values, orDefault(fields["LANES"], "1"))
	}
	return base64.StdEncoding.EncodeToString([]byte(strings.Join(values, "|")))
}

func decodeRoutedLink(raw string) (peerJoinResult, error) {
	var result peerJoinResult
	encoded := strings.TrimPrefix(raw, routedLinkScheme)
	if len(encoded) == len(raw) || len(encoded) > 64<<10 {
		return result, errors.New("invalid routed Setup link")
	}
	body, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || json.Unmarshal(body, &result) != nil || !routedSetupName.MatchString(result.Name) || result.Link != "" {
		return result, errors.New("invalid routed Setup link")
	}
	switch result.Driver {
	case "omni":
		fields, err := ctOmniTokenFields(result.Token)
		if err == nil && fields[0] == result.Name && fields[1] == result.Mode {
			return result, nil
		}
	case "gost":
		token, err := gostdirect.ReadTokenInfo(result.Token)
		if err == nil && token.Name == result.Name && token.Version == gostdirect.ModeVersion(result.Mode) {
			return result, nil
		}
	}
	return result, errors.New("invalid routed Setup link")
}

// RoutedSetupLinkFor repeats Setup from saved engine configuration, including
// an instance just restored from a backup and not yet registered with systemd.
func RoutedSetupLinkFor(name, driver, mode string) (SetupLinkInfo, error) {
	if !routedSetupName.MatchString(name) {
		return SetupLinkInfo{}, errors.New("invalid routed tunnel name")
	}
	result := peerJoinResult{Driver: driver, Mode: mode, Name: name}
	info := SetupLinkInfo{Name: name, For: "kharej", Kind: "direct", Where: "sudo backpack link apply"}
	switch driver {
	case "gost":
		raw, err := os.ReadFile(filepath.Join(app.ConfigDir, "gost-direct", name, "setup-token"))
		if err != nil {
			return info, err
		}
		result.Token = strings.TrimSpace(string(raw))
	case "omni":
		_, fields, err := readOmniInstance(name)
		if err != nil || fields["ROLE"] != "client" || fields["TYPE"] != mode {
			return info, errors.New("open Setup link on the Iran server for this OmniTunnel")
		}
		info.Host, info.GRE = fields["LOCAL_IP"], mode == "gre"
		result.Token = omniTokenFromInstance(name, fields)
		result.OmniOptions = omni.ReadSetupOptions(name)
		if mode == "hysteria" || mode == "reverse-mux" {
			raw, err := os.ReadFile(filepath.Join(app.ConfigDir, "omnitunnel", "inst", name, "setup-token"))
			if err != nil || json.Unmarshal(raw, &result) != nil || result.Name != name ||
				result.Driver != driver || result.Mode != mode {
				return info, errors.New("this tunnel's original Setup data is unavailable")
			}
		}
		if mode == "reverse-mux" {
			info.Kind = "reverse"
		}
	default:
		return info, errors.New("unknown routed tunnel engine")
	}
	body, err := json.Marshal(result)
	if err != nil {
		return info, err
	}
	info.Link = routedLinkScheme + base64.RawURLEncoding.EncodeToString(body)
	if _, err := decodeRoutedLink(info.Link); err != nil {
		return info, err
	}
	info.CanMoveKharej = true
	info.Apply = "sudo backpack link apply '" + info.Link + "'"
	info.Install = InstallCommand(info.Link)
	if driver == "gost" {
		info.Install = app.SourceInstallGostCommand(info.Link, gostdirect.ModeVersion(mode))
		info.MovePeerApply = movePeerCommand(info.Link, "", reverseMoveHost(""))
	} else if driver == "omni" {
		info.MovePeerApply = movePeerCommand(info.Link, info.Host, info.Host)
		info.PrepareMove = true
	}
	return info, nil
}

func applyRoutedLink(raw string, options LinkApplyOptions) (LinkApplied, error) {
	result, err := decodeRoutedLink(raw)
	if err != nil {
		return LinkApplied{}, err
	}
	var fields []string
	if result.Driver == "omni" && result.Mode == "gre" {
		fields, _ = ctOmniTokenFields(result.Token)
	}
	if options.MovePeer {
		if result.Driver == "gost" {
			return moveGostDirectPeer(result, options)
		}
		if result.Driver == "omni" {
			return moveOmniPeer(result, options)
		}
		return LinkApplied{}, errors.New("this routed transport does not support moving its peer")
	}
	if options.Host != "" || options.Name != "" {
		return LinkApplied{}, errors.New("use the routed Setup link with its saved name and addresses")
	}
	if fields != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
		defer cancel()
		if out, handled, err := applyOmniGREEdit(ctx, result, fields); handled {
			return out, err
		}
	}
	return applyPeerJoinResult(result, options)
}

func omniGREPeerChanges(old map[string]string, fields []string, addr string) (map[string]string, error) {
	return omniPeerChanges(old, "gre", fields, addr)
}

func omniPeerChanges(old map[string]string, mode string, fields []string, addr string) (map[string]string, error) {
	if old["TYPE"] != mode || old["ROLE"] != "server" || old["LOCAL_IP"] != fields[2] ||
		old["PORT"] != fields[4] || old["KEY"] != fields[5] {
		return nil, errors.New("the existing Kharej tunnel does not match this OmniTunnel key and endpoint")
	}
	if mode == "gre" && (old["TUN_ADDR"] != fields[6] || old["PEER_ADDR"] != fields[7]) {
		return nil, errors.New("the existing Kharej tunnel does not match this GRE key and address pair")
	}
	return map[string]string{"PEER_IP": addr}, nil
}

func moveOmniPeer(result peerJoinResult, options LinkApplyOptions) (LinkApplied, error) {
	fields, err := ctOmniTokenFields(result.Token)
	if err != nil {
		return LinkApplied{}, errors.New("invalid OmniTunnel transfer link")
	}
	addr, err := newPeerAddress(fields[3], options.Host)
	if err != nil || !addr.Is4() || addr.String() == fields[2] {
		return LinkApplied{}, errors.New("enter the new Iran server's IPv4 address")
	}
	name := orDefault(options.Name, result.Name)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	moved, err := updateOmniInstance(ctx, name, result.Mode, func(old map[string]string) (map[string]string, error) {
		return omniPeerChanges(old, result.Mode, fields, addr.String())
	}, result.Mode == "gre")
	if err != nil {
		return LinkApplied{}, err
	}
	kind := "direct"
	if result.Mode == "reverse-mux" {
		kind = "reverse"
	}
	label := "OmniTunnel " + strings.ToUpper(result.Mode)
	if result.Mode == "gre" {
		label = "GRE (IPv4)"
	}
	return LinkApplied{Name: name, Service: omni.ServiceName(name), Kind: kind, Transport: label,
		Peer: addr.String(), Active: true, External: true, Updated: moved, Moved: true}, nil
}

func moveGostDirectPeer(result peerJoinResult, options LinkApplyOptions) (LinkApplied, error) {
	addr, err := newPeerAddress("", options.Host)
	if err != nil || !addr.Is4() {
		return LinkApplied{}, errors.New("enter the new Iran server's IPv4 address with --host")
	}
	name := orDefault(options.Name, result.Name)
	if !routedSetupName.MatchString(name) {
		return LinkApplied{}, errors.New("invalid GOST tunnel name")
	}
	root := filepath.Join(app.ConfigDir, "gost-direct")
	status, err := gostdirect.ReadStatus(root, name)
	if err != nil || status.Role != "kharej" {
		return LinkApplied{}, fmt.Errorf("no existing Kharej GOST tunnel named %q found", name)
	}
	metaPath := filepath.Join(root, name, "panel-peer.json")
	metaBody, err := json.Marshal(struct {
		Peer string `json:"Peer"`
	}{Peer: addr.String()})
	if err != nil {
		return LinkApplied{}, err
	}
	if err := app.WriteFileAtomic(metaPath, metaBody, 0600); err != nil {
		return LinkApplied{}, err
	}
	unit := "bp-gost-direct-" + name + ".service"
	if err := RestartService(unit); err != nil {
		return LinkApplied{}, fmt.Errorf("could not restart %s: %w", unit, err)
	}
	return LinkApplied{Name: name, Service: unit, Kind: "direct", Transport: result.Mode,
		Peer: addr.String(), Active: IsActive(unit), External: true, Updated: true, Moved: true}, nil
}

func validRoutedIPv4(value string) bool {
	ip, err := netip.ParseAddr(value)
	return err == nil && ip.Is4() && ip.IsGlobalUnicast()
}

// PrepareOmniGREMove rebuilds the restored Iran end with a local address before
// returning the opt-in transfer command. The other end moves only on Kharej.
func PrepareOmniGREMove(ctx context.Context, name, host string) (SetupLinkInfo, error) {
	return PrepareOmniMove(ctx, name, "gre", host)
}

// PrepareOmniMove rebuilds any restored Iran OmniTunnel end with the new Iran
// IPv4 address before returning the Move On Iran command for Kharej.
func PrepareOmniMove(ctx context.Context, name, mode, host string) (SetupLinkInfo, error) {
	if !validRoutedIPv4(host) {
		return SetupLinkInfo{}, errors.New("enter this Iran server's IPv4 address")
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return SetupLinkInfo{}, err
	}
	local := false
	for _, addr := range addrs {
		if strings.SplitN(addr.String(), "/", 2)[0] == host {
			local = true
			break
		}
	}
	if !local {
		return SetupLinkInfo{}, errors.New("that address is not assigned to this server")
	}
	_, err = updateOmniInstance(ctx, name, mode, func(old map[string]string) (map[string]string, error) {
		if old["ROLE"] != "client" || old["PEER_IP"] == host {
			return nil, errors.New("choose the local IPv4 on the Iran side of this tunnel")
		}
		return map[string]string{"LOCAL_IP": host}, nil
	}, false)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	info, err := RoutedSetupLinkFor(name, "omni", mode)
	info.PrepareMove = false
	return info, err
}

func updateOmniGRE(ctx context.Context, name string, changes func(map[string]string) (map[string]string, error), verify bool) (bool, error) {
	return updateOmniInstance(ctx, name, "gre", changes, verify)
}

func updateOmniInstance(ctx context.Context, name, mode string, changes func(map[string]string) (map[string]string, error), verify bool) (bool, error) {
	maintenance, err := lockTunnelChange()
	if err != nil {
		return false, err
	}
	defer maintenance.Close()
	if !routedSetupName.MatchString(name) {
		return false, errors.New("invalid OmniTunnel name")
	}
	unlock, err := lockOmniInstances()
	if err != nil {
		return false, err
	}
	defer unlock()
	body, old, err := readOmniInstance(name)
	if err != nil {
		return false, err
	}
	if old["TYPE"] != mode {
		return false, fmt.Errorf("this instance is not a configured OmniTunnel %s pair", mode)
	}
	if mode == "gre" && (!validRoutedIPv4(old["TUN_ADDR"]) || !validRoutedIPv4(old["PEER_ADDR"])) {
		return false, errors.New("this instance is not a configured OmniTunnel GRE pair")
	}
	values, err := changes(old)
	if err != nil {
		return false, err
	}
	updated := replaceOmniValues(body, values)
	unit := omni.ServiceName(name)
	active, enabled := coreServiceState(unit)
	unitPath := filepath.Join(app.ServiceDir, unit)
	previousUnit, unitErr := os.ReadFile(unitPath)
	if unitErr != nil && !errors.Is(unitErr, os.ErrNotExist) {
		return false, unitErr
	}
	path := filepath.Join(omniGREDirectory(name), "instance.conf")
	if updated != body {
		if err := app.WriteFileAtomic(path, []byte(updated), 0600); err != nil {
			return false, err
		}
	}
	if updated != body || !active {
		_, err = ctOmniRun(ctx, "", "start", name)
	}
	if err == nil && verify {
		probe, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		if _, devErr := net.InterfaceByName(old["DEV"]); devErr != nil {
			err = errors.New("the GRE interface did not come up")
		} else if pingErr := exec.CommandContext(probe, "ping", "-n", "-I", old["DEV"], "-c", "3", "-W", "2", old["PEER_ADDR"]).Run(); pingErr != nil {
			err = errors.New("the new Iran server did not answer through GRE")
		}
	}
	if err == nil {
		return updated != body, nil
	}
	if updated == body && active {
		return false, err
	}
	if rollbackErr := app.WriteFileAtomic(path, []byte(body), 0600); rollbackErr != nil {
		return false, errors.Join(err, rollbackErr)
	}
	if active {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, rollbackErr := ctOmniRun(cleanup, "", "start", name)
		return false, errors.Join(err, rollbackErr)
	}
	var stopErr error
	if enabled {
		stopErr = StopService(unit)
	} else {
		_, stopErr = Systemctl("disable", "--now", unit)
	}
	if unitErr == nil {
		unitErr = app.WriteFileAtomic(unitPath, previousUnit, 0644)
	} else {
		unitErr = os.Remove(unitPath)
		if errors.Is(unitErr, os.ErrNotExist) {
			unitErr = nil
		}
	}
	_, reloadErr := Systemctl("daemon-reload")
	return false, errors.Join(err, stopErr, unitErr, reloadErr)
}

func coreServiceState(unit string) (active, enabled bool) {
	state, _ := Systemctl("is-active", unit)
	boot, _ := Systemctl("is-enabled", unit)
	return state == "active", boot == "enabled"
}

func replaceOmniValues(body string, values map[string]string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		key, _, _ := strings.Cut(line, "=")
		if value, ok := values[key]; ok {
			lines[i] = key + "=" + value
		}
	}
	return strings.Join(lines, "\n")
}

func validateOmniGREPair(local, peer string) (string, string, error) {
	prefix, prefixErr := netip.ParsePrefix(local)
	pip, peerErr := netip.ParseAddr(peer)
	if prefixErr != nil || peerErr != nil || prefix.Bits() != 30 || !prefix.Addr().Is4() ||
		!prefix.Addr().IsPrivate() || !prefix.Contains(pip) || pip == prefix.Addr() {
		return "", "", errors.New("enter two distinct private IPv4 addresses in the same /30")
	}
	for _, addr := range []netip.Addr{prefix.Addr(), pip} {
		if last := addr.As4()[3] % 4; last == 0 || last == 3 {
			return "", "", errors.New("use the two host addresses of the /30")
		}
	}
	return prefix.Addr().String(), pip.String(), nil
}

func configureOmniGREPair(ctx context.Context, name, local, peer string, token []string) (string, error) {
	a, b, err := validateOmniGREPair(local, peer)
	if err != nil {
		return "", err
	}
	_, err = updateOmniGRE(ctx, name, func(old map[string]string) (map[string]string, error) {
		entries, _ := filepath.Glob(filepath.Join(app.ConfigDir, "omnitunnel", "inst", "*", "instance.conf"))
		for _, path := range entries {
			otherName := filepath.Base(filepath.Dir(path))
			if otherName == name {
				continue
			}
			_, other, err := readOmniInstance(otherName)
			if err == nil && (other["TUN_ADDR"] == a || other["TUN_ADDR"] == b || other["PEER_ADDR"] == a || other["PEER_ADDR"] == b) {
				return nil, fmt.Errorf("this private network is already used by %s", otherName)
			}
		}
		return map[string]string{"TUN_ADDR": a, "PEER_ADDR": b}, nil
	}, false)
	if err != nil {
		return "", err
	}
	token[6], token[7] = b, a
	return base64.StdEncoding.EncodeToString([]byte(strings.Join(token, "|"))), nil
}
