package health

import (
	"github.com/backpack/backpack/internal/enginectl"
	"github.com/backpack/backpack/internal/manage/core"
	"testing"
)

func TestLiveGREPeerWinsBeforeFirstSnapshot(t *testing.T) {
	tun := core.Tunnel{Name: t.Name(), Transport: "l3/gre"}
	if online, known := observeLiveLayer3(tun, enginectl.Status{Connected: true, Peer: "192.0.2.5"}); !online || !known {
		t.Fatal("current GRE peer was not detected until the next snapshot")
	}
	if online, _ := observeLiveLayer3(tun, enginectl.Status{}); online {
		t.Fatal("a disconnected live GRE engine reused a stale peer")
	}
}
