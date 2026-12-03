package assetfetch

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReleaseDownloadReportsBytesAndCompletion(t *testing.T) {
	t.Setenv("BP_INSTALL_DOWNLOAD_DIR", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "4")
		fmt.Fprint(w, "core")
	}))
	defer server.Close()
	type event struct {
		asset    string
		received int64
		total    int64
	}
	var events []event
	ctx := WithProgress(context.Background(), func(asset string, received, total int64) {
		events = append(events, event{asset, received, total})
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/releases/download/v1.0.0/core.zip", nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Do(server.Client(), req, 16)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err != nil || string(data) != "core" {
		t.Fatalf("body = %q, %v", data, err)
	}
	if len(events) < 3 || events[0] != (event{"core.zip", 0, 4}) ||
		events[len(events)-2] != (event{"core.zip", 4, 4}) || events[len(events)-1] != (event{}) {
		t.Fatalf("unexpected events: %+v", events)
	}
}
