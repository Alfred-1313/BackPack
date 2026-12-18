package manage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/omni"
)

func PrepareOmniGRERebuild(name, revision string) (RebuildPlan, error) {
	rebuildMu.Lock()
	defer rebuildMu.Unlock()
	info, err := ReadOmniGRE(name)
	if err != nil {
		return RebuildPlan{}, err
	}
	if info.Revision != revision {
		return RebuildPlan{}, errors.New("this tunnel changed; reopen Edit and try again")
	}
	id, side := routedRemovalIdentity("omni", name)
	if id == "" || side != "iran" {
		return RebuildPlan{}, errors.New("this tunnel's existing peer could not be identified")
	}
	peer, err := encodeRemovalLink(removalLink{Name: name, ID: id, Driver: "omni"})
	return RebuildPlan{name: name, revision: revision, peer: peer, driver: "omni"}, err
}

func omniEditRevision(name string) (string, error) {
	body, _, err := readOmniInstance(name)
	if err != nil {
		return "", err
	}
	paths := []string{filepath.Join(omniGREDirectory(name), "pf.conf"),
		filepath.Join(app.ServiceDir, omni.ServiceName(name)+".d", "backpack-tuning.conf"),
		filepath.Join(omniGREDirectory(name), "panel-settings.json")}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		body += "\x00" + string(data)
	}
	return helperEditRevision(body), nil
}

// replaceOmniTunnel keeps the original instance, forwards and service tuning
// until the replacement has started. The caller holds rebuildMu. In a deferred
// setup this runs only after the authenticated Kharej request arrives.
func replaceOmniTunnel(name, revision string, external bool, create func() error) error {
	unlock, err := lockOmniInstances()
	if err != nil {
		return err
	}
	locked := true
	defer func() {
		if locked {
			unlock()
		}
	}()
	current, err := omniEditRevision(name)
	if err != nil {
		return err
	}
	if current != revision {
		return errors.New("this tunnel changed; reopen Edit and try again")
	}
	// A replacement owns only the source instance and a new destination with
	// this name. Never overwrite another engine's already existing tunnel.
	for _, path := range []string{app.ConfigPath(name), filepath.Join(routedRemovalDir("gost"), name),
		filepath.Join(app.ServiceDir, app.ServiceName(name)), filepath.Join(app.ServiceDir, app.ServiceName(name)+".d")} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("another tunnel already uses the name %q", name)
		}
	}
	backup, err := os.MkdirTemp(app.ConfigDir, ".rebuild-omni-")
	if err != nil {
		return err
	}
	unit := omni.ServiceName(name)
	active, enabled := omniGREState(unit)
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	if active {
		if _, err := omniGRECommand(ctx, "", "stop", name); err != nil {
			os.Remove(backup)
			return err
		}
	}
	if _, err := Systemctl("disable", "--now", unit); err != nil {
		if active {
			_, _ = omniGRECommand(ctx, "", "start", name)
		}
		os.Remove(backup)
		return err
	}
	type movedPath struct{ from, to string }
	var moved []movedPath
	paths := []string{omniGREDirectory(name), filepath.Join(app.ServiceDir, unit), filepath.Join(app.ServiceDir, unit+".d")}
	restore := func(cause error) error {
		recovery, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		if !locked {
			unlock, err = lockOmniInstances()
			if err != nil {
				return errors.Join(cause, fmt.Errorf("recovery files are in %s: %w", backup, err))
			}
			locked = true
		}
		var restoreErr error
		for i := len(moved) - 1; i >= 0; i-- {
			restoreErr = errors.Join(restoreErr, os.Rename(moved[i].to, moved[i].from))
		}
		_, e := Systemctl("daemon-reload")
		restoreErr = errors.Join(restoreErr, e)
		if enabled {
			_, e = Systemctl("enable", unit)
			restoreErr = errors.Join(restoreErr, e)
		}
		if active {
			_, e = omniGRECommand(recovery, "", "start", name)
			restoreErr = errors.Join(restoreErr, e)
		}
		if restoreErr != nil {
			return errors.Join(cause, fmt.Errorf("restoring the old tunnel failed; recovery files are in %s: %w", backup, restoreErr))
		}
		os.Remove(backup)
		return cause
	}
	for i, path := range paths {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return restore(err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return restore(errors.New("a tunnel configuration path is a symbolic link"))
		}
		dest := filepath.Join(backup, fmt.Sprint(i))
		if err := os.Rename(path, dest); err != nil {
			return restore(err)
		}
		moved = append(moved, movedPath{path, dest})
	}
	unlock()
	locked = false
	if _, err := Systemctl("daemon-reload"); err != nil {
		return restore(err)
	}
	err = create()
	if err == nil && !external {
		err = checkRebuiltUnit(app.ServiceName(name))
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		if cleanupErr := cleanupRebuildDestination(cleanup, name); cleanupErr != nil {
			return errors.Join(err, fmt.Errorf("replacement cleanup failed; recovery files are in %s: %w", backup, cleanupErr))
		}
		return restore(err)
	}
	_ = os.RemoveAll(backup)
	return nil
}

var removeRebuildDestination = deleteRoutedTunnel

func cleanupRebuildDestination(ctx context.Context, name string) error {
	for _, driver := range []string{"omni", "gost"} {
		if _, err := os.Lstat(filepath.Join(routedRemovalDir(driver), name)); err == nil {
			if err := removeRebuildDestination(ctx, driver, name); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	unit := app.ServiceName(name)
	if _, err := os.Lstat(filepath.Join(app.ServiceDir, unit)); err == nil {
		if err := core.DisableService(unit); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, path := range []string{app.ConfigPath(name), filepath.Join(app.ServiceDir, unit), filepath.Join(app.ServiceDir, unit+".d")} {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	return core.DaemonReload()
}

// The old peer is matched by its engine-specific fingerprint, never its name
// alone. This keeps a copied setup command from replacing an unrelated tunnel.
func applyOmniRebuildLink(link rebuildLink, peer removalLink, options LinkApplyOptions) (LinkApplied, error) {
	if peer.Driver != "omni" {
		return LinkApplied{}, errors.New("unsupported replacement source engine")
	}
	if options.Host != "" || options.MovePeer {
		return LinkApplied{}, errors.New("use Move On separately from replacing a transport")
	}
	name, err := findRoutedRemovalPeer(peer, options.Name)
	var missing noLinkedPeerError
	if errors.As(err, &missing) || errors.Is(err, os.ErrNotExist) {
		if options.Name != "" {
			return LinkApplied{}, err
		}
		return ApplySetupLink(link.Setup, options)
	}
	if err != nil {
		return LinkApplied{}, err
	}
	revision, err := omniEditRevision(name)
	if err != nil {
		return LinkApplied{}, err
	}
	options.Name = name
	build := func() (LinkApplied, error) { return ApplySetupLink(link.Setup, options) }
	external := false
	if strings.HasPrefix(link.Setup, peerJoinScheme) || strings.HasPrefix(link.Setup, routedLinkScheme) {
		var result peerJoinResult
		if strings.HasPrefix(link.Setup, peerJoinScheme) {
			result, err = fetchPeerJoin(link.Setup)
		} else {
			result, err = decodeRoutedLink(link.Setup)
		}
		if err != nil {
			return LinkApplied{}, err
		}
		external = result.Driver == "omni" || result.Driver == "gost"
		if external && result.Name != name {
			return LinkApplied{}, errors.New("the replacement engine must keep the existing Kharej tunnel name")
		}
		build = func() (LinkApplied, error) { return applyPeerJoinResult(result, options) }
	}
	var out LinkApplied
	err = replaceOmniTunnel(name, revision, external, func() error {
		var err error
		out, err = build()
		if err == nil && !out.Active {
			err = errors.New("the replacement service did not start")
		}
		return err
	})
	out.Updated = err == nil
	return out, err
}
