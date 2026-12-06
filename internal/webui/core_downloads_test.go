package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/backpack/backpack/internal/control"
)

func TestCoreDownloadEndpointReturnsProgressAndStopsOnlyItsOwnJobs(t *testing.T) {
	srv := &server{jobs: control.NewJobs()}
	ready := make(chan struct{})
	job, err := srv.jobs.StartGrouped(t.Context(), coreDownloadsKind, "Missing cores", coreInstallGroup, func(ctx context.Context, p *control.Progress) (any, error) {
		p.Snapshot(map[string]any{"items": []string{"pending"}})
		p.Download("test.tar.gz", 10, 20)
		close(ready)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	<-ready
	request := func(method, query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		srv.handleCoreDownloads(w, httptest.NewRequest(method, "/api/cores/download"+query, nil))
		return w
	}
	w := request(http.MethodGet, "")
	var snapshot control.Job
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &snapshot) != nil || snapshot.Result == nil || snapshot.Download.Received != 10 {
		t.Fatal("active download progress was not returned", w.Body.String())
	}
	if w := request(http.MethodPost, ""); w.Code != http.StatusConflict {
		t.Fatal("a duplicate Download all request was accepted", w.Code)
	}
	other, _ := srv.jobs.Start(t.Context(), "unrelated", "", func(ctx context.Context, p *control.Progress) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	t.Cleanup(func() { srv.jobs.Cancel(other.ID) })
	if w := request(http.MethodDelete, "?id="+other.ID); w.Code != http.StatusNotFound {
		t.Fatal("core download cancellation accepted another job kind")
	}
	if w := request(http.MethodDelete, "?id="+job.ID); w.Code != http.StatusOK {
		t.Fatal("could not stop the core downloads")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if result, _ := srv.jobs.Get(job.ID); result.State == control.Cancelled {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("core download did not stop")
}
