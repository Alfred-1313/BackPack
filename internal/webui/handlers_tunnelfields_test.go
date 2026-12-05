package webui

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestTunnelNameTakenCoversEveryStorageLayout(t *testing.T) {
	config, services := t.TempDir(), t.TempDir()
	paths := map[string]string{
		"native":   filepath.Join(config, "native.toml"),
		"reserved": filepath.Join(services, "backpack-reserved.service"),
		"omni":     filepath.Join(config, "omnitunnel", "inst", "omni", "instance.conf"),
		"gost":     filepath.Join(config, "gost-direct", "gost", "gost.json"),
	}
	for name, file := range paths {
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		if !tunnelNameTaken(config, services, name) {
			t.Errorf("%s was not reserved", name)
		}
	}
	for _, name := range []string{"new", ".", "..", "../omni"} {
		if tunnelNameTaken(config, services, name) {
			t.Errorf("%q was unexpectedly reserved", name)
		}
	}
}

func TestRoutedPortReservationsKeepTheConfiguredProtocols(t *testing.T) {
	config := fstest.MapFS{
		"omnitunnel/inst/a/instance.conf": {Data: []byte("TYPE=gre\nROLE=client\nPEER_IP=192.0.2.1\n")},
		"omnitunnel/inst/a/pf.conf":       {Data: []byte("tcp:8080:80\nudp:8081:81\n")},
		"omnitunnel/inst/b/instance.conf": {Data: []byte("TYPE=reverse-mux\nROLE=client\nPEER_IP=192.0.2.2\n")},
		"omnitunnel/inst/b/mux.conf":      {Data: []byte("8443:127.0.0.1:443\n")},
	}
	services := fstest.MapFS{"backpack-omni-a.service": {}, "backpack-omni-b.service": {}}
	if got := routedPortReservations(config, services, ""); got != "tcp:8080,udp:8081,tcp:8443" {
		t.Fatalf("unexpected routed port reservations %q", got)
	}
	if got := routedPortReservations(config, services, "routed:backpack-omni-a"); got != "tcp:8443" {
		t.Fatalf("the edited tunnel must not reserve its own ports: %q", got)
	}
}
