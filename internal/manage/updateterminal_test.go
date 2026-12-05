package manage

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestTerminalUpdateOutcomes(t *testing.T) {
	checkErr := errors.New("could not reach GitHub")
	healthErr := errors.New("update failed health check")
	for _, test := range []struct {
		name  string
		apply func(updateReporter) (bool, error)
		want  []string
		omit  []string
		err   error
	}{
		{"success", func(r updateReporter) (bool, error) {
			r.enter(updateCheck, "")
			r.enter(updateDownload, "Downloading via direct...")
			r.transfer(1<<20, 1<<20)
			r.enter(updateVerify, "")
			r.log("Signature and checksum verified.")
			r.enter(updateSnapshot, "")
			r.log("Snapshot saved: pre-update-test")
			r.enter(updateInstall, "Installing v2.0.11...")
			r.enter(updateRestart, "")
			r.log("Restarted 1 tunnels (0 failed).")
			r.enter(updateHealth, "")
			r.enter(updateComplete, "Update complete — now running v2.0.11.")
			return true, nil
		}, []string{"1.0 MiB received", "Signature and checksum verified.", "pre-update-test", "Restarted 1 tunnels", "Update complete — now running v2.0.11."}, []string{"Update failed"}, nil},
		{"up to date", func(r updateReporter) (bool, error) {
			r.enter(updateCheck, "")
			r.log("Already up to date (v2.0.11).")
			return false, nil
		}, []string{"Already up to date"}, []string{"Installing v", "Update complete"}, nil},
		{"check failed", func(r updateReporter) (bool, error) {
			r.enter(updateCheck, "")
			return false, checkErr
		}, []string{"Check release", "Failed", "Update failed"}, []string{"Update complete"}, checkErr},
		{"rolled back", func(r updateReporter) (bool, error) {
			r.enter(updateHealth, "")
			r.log("Health check failed for: monitor")
			r.enter(updateRollback, "")
			r.enter(updateRestored, "")
			return false, healthErr
		}, []string{"Health check failed for: monitor", "Restored", "Previous build restored"}, []string{"Update complete"}, healthErr},
		{"rollback failed", func(r updateReporter) (bool, error) {
			r.enter(updateHealth, "")
			r.enter(updateRollback, "")
			return false, healthErr
		}, []string{"Rollback", "Failed", "Update failed"}, []string{"Previous build restored"}, healthErr},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			err := showTerminalUpdate(&out, func() int { return 64 }, test.apply)
			if !errors.Is(err, test.err) {
				t.Fatalf("unexpected error %v", err)
			}
			got := ctTerminalClean(out.String())
			for _, s := range test.want {
				if !strings.Contains(got, s) {
					t.Errorf("missing %q in %q", s, got)
				}
			}
			for _, s := range test.omit {
				if strings.Contains(got, s) {
					t.Errorf("unexpected %q in %q", s, got)
				}
			}
		})
	}
}

func TestUpdateTransferMeter(t *testing.T) {
	var observed []string
	meter := updateDownloadMeter{total: 4 << 20, transfer: func(received, total int64) {
		observed = append(observed, updateTransferDetail(received, total, 40))
	}}
	for range 2 {
		if _, err := meter.Write(make([]byte, 1<<20)); err != nil {
			t.Fatal(err)
		}
	}
	if len(observed) != 2 || !strings.Contains(observed[0], "25%") || !strings.Contains(observed[1], "50%") {
		t.Fatalf("unexpected transfer readings: %v", observed)
	}
	if got := updateTransferDetail(1<<20, -1, 20); got != "1.0 MiB received" {
		t.Fatalf("unexpected lengthless transfer: %q", got)
	}
}
