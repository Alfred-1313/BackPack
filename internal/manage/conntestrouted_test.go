package manage

import (
	"context"
	"strings"
	"testing"

	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/omni"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/tunnel/l3"
)

func TestConnectionTestCoversEveryPanelTransport(t *testing.T) {
	tested := make(map[string]bool)
	add := func(kind, transport string) {
		key := kind + "/" + transport
		if tested[key] {
			t.Errorf("duplicate Connection Test case for %s", key)
		}
		tested[key] = true
	}
	for _, transport := range connTestReverse {
		add("reverse", transport)
	}
	for _, transport := range connTestDirect {
		add("direct", transport)
	}
	for _, c := range ctExtraCases() {
		add(c.kind, c.tr)
	}
	for _, c := range ctDaggerCases() {
		add(c.kind, c.tr)
	}

	assertTest := func(kind, transport string) {
		key := kind + "/" + transport
		if !tested[key] {
			t.Errorf("Add a tunnel offers %s but Connection Test does not", key)
		}
	}
	for _, family := range TransportFamilies() {
		for _, option := range family.Entries {
			assertTest("reverse", option.Value)
		}
	}
	for _, option := range PanelDirectCarriers() {
		assertTest("direct", option["value"])
	}
	for _, option := range BackhaulOptions() {
		assertTest(option.Direction, option.ID)
	}
	for _, option := range omni.Options() {
		assertTest(option["direction"], ctOmniPrefix+option["value"])
	}
	for _, option := range DaggerOptions() {
		if option.Value == "tun" {
			for _, profile := range []string{"tcp", "udp", "icmp", "gre", "ipip", "bip"} {
				assertTest(option.Direction, ctDaggerTUNPrefix+profile)
			}
			continue
		}
		assertTest(option.Direction, ctDaggerPrefix+option.Value)
	}
	for _, mode := range pengutunnel.Options() {
		assertTest("direct", pengutunnel.Prefix+"direct-"+mode.ID)
		if !mode.IPX && !mode.Dualway {
			assertTest("reverse", pengutunnel.Prefix+"reverse-"+mode.ID)
		}
	}
	for _, protocol := range []string{"tcp", "udp", "ws", "wss"} {
		assertTest("reverse", ctEasyTierPrefix+"reverse-"+protocol)
		if protocol == "tcp" {
			assertTest("direct", l3.CarrierEasyTier)
		} else {
			assertTest("direct", ctEasyTierPrefix+"direct-"+protocol)
		}
	}
	assertTest(matrix.Direct, matrix.DirectID)
	assertTest(matrix.Reverse, matrix.ReverseID)
	assertTest("direct", ctGostDirect)
	assertTest("direct", "gost-direct-v2")
}

func TestOmniGREHasItsOwnDirectConnectionTest(t *testing.T) {
	_, err := ConnTestSelection("direct", "latency", ConnTestProtocols{Direct: []string{"gre", "omni-gre"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ctExtraCases() {
		if c.tr == "omni-gre" && c.kind == "direct" && c.extra {
			return
		}
	}
	t.Fatal("omni-gre must use the OmniTunnel helper test")
}

func TestConnectionTestRoutedLinksMirrorTheKernelSettings(t *testing.T) {
	for _, carrier := range []string{l3.CarrierGRETAP, l3.CarrierL2TPv3} {
		t.Run(carrier, func(t *testing.T) {
			test := &ConnTestIran{}
			c := &connTestCase{kind: "direct", tr: carrier, name: "ct-routed-test"}
			if err := test.startPortlessCase(c, 2, carrier, "192.0.2.10", PresetTurbo); err != nil {
				t.Fatal(err)
			}
			peer := MirrorForPeer(c.link)
			if peer.Carrier != carrier || peer.ServerAddr != "192.0.2.10" ||
				peer.Side != "kharej" || peer.TunnelPort != "" || peer.Token != "" ||
				peer.LocalIP != c.l3.PeerIP+"/30" || peer.PeerIP != hostOf(c.l3.LocalIP) {
				t.Fatalf("unexpected %s peer settings", carrier)
			}
			if carrier == l3.CarrierGRETAP && (c.l3.GREKey == 0 || peer.GREKey != c.l3.GREKey) {
				t.Fatal("GRETAP key must match on both sides")
			}
			if carrier == l3.CarrierL2TPv3 {
				far, err := peer.ToNewDirectTunnel().spec()
				if err != nil || !c.l3.L2TPVortex || !far.L2TPVortex {
					t.Fatalf("both Connection Test engines must use VortexL2: %v", err)
				}
			}
			if carrier == l3.CarrierL2TPv3 &&
				(c.l3.L2TPTunnelID == 0 || c.l3.L2TPPeerTunnelID == 0 ||
					peer.L2TPTunnelID != c.l3.L2TPPeerTunnelID || peer.L2TPPeerTunnelID != c.l3.L2TPTunnelID ||
					peer.L2TPSessionID != c.l3.L2TPPeerSessionID || peer.L2TPPeerSessionID != c.l3.L2TPSessionID) {
				t.Fatal("L2TPv3 tunnel and session IDs must swap at the peer")
			}
		})
	}
}

func TestEnsureRoutedKernelModulesInstallsExtraWhenMissing(t *testing.T) {
	prevCheck, prevInstall := kernelModuleCheck, kernelModulesInstaller
	defer func() {
		kernelModuleCheck, kernelModulesInstaller = prevCheck, prevInstall
	}()

	present := map[string]bool{"l2tp_netlink": false, "l2tp_ip": false, "l2tp_eth": false, "gre": true, "ip_gre": true}
	installCalls := 0
	kernelModuleCheck = func(mod string) bool { return present[mod] }
	kernelModulesInstaller = func(context.Context) error {
		installCalls++
		present["l2tp_netlink"], present["l2tp_ip"], present["l2tp_eth"] = true, true, true
		return nil
	}

	if err := ensureRoutedKernelModules(context.Background(), l3.CarrierGRETAP); err != nil {
		t.Fatalf("GRETAP with modules present failed: %v", err)
	}
	if installCalls != 0 {
		t.Fatalf("expected 0 installer calls when modules present, got %d", installCalls)
	}

	if err := ensureRoutedKernelModules(context.Background(), l3.CarrierL2TPv3); err != nil {
		t.Fatalf("L2TPv3 should succeed after extra kernel modules install: %v", err)
	}
	if installCalls != 1 {
		t.Fatalf("expected 1 installer call for missing L2TPv3 modules, got %d", installCalls)
	}

	present["l2tp_ip"] = false
	kernelModulesInstaller = func(context.Context) error { return nil }
	err := ensureRoutedKernelModules(context.Background(), l3.CarrierL2TPv3)
	if err == nil || !strings.Contains(err.Error(), "l2tp_ip") || !strings.Contains(err.Error(), "L2TPv3") {
		t.Fatalf("expected actionable missing module error, got: %v", err)
	}
}

func TestConnTestEZTunnelSkipsUnsupportedFamilyAndMirageCleanly(t *testing.T) {
	reverse, direct := connTestReverse, connTestDirect
	connTestReverse, connTestDirect = nil, nil
	defer func() { connTestReverse, connTestDirect = reverse, direct }()

	s, _, err := StartConnTestIran(ConnTestOptions{
		Host:            "127.0.0.1",
		ExtraTransports: true,
		protocols: ConnTestProtocols{
			Reverse: []string{"eztunnel-tcp6"},
			Direct:  []string{"eztunnel-tcp6", "eztunnel-mirage"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	for _, c := range s.cases {
		if c.failure != "" {
			t.Errorf("%s/%s should skip cleanly without setup failure, got %q: %s", c.kind, c.tr, c.failure, c.skip)
		}
		if c.skip == "" {
			t.Errorf("%s/%s should be skipped on IPv4/Mirage without manual config", c.kind, c.tr)
		}
	}
}
