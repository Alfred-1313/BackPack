package daggerconnect

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/backpack/backpack/config"
)

func TestDaggerPeerGuardRulesAreScoped(t *testing.T) {
	for _, sample := range []struct{ flavor, host, family string }{
		{"tcp", "192.0.2.3", "ip"}, {"dc6", "2001:db8::3", "ip6"},
	} {
		c := config.DaggerConfig{Flavor: sample.flavor, KharejIP: sample.host, Port: 45589}
		rules, err := peerGuardRules("guard-qa", c, true)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(rules, "delete table inet "+peerGuardTable("guard-qa")+"\n") ||
			!strings.Contains(rules, sample.family+" saddr "+sample.host) ||
			strings.Contains(rules, "flush ruleset") || strings.Contains(rules, "dport 443 ") {
			t.Fatal("the peer rule must be limited to this transport's tunnel port")
		}
	}
	_, err := peerGuardRules("qa", config.DaggerConfig{Flavor: "tcp", KharejIP: "192.0.2.3; flush ruleset", Port: 45589}, false)
	if err == nil {
		t.Fatal("accepted a non-IP peer")
	}
}

func TestDaggerPeerIngressCoversRawLanesAndLeavesOtherProtocolsAlone(t *testing.T) {
	for _, flavor := range []string{"tcp", "dc6", "http", "https", "ws", "wss", "xhttp", "xhttps"} {
		ports := IngressPorts(flavor, 45000)
		if len(ports) != 1 || len(ports["tcp"]) != 1 || ports["tcp"][0] != 45000 {
			t.Fatalf("%s must reserve only its TCP listener", flavor)
		}
	}
	for _, base := range []uint16{45000, 65530} {
		for _, flavor := range []string{"quantum", "quantum-gaming", "nova", "quantum+"} {
			ports := IngressPorts(flavor, base)
			if flavor == "quantum+" {
				if len(ports["tcp"]) != 1 || len(ports["udp"]) != 2 {
					t.Fatal("missing Quantum+ knock or TCP lane")
				}
			} else if len(ports["tcp"]) < 256 || len(ports["udp"]) != 0 {
				t.Fatal("missing raw TCP ports or lane")
			}
			for _, list := range ports {
				for _, port := range list {
					if port == 0 {
						t.Fatal("port zero is not a listener")
					}
				}
			}
			rules, err := peerGuardRules("guard-qa", config.DaggerConfig{Flavor: flavor, KharejIP: "192.0.2.3", Port: base}, false)
			if err != nil || !strings.Contains(rules, "ip saddr 192.0.2.3 tcp dport") {
				t.Fatal("raw lane was not restricted")
			}
		}
	}
}

func TestDaggerPeerGuardBlocksTheOldSource(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("the kernel firewall fixture requires an isolated Linux guest")
	}
	c := config.DaggerConfig{Role: "server", Flavor: "tcp", KharejIP: "198.18.92.3", Port: 45589}
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("ip", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v: %s", args, err, out)
		}
	}
	for i, peer := range []string{"198.18.92.2", "198.18.92.3"} {
		ns := fmt.Sprintf("dguard%d", i)
		root, far := fmt.Sprintf("dgroot%d", i), fmt.Sprintf("dgpeer%d", i)
		run("netns", "add", ns)
		t.Cleanup(func() {
			_ = exec.Command("ip", "netns", "del", ns).Run()
			_ = exec.Command("ip", "link", "del", root).Run()
		})
		run("link", "add", root, "type", "veth", "peer", "name", far)
		run("link", "set", far, "netns", ns)
		run("addr", "add", fmt.Sprintf("198.18.92.%d/32", 10+i), "dev", root)
		run("link", "set", root, "up")
		run("route", "add", peer+"/32", "dev", root)
		run("-n", ns, "addr", "add", peer+"/32", "dev", far)
		run("-n", ns, "link", "set", far, "up")
		run("-n", ns, "link", "set", "lo", "up")
		run("-n", ns, "route", "add", fmt.Sprintf("198.18.92.%d/32", 10+i), "dev", far)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	stop, err := restrictPeer(ctx, "guard-qa", c)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	listener, err := net.Listen("tcp4", fmt.Sprintf(":%d", c.Port))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	self, _ := os.Executable()
	for i := 0; i < 2; i++ {
		cmd := exec.CommandContext(ctx, "ip", "netns", "exec", fmt.Sprintf("dguard%d", i), self, "-test.run=^TestDaggerGuardClient$")
		cmd.Env = append(os.Environ(), fmt.Sprintf("DAGGER_GUARD_TARGET=198.18.92.%d:%d", 10+i, c.Port))
		if out, err := cmd.CombinedOutput(); (err == nil) != (i == 1) {
			t.Fatalf("source %d unexpected guard result: %v %s", i, err, out)
		}
	}
}

func TestDaggerGuardClient(t *testing.T) {
	addr := os.Getenv("DAGGER_GUARD_TARGET")
	if addr == "" {
		t.Skip("called inside the kernel fixture")
	}
	conn, err := net.DialTimeout("tcp4", addr, 650*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}
