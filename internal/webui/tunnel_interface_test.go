package webui

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage"
)

func TestNativeTunnelAPIReportsItsConfiguredTunnelInterface(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("requires isolated tunnel configuration fixtures")
	}
	for _, tc := range []struct{ carrier, device, want string }{
		{"gre", "bp17", "bp17"}, {"ip6gre", "gre-v6", "gre-v6"},
		{"gretap", "bp-tap7", "bp-tap7"}, {"l2tpv3", "bp-l2tp3", "bp-l2tp3"},
		{"xdi", "bp-xdi1", "bp-xdi1"}, {"gre", "", "bp0"},
	} {
		t.Run(tc.carrier+"-"+tc.device, func(t *testing.T) {
			name := "qa-card-interface"
			file := app.ConfigPath(name)
			if _, err := os.Lstat(file); !os.IsNotExist(err) {
				t.Fatal("fixture already exists")
			}
			body := fmt.Sprintf("[l3]\nmode = 'dial'\ncarrier = %q\niface = %q\n[client]\ninterface = 'eth0'\n", tc.carrier, tc.device)
			if err := os.WriteFile(file, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Remove(file) })
			info := tunnelInfo(manage.Tunnel{Name: name, Role: "iran", Transport: "l3/" + tc.carrier}, manage.Health{State: "stopped"}, nil, nil)
			raw, err := json.Marshal(info)
			if err != nil {
				t.Fatal(err)
			}
			var api map[string]any
			if err := json.Unmarshal(raw, &api); err != nil {
				t.Fatal(err)
			}
			if api["interface"] != tc.want {
				t.Fatalf("wrong tunnel interface in API: %s", raw)
			}
			if api["transport"] != "l3/"+tc.carrier {
				t.Fatal("the interface replaced the transport identity")
			}
		})
	}
}
