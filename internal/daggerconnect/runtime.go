package daggerconnect

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	runtimeAsset         = "runtime.tar.gz"
	runtimeManifestAsset = "runtime-manifest.json"
	runtimeLoader        = "ld-linux-x86-64.so.2"
	maxRuntimeBytes      = 32 << 20
)

type compatibilityRuntime struct {
	ArchiveSHA256 string            `json:"archive_sha256"`
	Files         map[string]string `json:"files"`
}

func readRuntimeManifest(body []byte) (compatibilityRuntime, error) {
	var manifest compatibilityRuntime
	if err := json.Unmarshal(body, &manifest); err != nil {
		return manifest, err
	}
	if len(manifest.Files) == 0 || len(manifest.Files) > 64 ||
		manifest.Files[runtimeLoader] == "" || manifest.Files["libc.so.6"] == "" {
		return manifest, errors.New("incomplete DaggerConnect compatibility runtime")
	}
	for name, digest := range manifest.Files {
		if name == "." || name == ".." || filepath.Base(name) != name || strings.ContainsAny(name, "/\\\x00") {
			return manifest, errors.New("invalid DaggerConnect runtime member name")
		}
		hash, err := hex.DecodeString(digest)
		if err != nil || len(hash) != sha256.Size {
			return manifest, errors.New("invalid DaggerConnect runtime member checksum")
		}
	}
	return manifest, nil
}

func unpackRuntime(dir string, archive, body []byte) error {
	manifest, err := readRuntimeManifest(body)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(archive)) != manifest.ArchiveSHA256 {
		return errors.New("DaggerConnect runtime archive checksum mismatch")
	}
	compressed, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	defer compressed.Close()
	stream := tar.NewReader(io.LimitReader(compressed, maxRuntimeBytes+1))
	root := filepath.Join(dir, "lib")
	if err := os.Mkdir(root, 0755); err != nil {
		return err
	}
	seen := make(map[string]bool)
	var total int64
	for {
		header, err := stream.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		digest, exists := manifest.Files[header.Name]
		if !exists || seen[header.Name] || header.Typeflag != tar.TypeReg ||
			header.Size < 0 || header.Size > maxRuntimeBytes-total {
			return errors.New("unexpected DaggerConnect runtime archive entry")
		}
		total += header.Size
		file, err := os.OpenFile(filepath.Join(root, header.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, copyErr := io.Copy(io.MultiWriter(file, hash), stream)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if hex.EncodeToString(hash.Sum(nil)) != digest {
			return errors.New("DaggerConnect runtime member checksum mismatch")
		}
		seen[header.Name] = true
	}
	if len(seen) != len(manifest.Files) {
		return errors.New("DaggerConnect runtime archive is incomplete")
	}
	return nil
}

func verifyRuntime(dir string, body []byte) error {
	manifest, err := readRuntimeManifest(body)
	if err != nil {
		return err
	}
	for name, digest := range manifest.Files {
		path := filepath.Join(dir, "lib", name)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if err := checkLauncher(path, launcherRelease{name, digest, info.Size()}); err != nil {
			return err
		}
	}
	return nil
}

// The supplied installer uses the private loader only on glibc older than 2.34.
func requiresCompatibilityRuntime() bool {
	output, err := exec.Command("getconf", "GNU_LIBC_VERSION").Output()
	if err == nil {
		fields := strings.Fields(string(output))
		var major, minor int
		if len(fields) == 2 {
			if _, err := fmt.Sscanf(fields[1], "%d.%d", &major, &minor); err == nil {
				return major < 2 || major == 2 && minor < 34
			}
		}
	}
	return true
}

func bundledWrapper(binary string) bool {
	file, err := os.Open(binary)
	if err != nil {
		return false
	}
	defer file.Close()
	var header [128]byte
	n, _ := file.Read(header[:])
	return bytes.HasPrefix(header[:n], []byte("#!/usr/bin/env bash\n# BEGIN DAGGERCONNECT_DISPLAY_METADATA_V1\n"))
}

func coreCommand(ctx context.Context, binary string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = os.Environ()
	loader := filepath.Join(filepath.Dir(binary), "lib", runtimeLoader)
	if _, err := os.Stat(loader); err == nil && requiresCompatibilityRuntime() {
		if bundledWrapper(binary) {
			cmd.Env = append(cmd.Env, "DAGGER_RUNTIME_DIR="+filepath.Dir(loader))
		} else {
			args = append([]string{"--library-path", filepath.Dir(loader), binary}, args...)
			cmd = exec.CommandContext(ctx, loader, args...)
			cmd.Env = os.Environ()
		}
	}
	return cmd
}

func ensureRuntimeDependencies(ctx context.Context, dir string) error {
	loader := "/lib64/ld-linux-x86-64.so.2"
	arguments := []string{"--list", filepath.Join(dir, "DaggerConnect")}
	if requiresCompatibilityRuntime() {
		loader = filepath.Join(dir, "lib", runtimeLoader)
		arguments = append([]string{"--library-path", filepath.Dir(loader)}, arguments...)
	}
	check := func() error {
		cmd := exec.CommandContext(ctx, loader, arguments...)
		if bundledWrapper(filepath.Join(dir, "DaggerConnect")) {
			cmd = coreCommand(ctx, filepath.Join(dir, "DaggerConnect"), "--help")
		}
		cmd.WaitDelay = time.Second
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("DaggerConnect runtime dependencies: %s", strings.TrimSpace(string(output)))
		}
		return nil
	}
	_, ipErr := exec.LookPath("ip")
	_, firewallErr := exec.LookPath("iptables")
	if err := check(); err == nil && ipErr == nil && firewallErr == nil {
		return nil
	}
	const packages = `set -eu
if command -v apt-get >/dev/null && command -v apt-cache >/dev/null; then
  apt-get update
  if apt-cache show libpcap0.8t64 2>/dev/null | grep -q '^Package: libpcap0.8t64$'; then
    pcap=libpcap0.8t64
  else
    pcap=libpcap0.8
  fi
  apt-get install -y --no-install-recommends "$pcap" iproute2 iptables python3 ca-certificates
elif command -v dnf >/dev/null; then
  dnf install -y libpcap iproute iptables python3 ca-certificates
elif command -v yum >/dev/null; then
  yum install -y libpcap iproute iptables python3 ca-certificates
else
  printf '%s\n' 'Install libpcap, iproute2 and iptables before updating DaggerConnect.' >&2
  exit 1
fi
`
	cmd := exec.CommandContext(ctx, "sh", "-c", packages)
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_MODE=l")
	cmd.WaitDelay = time.Second
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("install DaggerConnect runtime dependencies: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return check()
}
