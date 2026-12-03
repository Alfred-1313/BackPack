package backup

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/schedule"
)

// backupMetaName is a synthetic entry stored inside the archive (not written to
// disk on restore) that captures settings living outside ConfigDir — currently
// the auto-refresh interval, which is kept in the crontab.
const backupMetaName = ".backpack-backup.json"

// fleetKeyName is the one file in the config directory that is never archived.
// See where it is skipped, below, and internal/node/seal.go for what it is.
const fleetKeyName = "node.key"

// backupMeta is the sidecar metadata embedded in every backup archive.
type backupMeta struct {
	Version          string `json:"version"`
	Created          string `json:"created"`
	AutoRefreshHours int    `json:"auto_refresh_hours"`
}

// RestoreResult summarises what a restore put back in place.
type RestoreResult struct {
	Files            int      // config files written to disk
	Tunnels          []string // tunnels re-registered as systemd services
	Started          int      // tunnels successfully started
	Failed           int      // tunnels that failed to start
	WebUIConfig      bool     // webui.json was present in the archive
	TelegramConfig   bool     // telegram.json was present in the archive
	AutoRefreshHours int      // auto-refresh interval restored from the archive

	// Warnings are the things the restore carried on past. A restore that half
	// worked and said so is recoverable; one that half worked quietly is
	// discovered weeks later, by whatever stopped happening.
	Warnings     []string
	MissingCores []MissingCore
}

type MissingCore struct {
	Tunnel string `json:"tunnel"`
	Core   string `json:"core"`
}

// WriteBackup streams a ZIP archive of the entire config directory.
//
// Exported because the web panel streams a backup straight to the browser as a
// download; everything else goes through BackupToFile.
// (every tunnel TOML, webui.json, telegram.json, certificates, meta and the
// recorded install path) plus a small sidecar capturing the auto-refresh
// schedule, to w. It is the single source for both the CLI and web downloads.
func WriteBackup(w io.Writer) error { return writeBackupTree(w, app.ConfigDir) }

// writeBackupTree is WriteBackup against a named root, so that the archive
// itself can be exercised against a tree a test builds rather than against the
// one real installation on the machine.
func writeBackupTree(w io.Writer, root string) error {
	zw := zip.NewWriter(w)
	if err := writeBackupEntries(zw, root); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finishing the archive: %w", err)
	}
	return nil
}

func writeBackupEntries(zw *zip.Writer, root string) error {
	// Sidecar metadata for settings that don't live under ConfigDir.
	meta := backupMeta{
		Version:          app.Version,
		Created:          time.Now().UTC().Format(time.RFC3339),
		AutoRefreshHours: schedule.AutoRefreshHours(),
	}
	metaJSON, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("describing the backup: %w", err)
	}
	metaHeader := &zip.FileHeader{Name: backupMetaName, Method: zip.Deflate}
	metaHeader.SetMode(0600)
	metaWriter, err := zw.CreateHeader(metaHeader)
	if err != nil {
		return err
	}
	if _, err := metaWriter.Write(metaJSON); err != nil {
		return err
	}

	// Walk the config directory and add every file, preserving relative paths
	// and permissions (so 0600 key/config files stay 0600 on restore).
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}

		// The fleet's sealing key is deliberately not in the archive.
		//
		// It is the whole of what the sealing is worth. The registry beside it
		// holds the root password of every managed server, and a backup is a
		// thing people move — downloaded through the panel, sent through the
		// bot, kept on a laptop, attached to a support message. Sealed with a
		// key that travels in the same file, that is plaintext with extra
		// steps.
		//
		// Restoring onto the machine that took the backup still works, because
		// a restore seeds its staging tree from the live directory and keeps a
		// file the archive does not mention. Restoring onto a different machine
		// leaves those passwords unreadable, and the fleet screen asks for them
		// again — which is what an operator would choose if they were asked
		// whether a backup should carry them.
		if rel == fleetKeyName {
			return nil
		}

		// Anything that is not a directory or an ordinary file is refused
		// rather than archived. A symlink here produced an entry with no
		// target recorded and no content behind it — neither the link nor the
		// file it pointed at — so the archive looked complete and restored to
		// something that was not. This directory is written by Backpack and
		// holds configs, certificates and JSON; a symlink in it is a surprise,
		// and the time to hear about a surprise in a backup is while it is
		// being taken.
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to back up %s: not a regular file (%s)", rel, info.Mode().Type())
		}

		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if info.IsDir() {
			hdr.Name += "/"
		} else {
			hdr.Method = zip.Deflate
		}
		entry, err := zw.CreateHeader(hdr)
		if err != nil || info.IsDir() {
			return err
		}
		return copyFileInto(entry, path, info.Size())
	})
}

// copyFileInto streams one file into the archive and closes it before
// returning. The close used to be deferred inside the walk callback, which
// defers to the end of the walk rather than the end of the file: every file in
// the tree stayed open until the whole archive was written, so a config
// directory with enough in it ran the process out of descriptors.
func copyFileInto(w io.Writer, path string, size int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.CopyN(w, f, size); err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	var extra [1]byte
	if n, err := f.Read(extra[:]); n != 0 || err != io.EOF {
		return fmt.Errorf("%s changed while taking the backup", path)
	}
	return nil
}

// IsBackupArchive reports whether a filename is one of the supported formats.
func IsBackupArchive(name string) bool {
	return strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".tar.gz")
}

// BackupFiles lists regular archives, including those made by earlier versions.
func BackupFiles(dir string) []os.FileInfo {
	entries, _ := os.ReadDir(dir)
	var files []os.FileInfo
	for _, entry := range entries {
		if !IsBackupArchive(entry.Name()) {
			continue
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			files = append(files, info)
		}
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].ModTime().Equal(files[j].ModTime()) {
			return files[i].Name() > files[j].Name()
		}
		return files[i].ModTime().After(files[j].ModTime())
	})
	return files
}

// backupRetention is how many backup archives are kept in the backup folder;
// older ones are pruned automatically so backups never fill the disk.
const backupRetention = 10

// partialAge is how old an unfinished archive must be before it is swept up.
// Long enough that a backup running right now in another process is never
// mistaken for wreckage.
const partialAge = time.Hour

// pruneBackups deletes all but the newest backupRetention archives in dir, and
// sweeps up any partial file left behind by a backup that did not finish.
func pruneBackups(dir string) {
	sweepPartials(dir)

	var matches []os.FileInfo
	for _, file := range BackupFiles(dir) {
		if strings.HasPrefix(file.Name(), "backpack-backup-") {
			matches = append(matches, file)
		}
	}
	if len(matches) <= backupRetention {
		return
	}
	for _, old := range matches[backupRetention:] {
		os.Remove(filepath.Join(dir, old.Name()))
	}
}

// sweepPartials removes stale temporary archives. A backup that is interrupted
// hard enough — the machine loses power mid-write — never runs its own
// cleanup, and without this the leftovers accumulate in the backup directory
// for as long as the host lives. They are named so they cannot be mistaken for
// a backup and are not counted against the retention limit.
func sweepPartials(dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, ".backpack-backup-*.partial"))
	for _, path := range matches {
		info, err := os.Stat(path)
		if err != nil || time.Since(info.ModTime()) < partialAge {
			continue
		}
		os.Remove(path)
	}
}

// BackupToFile writes a timestamped backup archive into dir and returns its
// path. dir is created if missing, and old archives beyond the retention limit
// are pruned.
// It is written to a temporary file in the same directory and renamed into
// place once it is complete and on disk, so a name matching
// backpack-backup-*.zip is always a whole archive. Writing straight to the
// final name meant an interrupted backup — a full disk, a reboot, a killed
// process — left a truncated file sitting under a name that says otherwise,
// which pruning then counts as one of the ten kept and a restore accepts as
// far as the point it was cut off.
func BackupToFile(dir string) (string, error) {
	return publishBackup(dir, WriteBackup)
}

// publishBackup writes whatever write produces into dir under a backup name,
// atomically. Taking the writer as an argument keeps the publishing — the
// temporary file, the fsync, the rename, the cleanup on failure — testable
// without a config directory to archive.
var publishMu sync.Mutex

func publishBackup(dir string, write func(io.Writer) error) (string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp(dir, ".backpack-backup-*.partial")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	// Until the rename, every path out of here removes the partial file.
	defer func() {
		if tmpPath != "" {
			tmp.Close()
			os.Remove(tmpPath)
		}
	}()

	// CreateTemp makes it 0600 already; this says so out loud, because the
	// archive holds every tunnel token and private key on the host.
	if err := tmp.Chmod(0600); err != nil {
		return "", err
	}
	if err := write(tmp); err != nil {
		return "", err
	}
	// Fsync before the rename: without it the rename can reach the disk before
	// the bytes do, and a crash in between leaves a correctly named archive
	// with nothing, or part of something, inside it.
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	publishMu.Lock()
	defer publishMu.Unlock()
	path, err := freeBackupPath(dir)
	if err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return "", err
	}
	tmpPath = "" // published; the cleanup above must not delete it now

	syncDir(dir)
	pruneBackups(dir)
	return path, nil
}

// freeBackupPath returns a timestamped archive path that nothing is using.
//
// The timestamp resolves to the second, so an automatic backup and one taken
// from the panel or the bot in that same second used to land on one name and
// the second quietly replaced the first. A suffix is appended rather than a
// random name so that the lexical order the pruning relies on is still
// chronological.
func freeBackupPath(dir string) (string, error) {
	stamp := time.Now().Format("20060102-150405")
	for n := 0; n < 100; n++ {
		name := fmt.Sprintf("backpack-backup-%s.zip", stamp)
		if n > 0 {
			name = fmt.Sprintf("backpack-backup-%s-%d.zip", stamp, n)
		}
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return path, nil
		}
	}
	return "", fmt.Errorf("could not find an unused backup name in %s", dir)
}

// syncDir flushes a directory entry so a rename survives a crash. Best effort:
// the backup is already written and named, and a platform that will not open a
// directory is not a reason to report failure.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	defer d.Close()
	_ = d.Sync()
}

// Restore reads a backup archive produced by WriteBackup and puts the
// configuration it holds in place, then re-registers a systemd service for
// every tunnel it finds and starts them. It also restores the auto-refresh
// schedule from the archive sidecar.
//
// Nothing in the live config directory changes until the whole archive has
// been read, checked and staged; see internal/manage/restore.go.
//
// The caller is responsible for (re)starting the web-panel service afterwards —
// that lives in the webui package to avoid an import cycle.
func Restore(r io.Reader, keepPanelAccess bool, missingCore func(core.Tunnel) string) (RestoreResult, error) {
	var res RestoreResult

	if err := os.MkdirAll(app.ConfigDir, 0755); err != nil {
		return res, err
	}

	// Beside the config directory, so the commit is a rename rather than a copy
	// across filesystems — and so a restore cannot half-succeed for want of
	// space somewhere else.
	stage, err := os.MkdirTemp(filepath.Dir(app.ConfigDir), ".backpack-restore-*")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(stage)

	contents, err := stageRestore(r, app.ConfigDir, stage, keepPanelAccess)
	if err != nil {
		// Staging failed, so the live directory was never touched.
		return res, err
	}
	if err := commitRestore(app.ConfigDir, stage); err != nil {
		return res, err
	}

	res.Files = contents.Files
	res.WebUIConfig = contents.WebUIConfig
	res.TelegramConfig = contents.TelegramConfig
	res.AutoRefreshHours = contents.AutoRefreshHours
	res.Warnings = append(res.Warnings, contents.Warnings...)
	sawConfig := contents.SawTunnelConfig

	if sawConfig {
		// Re-register a systemd unit for every restored tunnel, then start them.
		tunnels := core.List()
		unitFailed := map[string]bool{}
		for _, t := range tunnels {
			res.Tunnels = append(res.Tunnels, t.Name)
			if err := core.WriteUnit(t.Name); err != nil {
				unitFailed[t.Name] = true
			}
		}
		_ = core.DaemonReload()
		for _, t := range tunnels {
			if name := missingCore(t); name != "" {
				res.MissingCores = append(res.MissingCores, MissingCore{Tunnel: t.Name, Core: name})
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s was restored. Install the %s core before starting it.", t.Name, name))
				if core.IsActive(t.Service) || core.IsEnabled(t.Service) {
					if err := core.DisableService(t.Service); err != nil {
						res.Warnings = append(res.Warnings, fmt.Sprintf("Could not stop and disable %s: %v", t.Name, err))
					}
				}
				res.Failed++
				continue
			}
			if unitFailed[t.Name] {
				res.Failed++
				continue
			}
			// Enabled first so it survives a reboot, then restarted.
			//
			// Starting is not enough: `systemctl start` does nothing to a
			// service that is already running, so a tunnel that was up would
			// carry on with the configuration it was started with and quietly
			// ignore the one just restored. It would also keep writing its old
			// traffic totals over the restored ones.
			if err := core.StartService(app.ServiceName(t.Name)); err != nil {
				res.Failed++
				continue
			}
			if err := core.RestartService(app.ServiceName(t.Name)); err != nil {
				res.Failed++
				continue
			}
			res.Started++
		}
	}

	// Restore the auto-refresh schedule captured in the sidecar.
	if res.AutoRefreshHours > 0 {
		_ = schedule.SetAutoRefresh(res.AutoRefreshHours)
	}

	return res, nil
}
