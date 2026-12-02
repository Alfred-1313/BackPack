package webui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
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
	script, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	order := regexp.MustCompile(`(?m)^report_order=\(([^)]+)\)`).FindSubmatch(script)
	labels := regexp.MustCompile(`(?s)declare -A report_names=\((.*?)\n\)`).FindSubmatch(script)
	if len(order) != 2 || len(labels) != 2 {
		t.Fatal("installer core catalog could not be read")
	}
	ids := strings.Fields(string(order[1]))
	if len(ids) != len(options.Cores) {
		t.Fatalf("installer has %d cores, health inventory has %d", len(ids), len(options.Cores))
	}
	remaining := options.Cores
	for _, id := range ids {
		entry := regexp.MustCompile(`\[` + regexp.QuoteMeta(id) + `\]=('([^']+)'|([^\s]+))`).FindSubmatch(labels[1])
		if len(entry) == 0 {
			t.Fatalf("installer label missing for %s", id)
		}
		name := string(entry[2]) + string(entry[3])
		if _, ok := remaining[name]; !ok {
			t.Errorf("installer core %s is missing or duplicated in the health inventory", name)
		}
		delete(remaining, name)
	}
}
