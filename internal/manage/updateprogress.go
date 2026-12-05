package manage

type updateStep string

const (
	updateCheck    updateStep = "Check release"
	updateDownload updateStep = "Download"
	updateVerify   updateStep = "Verify release"
	updateSnapshot updateStep = "Restore point"
	updateInstall  updateStep = "Install"
	updateRestart  updateStep = "Restart services"
	updateHealth   updateStep = "Health check"
	updateRollback updateStep = "Rollback"
	updateComplete updateStep = "Update complete"
	updateRestored updateStep = "Previous build restored"
)

// The updater keeps its line-by-line logging for existing callers. The terminal
// uses the same messages plus structured phase and byte-count events.
type updateReporter struct {
	log      func(string)
	phase    func(updateStep, string)
	transfer func(received, total int64)
}

func (r updateReporter) enter(step updateStep, message string) {
	if r.phase != nil {
		r.phase(step, message)
	} else if message != "" {
		r.log(message)
	}
}

type updateDownloadMeter struct {
	total, received int64
	transfer        func(received, total int64)
}

func (m *updateDownloadMeter) Write(p []byte) (int, error) {
	m.received += int64(len(p))
	m.transfer(m.received, m.total)
	return len(p), nil
}
