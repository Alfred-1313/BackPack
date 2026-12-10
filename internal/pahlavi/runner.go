package pahlavi

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/tunnel/portmap"
)

const Label = "Pahlavi"
const Transport = "pahlavi-tcp"
const Dir = "/usr/local/lib/backpack/helpers/pahlavi"

var helpers = []struct{ name, hash string }{{"Pahlavi.py", "9383685384bfedae0272f4c26ef69a9bff9344f9491609e85f1f5c5c48512ca8"}}

func EnsureRuntime(ctx context.Context) error {
	if _, err := exec.LookPath("python3"); err == nil {
		return nil
	}
	if os.Geteuid() != 0 {
		return errors.New("Pahlavi requires Python 3")
	}
	cmd := exec.CommandContext(ctx, "apt-get", "install", "-y", "--no-install-recommends", "python3")
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("install Python 3: %w: %.500s", err, output)
	}
	return nil
}
func Ensure(ctx context.Context) error {
	if err := BinaryStatus(); err == nil {
		return EnsureRuntime(ctx)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return InstallUpdate(ctx, Version)
}
func BinaryStatus() error { _, _, _, err := installedPair(); return err }
func verifyBytes(name string, body []byte, expected string) error {
	if len(body) < 64 || !strings.HasPrefix(string(body), "#!/usr/bin/env python3") || fmt.Sprintf("%x", sha256.Sum256(body)) != expected {
		return errors.New("Pahlavi Python core checksum mismatch")
	}
	return nil
}
func verifyPair(dir string, digests map[string]string) error {
	path := filepath.Join(dir, "Pahlavi.py")
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || !ok || owner.Uid != 0 {
		return errors.New("Pahlavi core must be a root-owned regular file")
	}
	raw, err := readFile(path, maxBinarySize)
	if err != nil {
		return err
	}
	return verifyBytes("Pahlavi.py", raw, digests["Pahlavi.py"])
}

// ForwardPorts returns the upstream CSV. This core opens each port on all IPv4
// interfaces and forwards it to the same loopback TCP port on Kharej.
func ForwardPorts(rules []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, rule := range rules {
		if strings.HasPrefix(rule, "udp") {
			return nil, errors.New("Pahlavi carries TCP only")
		}
		rule = strings.TrimPrefix(rule, "tcp:")
		mappings, err := portmap.Expand([]string{rule}, "127.0.0.1")
		if err != nil {
			return nil, err
		}
		for _, m := range mappings {
			host, port, err := net.SplitHostPort(m.Listen)
			if err != nil {
				return nil, err
			}
			if host != "" && host != "0.0.0.0" {
				return nil, errors.New("Pahlavi listens on all IPv4 interfaces")
			}
			if len(m.Targets) != 1 {
				return nil, errors.New("Pahlavi uses one local target per port")
			}
			target, targetPort, err := net.SplitHostPort(m.Targets[0])
			if err != nil {
				return nil, err
			}
			if target != "127.0.0.1" || targetPort != port {
				return nil, errors.New("Pahlavi forwards to the same TCP port on Kharej; use a bare port such as 2083")
			}
			if seen[port] {
				return nil, fmt.Errorf("duplicate Pahlavi port %s", port)
			}
			seen[port] = true
			out = append(out, port)
		}
	}
	if len(out) > 1024 {
		return nil, errors.New("too many Pahlavi forwarded ports")
	}
	return out, nil
}
func Validate(c config.PahlaviConfig) error {
	if c.Role != "server" && c.Role != "client" {
		return errors.New("Pahlavi role must be server or client")
	}
	if ip := net.ParseIP(c.IranHost); ip == nil || ip.To4() == nil {
		return errors.New("Pahlavi requires Iran's IPv4 address")
	}
	if c.Port == 0 || c.SyncPort == 0 || c.Port == c.SyncPort {
		return errors.New("Pahlavi bridge and sync ports must be different values from 1 to 65535")
	}
	if c.Pool < 1 || c.Pool > 2000 {
		return errors.New("Pahlavi pool must be from 1 to 2000")
	}
	ports, err := ForwardPorts(c.Ports)
	if err != nil {
		return err
	}
	for _, p := range ports {
		if p == strconv.Itoa(int(c.Port)) || p == strconv.Itoa(int(c.SyncPort)) {
			return errors.New("Pahlavi forwarded ports must differ from bridge and sync ports")
		}
	}
	if c.Role == "server" && !c.AutoSync && len(ports) == 0 {
		return errors.New("enter at least one TCP port for Pahlavi")
	}
	return nil
}
func Input(c config.PahlaviConfig) (string, error) {
	if err := Validate(c); err != nil {
		return "", err
	}
	if c.Role == "client" {
		return fmt.Sprintf("1\n%s\n%d\n%d\n", c.IranHost, c.Port, c.SyncPort), nil
	}
	if c.AutoSync {
		return fmt.Sprintf("2\n%d\n%d\ny\n", c.Port, c.SyncPort), nil
	}
	ports, _ := ForwardPorts(c.Ports)
	return fmt.Sprintf("2\n%d\n%d\nn\n%s\n", c.Port, c.SyncPort, strings.Join(ports, ",")), nil
}
func Run(ctx context.Context, name string, c config.PahlaviConfig) error {
	input, err := Input(c)
	if err != nil {
		return err
	}
	if c.Role == "server" {
		ports := []string{strconv.Itoa(int(c.Port))}
		if c.AutoSync {
			ports = append(ports, strconv.Itoa(int(c.SyncPort)))
		} else {
			p, _ := ForwardPorts(c.Ports)
			ports = append(ports, p...)
		}
		var checks []net.Listener
		for _, port := range ports {
			l, err := net.Listen("tcp4", ":"+port)
			if err != nil {
				for _, old := range checks {
					old.Close()
				}
				return fmt.Errorf("Pahlavi port %s is already in use: %w", port, err)
			}
			checks = append(checks, l)
		}
		for _, l := range checks {
			l.Close()
		}
	}
	dir, _, _, err := installedPair()
	if err != nil {
		return fmt.Errorf("Pahlavi core: %w", err)
	}
	if err := EnsureRuntime(ctx); err != nil {
		return err
	}
	release, err := RestrictPeer(ctx, name, c)
	if err != nil {
		return err
	}
	defer release()
	cmd := exec.CommandContext(ctx, "python3", "-u", filepath.Join(dir, "Pahlavi.py"))
	cmd.Stdin = strings.NewReader(input)
	cmd.Env = append(os.Environ(), fmt.Sprintf("PAHLAVI_POOL=%d", c.Pool), "PYTHONDONTWRITEBYTECODE=1")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 4 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil
	}
	return err
}
