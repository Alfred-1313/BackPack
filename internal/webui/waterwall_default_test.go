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
	if options.Protocol != waterwall.DefaultProtocol {
		t.Fatalf("panel default %d differs from permanent core default %d", options.Protocol, waterwall.DefaultProtocol)
	}
}
