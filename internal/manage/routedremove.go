package manage

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/omni"
)

var temporaryRoutedName = regexp.MustCompile(`^bpct[a-f0-9]{12}$`)

func validRoutedRemovalName(name string) bool {
	return routedSetupName.MatchString(name) && !temporaryRoutedName.MatchString(name)
}

func routedRemovalDir(driver string) string {
	switch driver {
	case "omni":
		return filepath.Join(app.ConfigDir, "omnitunnel", "inst")
	case "gost":
		return filepath.Join(app.ConfigDir, "gost-direct")
	default:
		return ""
	}
}

// DeleteRoutedTunnel removes this end and returns a removal link when the
// saved Iran configuration identifies a Kharej end.
func DeleteRoutedTunnel(ctx context.Context, driver, name string, alsoFar bool) (string, error) {
	if !validRoutedRemovalName(name) || routedRemovalDir(driver) == "" {
		return "", errors.New("invalid routed tunnel")
	}
	unlock, err := lockRoutedRemoval(driver)
	if err != nil {
		return "", err
	}
	defer unlock()
	var link string
	if alsoFar {
		id, side := routedRemovalIdentity(driver, name)
		if id == "" || side != "iran" {
			return "", fmt.Errorf("could not identify the Kharej end of %q. Choose local-only removal to remove just this end", name)
		}
		link, err = encodeRemovalLink(removalLink{Name: name, ID: id, Driver: driver})
		if err != nil {
			return "", err
		}
	}
	if err := deleteRoutedTunnel(ctx, driver, name); err != nil {
		return "", err
	}
	return link, nil
}

func removeRoutedLinkedPeer(link removalLink, name string) (string, error) {
	if name != "" && !validRoutedRemovalName(name) {
		return "", errors.New("invalid Kharej tunnel name")
	}
	unlock, err := lockRoutedRemoval(link.Driver)
	if err != nil {
		return "", err
	}
	defer unlock()
	match, err := findRoutedRemovalPeer(link, name)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return match, deleteRoutedTunnel(ctx, link.Driver, match)
}

func findRoutedRemovalPeer(link removalLink, name string) (string, error) {
	entries, err := os.ReadDir(routedRemovalDir(link.Driver))
	if err != nil {
		return "", err
	}
	var match string
	for _, entry := range entries {
		current := entry.Name()
		if !entry.IsDir() || !validRoutedRemovalName(current) || (name != "" && current != name) {
			continue
		}
		id, side := routedRemovalIdentity(link.Driver, current)
		if side != "kharej" || id != link.ID {
			continue
		}
		if match != "" {
			return "", fmt.Errorf("several Kharej tunnels match %q; repeat with --name and the exact Kharej tunnel name", link.Name)
		}
		match = current
	}
	if match == "" {
		return "", noLinkedPeerError(link.Name)
	}
	return match, nil
}

func lockRoutedRemoval(driver string) (func(), error) {
	if driver == "omni" {
		return lockOmniInstances()
	}
	// GOST setup and join hold the same lock until the config and service
	// are both ready, so matching and removal cannot race a replacement.
	lock, err := os.OpenFile(filepath.Join(routedRemovalDir(driver), ".setup.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, errors.New("GOST setup is busy; try again shortly")
	}
	return func() { lock.Close() }, nil
}

func deleteRoutedTunnel(ctx context.Context, driver, name string) error {
	dir := filepath.Join(routedRemovalDir(driver), name)
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("invalid saved tunnel directory")
	}
	if driver == "omni" {
		var output bytes.Buffer
		if err := omni.RunContext(ctx, []string{"remove", name}, nil, &output, &output); err != nil {
			if message := strings.TrimSpace(output.String()); message != "" {
				return errors.New(message)
			}
			return err
		}
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			return fmt.Errorf("the configuration for %q is still present", name)
		}
		return nil
	}
	unit := "bp-gost-direct-" + name + ".service"
	file := filepath.Join(app.ServiceDir, unit)
	if _, err := os.Lstat(file); err == nil {
		if err := routedSystemctl(ctx, "disable", "--now", "--", unit); err != nil {
			return err
		}
		if err := os.Remove(file); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := routedSystemctl(ctx, "daemon-reload"); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

func routedSystemctl(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %s: %w", args[0], strings.TrimSpace(string(out)), err)
	}
	return nil
}

func routedRemovalIdentity(driver, name string) (string, string) {
	dir := filepath.Join(routedRemovalDir(driver), name)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return "", ""
	}
	if driver == "omni" {
		_, fields, err := readOmniInstance(name)
		if err != nil {
			return "", ""
		}
		return omniRemovalIdentity(fields)
	}
	return gostRemovalIdentity(dir)
}

func omniRemovalIdentity(fields map[string]string) (string, string) {
	kind := fields["TYPE"]
	if kind == "" {
		return "", ""
	}
	local, peer := fields["LOCAL_IP"], fields["PEER_IP"]
	private, privatePeer := fields["TUN_ADDR"], fields["PEER_ADDR"]
	if !validRoutedIPv4(local) || !validRoutedIPv4(peer) || local == peer ||
		!validRoutedIPv4(private) || !validRoutedIPv4(privatePeer) || private == privatePeer ||
		!validPort(fields["PORT"]) {
		return "", ""
	}
	// The Omni manager calls the Iran end client even in Reverse Mux.
	side := "iran"
	switch fields["ROLE"] {
	case "server":
		local, peer = peer, local
		private, privatePeer = privatePeer, private
		side = "kharej"
	case "client":
	default:
		return "", ""
	}
	return removalFingerprint("omni", kind, local, peer, private, privatePeer, fields["PORT"], fields["KEY"]), side
}

func gostRemovalIdentity(dir string) (string, string) {
	cert, err := os.ReadFile(filepath.Join(dir, "cert.pem"))
	if err != nil {
		return "", ""
	}
	block, _ := pem.Decode(cert)
	if block == nil || block.Type != "CERTIFICATE" || len(block.Bytes) == 0 {
		return "", ""
	}
	data, err := os.ReadFile(filepath.Join(dir, "gost.json"))
	if err != nil {
		return "", ""
	}
	type relay struct {
		Auth struct{ Username, Password string }
	}
	var cfg struct {
		ServeNodes, ChainNodes []string
		Services               []struct {
			Addr    string
			Handler relay
		}
		Chains []struct {
			Hops []struct {
				Nodes []struct {
					Addr      string
					Connector relay
				}
			}
		}
	}
	if json.Unmarshal(data, &cfg) != nil {
		return "", ""
	}
	var endpoint, username, password string
	side, version := "kharej", "3"
	switch {
	case len(cfg.ServeNodes) == 1 && len(cfg.ChainNodes) <= 1:
		version = "2"
		address := cfg.ServeNodes[0]
		if len(cfg.ChainNodes) == 1 {
			side, address = "iran", cfg.ChainNodes[0]
		}
		u, err := url.Parse(address)
		if err != nil || u.Scheme != "relay+tls" || u.User == nil {
			return "", ""
		}
		endpoint, username = u.Host, u.User.Username()
		password, _ = u.User.Password()
	case len(cfg.Services) == 1 && len(cfg.Chains) == 0:
		s := cfg.Services[0]
		endpoint, username, password = s.Addr, s.Handler.Auth.Username, s.Handler.Auth.Password
	case len(cfg.Services) == 1 && len(cfg.Chains) == 1 && len(cfg.Chains[0].Hops) == 1 && len(cfg.Chains[0].Hops[0].Nodes) == 1:
		n := cfg.Chains[0].Hops[0].Nodes[0]
		side, endpoint, username, password = "iran", n.Addr, n.Connector.Auth.Username, n.Connector.Auth.Password
	default:
		return "", ""
	}
	port := addrPort(endpoint)
	if username != "backpack" || password == "" || !validPort(port) {
		return "", ""
	}
	return removalFingerprint("gost", version, port, password, string(block.Bytes)), side
}
