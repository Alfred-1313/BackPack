package webui

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestTunnelOptionsReportsInstalledCores(t *testing.T) {
	w := httptest.NewRecorder()
	(&server{}).handleTunnelOptions(w, httptest.NewRequest("GET", "/api/tunnel/options", nil))
	var options struct {
		Cores map[string]bool `json:"cores"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &options); err != nil {
		t.Fatal(err)
	}
	if !options.Cores["BackPack"] {
		t.Fatal("the running BackPack core must always be available")
	}
	for _, name := range []string{"Backhaul", "WaterWall", "DaggerConnect", "PenguTunnel", "Pahlavi", "Paqet", "UDP Padder", "OmniTunnel", "Easy-Mesh v2", "Matrix (Tinc)", "sing-box", "GOST 3", "GOST 2", "Xray", "NaiveProxy"} {
		if _, ok := options.Cores[name]; !ok {
			t.Errorf("the options response omitted the installation state of %s", name)
		}
	}
}
