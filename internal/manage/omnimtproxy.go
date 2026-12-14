package manage

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/backpack/backpack/internal/omni"
	"github.com/backpack/backpack/internal/tunnel/portmap"
)

// OmniMTProxyForward holds the private exit and only the TCP forwards on Iran.
type OmniMTProxyForward struct {
	Exit  string
	Ports []string
	Mode  string
}

func ReadOmniMTProxy(name string) (OmniMTProxyForward, error) {
	omniGREEditMu.Lock()
	defer omniGREEditMu.Unlock()
	forward, _, err := readOmniMTProxy(name)
	return forward, err
}

func readOmniMTProxy(name string) (OmniMTProxyForward, string, error) {
	_, fields, err := readOmniInstance(name)
	if err != nil {
		return OmniMTProxyForward{}, "", err
	}
	exit, err := netip.ParseAddr(fields["PEER_ADDR"])
	file := "pf.conf"
	switch fields["TYPE"] {
	case "hysteria", "reverse-mux":
		exit, err = netip.ParseAddr("127.0.0.1")
		if fields["TYPE"] == "reverse-mux" {
			file = "mux.conf"
		}
	default:
		if !omni.UsesNATForward(fields["TYPE"]) || !exit.IsPrivate() {
			return OmniMTProxyForward{}, "", errors.New("no private tunnel peer")
		}
	}
	if err != nil || !exit.Is4() || fields["ROLE"] != "client" {
		return OmniMTProxyForward{}, "", errors.New("this tunnel has no private TCP forward for MTProxy")
	}
	raw, err := os.ReadFile(filepath.Join(omniGREDirectory(name), file))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return OmniMTProxyForward{}, "", err
	}
	info := OmniMTProxyForward{Exit: exit.String(), Mode: fields["TYPE"]}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if file == "mux.conf" {
			public, destination, ok := strings.Cut(strings.TrimSpace(line), ":127.0.0.1:")
			if ok && validPort(public) && validPort(destination) {
				info.Ports = append(info.Ports, public+"="+destination)
			}
			continue
		}
		protocol, pub, dest, ok := parseOmniForward(line)
		if ok && protocol == "tcp" {
			info.Ports = append(info.Ports, pub+"="+dest)
		}
	}
	return info, string(raw), nil
}

func parseOmniForward(line string) (protocol, public, destination string, ok bool) {
	parts := strings.Split(strings.TrimSpace(line), ":")
	if (len(parts) != 2 && len(parts) != 3) || (parts[0] != "tcp" && parts[0] != "udp") || !validPort(parts[1]) {
		return "", "", "", false
	}
	public, destination = parts[1], parts[1]
	if len(parts) == 3 {
		destination = parts[2]
	}
	if !validPort(destination) {
		return "", "", "", false
	}
	pub, _ := strconv.Atoi(public)
	dest, _ := strconv.Atoi(destination)
	return parts[0], strconv.Itoa(pub), strconv.Itoa(dest), true
}

// ApplyOmniMTProxyForward persists a single TCP rule and keeps every other
// entry, including UDP on the same public port. A failed start restores pf.conf.
func ApplyOmniMTProxyForward(ctx context.Context, name, rule string, remove bool) error {
	omniGREEditMu.Lock()
	defer omniGREEditMu.Unlock()
	unlock, err := lockOmniInstances()
	if err != nil {
		return err
	}
	defer unlock()
	info, raw, err := readOmniMTProxy(name)
	if err != nil {
		return err
	}
	if info.Mode == "reverse-mux" {
		return errors.New("reverse mux requires a matching forward on both servers")
	}
	mappings, err := portmap.Expand([]string{rule}, info.Exit)
	if err != nil || len(mappings) != 1 || len(mappings[0].Targets) != 1 {
		return errors.New("invalid MTProxy forward")
	}
	listen, public, _ := net.SplitHostPort(mappings[0].Listen)
	exit, dest, _ := net.SplitHostPort(mappings[0].Targets[0])
	if listen != "" || exit != info.Exit {
		if remove {
			return nil
		}
		return errors.New("the tunnel's private address changed; reopen MTProxy")
	}
	var updated strings.Builder
	for line := range strings.SplitAfterSeq(raw, "\n") {
		protocol, pub, target, ok := parseOmniForward(line)
		if ok && protocol == "tcp" && pub == public {
			if !remove {
				return fmt.Errorf("TCP port %s already forwards on this tunnel", public)
			}
			if target == dest {
				continue
			}
		}
		updated.WriteString(line)
	}
	if !remove {
		if raw != "" && !strings.HasSuffix(raw, "\n") {
			updated.WriteByte('\n')
		}
		updated.WriteString("tcp:" + public + ":" + dest + "\n")
	}
	if updated.String() == raw {
		return nil
	}
	files := []omniGREFile{{filepath.Join(omniGREDirectory(name), "pf.conf"), []byte(updated.String())}}
	_, err = saveOmniGREFiles(ctx, name, files, nil, nil)
	return err
}
