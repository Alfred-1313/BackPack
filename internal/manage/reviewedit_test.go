package manage

import (
	"net"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/manage/tunnelspec"
)

func TestPanelEditReviewRedactsCredentials(t *testing.T) {
	before := []byte("[server]\nmtu = 1200\ntoken = \"example-secret\"\n[helper]\nsettings = [\"old-secret\"]\n")
	after := []byte("[server]\nmtu = 1360\ntoken = \"new-secret\"\n[helper]\nsettings = [\"latest-secret\"]\n")
	changes, err := tunnelspec.Changes(before, after)
	if err != nil || len(changes) != 3 {
		t.Fatalf("changes: %v %v", changes, err)
	}
	for _, c := range changes {
		if strings.Contains(c.Before+c.After, "secret") {
			t.Fatalf("credential in preview: %s", c.Field)
		}
		if c.Field == "server.mtu" && (c.Before != "1200" || c.After != "1360") {
			t.Fatalf("invalid MTU preview: %+v", c)
		}
	}
}

func TestPanelQuickAddPortKeepsMappingsAndRefusesDuplicates(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	l.Close()
	s := TunnelSpec{Role: "server", Transport: "tcp", BindAddr: "127.0.0.1:443", Ports: []string{"12345=80"}}
	edit := TunnelEdit{AddPorts: "127.0.0.1:" + port + "=8080"}
	if changed, err := edit.editPorts(&s); !changed || err != nil || len(s.Ports) != 2 || s.Ports[0] != "12345=80" {
		t.Fatalf("ports: %v %v", s.Ports, err)
	}
	if _, err := edit.editPorts(&s); err == nil {
		t.Fatal("duplicate port accepted")
	}
}
