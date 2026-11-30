package manage

import (
	"context"
	"testing"
)

func TestConnTestDeviceComesFromItsOwnConfiguration(t *testing.T) {
	for _, tc := range []struct{ config, want string }{{"DEV=bpo1234\nKEY=private\n", "bpo1234"}, {"DEV=eth0\n", ""}, {"DEV=../../eth0\n", ""}, {"DEV=bpo123;echo bad\n", ""}} {
		got, err := ctOmniDeviceFromConfig(tc.config)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("config %q: %q %v", tc.config, got, err)
		}
	}
}

func TestConnTestDeviceBindingCannotFallBackToAnotherRoute(t *testing.T) {
	listener := ctTestListener("bpct-missing")
	l, err := listener.Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err == nil {
		l.Close()
		t.Fatal("ignored a missing test interface")
	}
}
