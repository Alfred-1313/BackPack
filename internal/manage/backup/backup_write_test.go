package backup

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A backup has to contain the tree it claims to, at the permissions it was
// taken at — a 0600 token file that comes back 0644 is a restore that quietly
// widens access to the tunnel.
func TestBackupArchiveCarriesTheTreeAndItsModes(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]os.FileMode{
		"tunnel.toml":       0600,
		"webui.json":        0644,
		"certs/server.key":  0600,
		"certs/server.crt":  0644,
		"nested/deep/a.txt": 0600,
	})

	var buf bytes.Buffer
	if err := writeBackupTree(&buf, root); err != nil {
		t.Fatalf("writing the archive: %v", err)
	}

	entries := readArchive(t, buf.Bytes())
	if _, ok := entries[backupMetaName]; !ok {
		t.Error("the archive carries no sidecar metadata")
	}
	for name, mode := range map[string]os.FileMode{
		"tunnel.toml":      0600,
		"webui.json":       0644,
		"certs/server.key": 0600,
	} {
		entry, ok := entries[name]
		if !ok {
			t.Errorf("%s is missing from the archive", name)
			continue
		}
		if got := os.FileMode(entry.mode).Perm(); got != mode {
			t.Errorf("%s archived as %v, want %v", name, got, mode)
		}
		if entry.body != name+" contents" {
			t.Errorf("%s archived with %q", name, entry.body)
		}
	}
	if _, ok := entries["nested/deep/a.txt"]; !ok {
		t.Error("a file below the top level is missing from the archive")
	}
}

// Closing the ZIP writes its central directory and must report a failure.
func TestBackupReportsAFailureToFinishWriting(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]os.FileMode{"tunnel.toml": 0600})

	// The small ZIP fits in the writer's buffer until Close flushes it.
	w := &failAfter{limit: 0}
	err := writeBackupTree(w, root)
	if err == nil {
		t.Fatal("a writer that failed at the end produced no error")
	}
	if !errors.Is(err, errWriterFull) || !strings.Contains(err.Error(), "finishing the archive") {
		t.Fatalf("error = %v, want it to carry the writer's failure", err)
	}
}

func TestZIPRestoresThroughTheStagingPath(t *testing.T) {
	source := t.TempDir()
	writeTree(t, source, map[string]os.FileMode{"webui.json": 0600, "certs/server.key": 0600})
	var archive bytes.Buffer
	if err := writeBackupTree(&archive, source); err != nil {
		t.Fatal(err)
	}
	live := t.TempDir()
	writeTree(t, live, map[string]os.FileMode{"webui.json": 0600})
	stage := t.TempDir()
	restored, err := stageRestore(bytes.NewReader(archive.Bytes()), live, stage, false)
	if err != nil || restored.Files != 2 || !restored.WebUIConfig {
		t.Fatalf("staging ZIP: %+v, %v", restored, err)
	}
	assertFileSays(t, filepath.Join(stage, "certs", "server.key"), "certs/server.key contents")
	if _, err := stageRestore(bytes.NewReader(archive.Bytes()[:archive.Len()-10]), live, t.TempDir(), false); err == nil {
		t.Fatal("a truncated ZIP reached the commit stage")
	}
	assertFileSays(t, filepath.Join(live, "webui.json"), "webui.json contents")
}

func TestPanelImportKeepsDestinationAccess(t *testing.T) {
	source, destination, stage := t.TempDir(), t.TempDir(), t.TempDir()
	destinationFiles := map[string]os.FileMode{"webui.json": 0600, "api-tokens.json": 0600, "certs/webui.key": 0600, "acme/account": 0600}
	writeTree(t, destination, destinationFiles)
	for name, mode := range destinationFiles {
		path := filepath.Join(source, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("source panel"), mode); err != nil {
			t.Fatal(err)
		}
	}
	writeTree(t, source, map[string]os.FileMode{"tunnel.toml": 0600, "certs/tunnel.key": 0600})
	var archive bytes.Buffer
	if err := writeBackupTree(&archive, source); err != nil {
		t.Fatal(err)
	}
	got, err := stageRestore(&archive, destination, stage, true)
	if err != nil || got.WebUIConfig || got.Files != 2 || !got.SawTunnelConfig {
		t.Fatalf("staging backup from another panel: %+v, %v", got, err)
	}
	for name := range destinationFiles {
		assertFileSays(t, filepath.Join(stage, name), name+" contents")
	}
	assertFileSays(t, filepath.Join(stage, "tunnel.toml"), "tunnel.toml contents")
	assertFileSays(t, filepath.Join(stage, "certs/tunnel.key"), "certs/tunnel.key contents")
}

// A symlink produced a header with no target recorded and no content behind
// it, so the archive looked complete and was not.
func TestBackupRefusesWhatItCannotArchive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege on Windows")
	}
	root := t.TempDir()
	writeTree(t, root, map[string]os.FileMode{"tunnel.toml": 0600})
	if err := os.Symlink("/etc/shadow", filepath.Join(root, "sneaky.toml")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	err := writeBackupTree(io.Discard, root)
	if err == nil {
		t.Fatal("a symlink in the config tree was archived silently")
	}
	if !strings.Contains(err.Error(), "sneaky.toml") {
		t.Fatalf("error = %v, want it to name the offending path", err)
	}
}

// Publishing is atomic: the final name appears only once the archive is whole.
func TestPublishedBackupIsCompleteOrAbsent(t *testing.T) {
	dir := t.TempDir()

	path, err := publishBackup(dir, func(w io.Writer) error {
		_, err := io.WriteString(w, "a complete archive")
		return err
	})
	if err != nil {
		t.Fatalf("publishing: %v", err)
	}
	if filepath.Dir(path) != dir {
		t.Fatalf("published to %s, want a file in %s", path, dir)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the published archive: %v", err)
	}
	if string(body) != "a complete archive" {
		t.Fatalf("published %q", body)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Errorf("the archive is %v; it holds every token and key on the host", got)
	}
	if leftovers := partials(t, dir); len(leftovers) != 0 {
		t.Errorf("a successful backup left %v behind", leftovers)
	}
}

// A failed write must leave nothing at all — not a short file under the real
// name, which pruning would count and a restore would half-accept.
func TestFailedBackupLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()

	_, err := publishBackup(dir, func(w io.Writer) error {
		io.WriteString(w, "half an ar")
		return errors.New("disk full")
	})
	if err == nil {
		t.Fatal("a failing write reported success")
	}

	archives := BackupFiles(dir)
	if len(archives) != 0 {
		t.Errorf("a failed backup published %v", archives)
	}
	if leftovers := partials(t, dir); len(leftovers) != 0 {
		t.Errorf("a failed backup left %v behind", leftovers)
	}
}

// Two backups in the same second used to land on one name, and the second
// replaced the first without saying so.
func TestBackupsInTheSameSecondDoNotReplaceEachOther(t *testing.T) {
	dir := t.TempDir()

	first, err := publishBackup(dir, func(w io.Writer) error {
		_, err := io.WriteString(w, "first")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := publishBackup(dir, func(w io.Writer) error {
		_, err := io.WriteString(w, "second")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	if first == second {
		t.Fatal("the second backup took the first one's name")
	}
	assertFileSays(t, first, "first")
	assertFileSays(t, second, "second")

	// Chronological order is what pruning relies on, and it has to hold across
	// the suffixed names too.
	archives := BackupFiles(dir)
	if len(archives) != 2 {
		t.Fatalf("found %d archives, want 2", len(archives))
	}
}

// Retention still counts whole archives only, and a partial left by a crash is
// eventually swept rather than kept forever.
func TestPruneKeepsTheNewestAndSweepsStalePartials(t *testing.T) {
	dir := t.TempDir()

	for i := 0; i < backupRetention+4; i++ {
		ext := ".zip"
		if i < backupRetention/2 {
			ext = ".tar.gz"
		}
		name := filepath.Join(dir, fmt.Sprintf("backpack-backup-202601%02d-000000%s", i+1, ext))
		if err := os.WriteFile(name, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	fresh := filepath.Join(dir, ".backpack-backup-fresh.partial")
	stale := filepath.Join(dir, ".backpack-backup-stale.partial")
	for _, p := range []string{fresh, stale} {
		if err := os.WriteFile(p, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * partialAge)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	pruneBackups(dir)

	archives := BackupFiles(dir)
	if len(archives) != backupRetention {
		t.Errorf("kept %d archives, want %d", len(archives), backupRetention)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("a long-abandoned partial was kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("a partial from a backup that may still be running was deleted")
	}
}

// --- helpers ---

var errWriterFull = errors.New("no space left on device")

// failAfter accepts limit writes and then fails, so that the failure lands on
// the footer and trailer rather than on the body.
type failAfter struct {
	limit int
	n     int
}

func (f *failAfter) Write(p []byte) (int, error) {
	f.n++
	if f.n > f.limit {
		return 0, errWriterFull
	}
	return len(p), nil
}

type archiveEntry struct {
	mode int64
	body string
}

func readArchive(t *testing.T, data []byte) map[string]archiveEntry {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("the archive is not a valid ZIP: %v", err)
	}

	entries := map[string]archiveEntry{}
	for _, entry := range zr.File {
		r, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatalf("reading %s: %v", entry.Name, err)
		}
		entries[strings.TrimSuffix(entry.Name, "/")] = archiveEntry{mode: int64(entry.Mode().Perm()), body: string(body)}
	}
	return entries
}

func writeTree(t *testing.T, root string, files map[string]os.FileMode) {
	t.Helper()
	for name, mode := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name+" contents"), mode); err != nil {
			t.Fatal(err)
		}
		// WriteFile respects the umask, so say the mode again.
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
}

func partials(t *testing.T, dir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, ".backpack-backup-*.partial"))
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

func assertFileSays(t *testing.T, path, want string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	if string(body) != want {
		t.Fatalf("%s holds %q, want %q", path, body, want)
	}
}

// The fleet's sealing key is never in the archive.
//
// It is the whole of what sealing the fleet passwords is worth: the registry
// beside it holds the root password of every managed server, and a backup is a
// thing people move — downloaded through the panel, sent through the bot, kept
// on a laptop. A key that travels in the same file is plaintext with extra
// steps.
func TestTheFleetKeyIsNotInTheBackup(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("iran.toml", "[server]\ntoken = \"x\"\n")
	write("nodes.json", `{"nodes":[{"name":"a","password_sealed":"enc:v1:AAAA"}]}`)
	write(fleetKeyName, "0123456789abcdef0123456789abcdef")

	var buf bytes.Buffer
	if err := writeBackupTree(&buf, dir); err != nil {
		t.Fatal(err)
	}

	entries := readArchive(t, buf.Bytes())
	for n := range entries {
		if filepath.Base(n) == fleetKeyName {
			t.Errorf("the archive carries %s, which makes sealing the fleet passwords "+
				"worth nothing", n)
		}
	}
	// And everything else is still there, or this test would pass on an empty
	// archive.
	var sawConfig, sawRegistry bool
	for n := range entries {
		switch filepath.Base(n) {
		case "iran.toml":
			sawConfig = true
		case "nodes.json":
			sawRegistry = true
		}
	}
	if !sawConfig || !sawRegistry {
		t.Error("the archive is missing the tunnel config or the server registry")
	}
}
