package webui

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/backpack/backpack/internal/waterwall"
)

func TestPanelWaterWallDefaultMatchesCore(t *testing.T) {
	w := httptest.NewRecorder()
	(&server{}).handleTunnelOptions(w, httptest.NewRequest("GET", "/api/tunnel/options", nil))
	var options struct {
		Protocol int `json:"waterwallProtocolDefault"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &options); err != nil {
		t.Fatal(err)
	}
	if options.Protocol != 17 || options.Protocol != waterwall.SetupDefaultProtocol {
		t.Fatalf("panel default %d differs from the new tunnel default (17)", options.Protocol)
	}
}
