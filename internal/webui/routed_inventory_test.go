package webui

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/backpack/backpack/internal/omni"
)

func TestRoutedInventoryIncludesEveryOmniCarrierAndBothGOSTVersions(t *testing.T) {
	config, services := fstest.MapFS{}, fstest.MapFS{}
	for _, option := range omni.Options() {
		mode := option["value"]
		dir := "omnitunnel/inst/" + mode + "/"
		config[dir+"instance.conf"] = &fstest.MapFile{Data: fmt.Appendf(nil,
			"TYPE=%s\nROLE=client\nPEER_IP=192.0.2.20\nPORT=4096\nPEER_ADDR=10.10.0.2\nKEY=private-probe-key\n", mode)}
		config[dir+"pf.conf"] = &fstest.MapFile{Data: []byte("tcp:8080:90\nudp:8080:90\ntcp:9090\n")}
		config[dir+"mux.conf"] = &fstest.MapFile{Data: []byte("1443:127.0.0.1:8443\n")}
		services[omni.ServiceName(mode)] = &fstest.MapFile{}
	}
	config["omnitunnel/inst/bpct0123456789ab/instance.conf"] = config["omnitunnel/inst/gre/instance.conf"]
	config["omnitunnel/inst/half-setup/instance.conf"] = config["omnitunnel/inst/gre/instance.conf"]
	services[omni.ServiceName("bpct0123456789ab")] = &fstest.MapFile{}
	config["gost-direct/v2/gost.json"] = &fstest.MapFile{Data: []byte(`{"ServeNodes":["tcp://0.0.0.0:6000/127.0.0.1:8080"],"ChainNodes":["relay+tls://backpack:private-v2@192.0.2.21:5000?secure=true"]}`)}
	config["gost-direct/v3/gost.json"] = &fstest.MapFile{Data: []byte(`{"services":[{"addr":"0.0.0.0:5000","handler":{"auth":{"password":"private-v3"}}}]}`)}
	services["bp-gost-direct-v2.service"] = &fstest.MapFile{Data: []byte("[Service]\nCPUWeight=50\n")}
	services["bp-gost-direct-v3.service"] = &fstest.MapFile{Data: []byte("[Service]\nCPUWeight=200\n")}
	services[omni.ServiceName("udp")+".d/backpack-tuning.conf"] = &fstest.MapFile{Data: []byte("[Service]\nExecStartPost=/sbin/ip link set dev bpo-udp txqueuelen 256\n")}
	config["omnitunnel/inst/gre/panel-settings.json"] = &fstest.MapFile{Data: []byte(`{"preset":"aggressive"}`)}

	inventory := routedInventory(config, services)
	if got, want := len(inventory), len(omni.Options())+3; got != want {
		t.Fatalf("got %d inventory entries, want %d", got, want)
	}
	rows := appendRoutedTunnels([]TunnelInfo{{Name: "gre", Transport: "l3/gre"}}, inventory, func(args ...string) (string, error) {
		return "Id=backpack-omni-gre.service\nActiveState=active\n\nId=bp-gost-direct-v2.service\nActiveState=inactive\n\nId=bp-gost-direct-v3.service\nActiveState=failed\n", nil
	}, func([]string) map[string]time.Time { return nil })
	byMode := make(map[string]TunnelInfo, len(rows))
	for _, row := range rows {
		if row.Name == "half-setup" {
			if row.State != "unregistered" || !row.CanRoutedSetup {
				t.Errorf("restored OmniTunnel should still offer Setup: %+v", row)
			}
			continue
		}
		byMode[row.Transport] = row
	}
	for _, option := range omni.Options() {
		id := "omni-" + option["value"]
		row := byMode[id]
		if row.Name != option["value"] || row.Role != "iran" || row.Direction != option["direction"] {
			t.Errorf("%s was not discovered correctly: %+v", id, row)
		}
		wantProxy := option["value"] != "hysteria" && option["value"] != "reverse-mux"
		if row.MTProxy != wantProxy || (option["mtproxy"] == "native") != wantProxy {
			t.Errorf("%s exposes a different MTProxy capability in Add and Tunnels", id)
		}
	}
	gre := byMode["omni-gre"]
	if gre.State != "running" || gre.PeerIP != "192.0.2.20" || gre.TunnelPort != "" || gre.Ports != "8080, 9090" || byMode["l3/gre"].Name != gre.Name || gre.RoutedID == "" {
		t.Errorf("unexpected GRE rows: %+v, %+v", gre, byMode["l3/gre"])
	}
	if mux := byMode["omni-reverse-mux"]; mux.Ports != "1443" {
		t.Errorf("missing Reverse Mux forwards: %+v", mux)
	}
	if v2 := byMode["gost-direct-v2"]; v2.State != "stopped" || v2.PeerIP != "192.0.2.21" || v2.TunnelPort != "5000" || v2.Ports != "6000" || v2.Preset != "Balance" {
		t.Errorf("unexpected GOST 2 row: %+v", v2)
	}
	if v3 := byMode["gost-direct"]; v3.State != "offline" || v3.Role != "kharej" || v3.TunnelPort != "5000" || v3.Preset != "Aggressive" {
		t.Errorf("unexpected GOST 3 row: %+v", v3)
	}
	if gre.Preset != "Aggressive" || byMode["omni-udp"].Preset != "Balance" {
		t.Fatal("routed cards lost the saved GRE preset or applied UDP tuning")
	}
	body, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(body), "private-") {
		t.Fatalf("inventory exposed private config data: %v", err)
	}
	delete(config, "omnitunnel/inst/gre/instance.conf")
	if got := len(routedInventory(config, services)); got != len(inventory)-1 {
		t.Fatalf("deleted tunnel remained in inventory: %d", got)
	}
}

func TestRoutedInterfaceTrafficIsReadFromTheManagedDevice(t *testing.T) {
	fsys := fstest.MapFS{
		"bpo-test/statistics/rx_bytes": {Data: []byte("128\n")},
		"bpo-test/statistics/tx_bytes": {Data: []byte("256\n")},
	}
	if rx, tx, ok := routedInterfaceTraffic(fsys, "bpo-test"); !ok || rx != 128 || tx != 256 {
		t.Fatalf("unexpected counters: %d %d %v", rx, tx, ok)
	}
	if _, _, ok := routedInterfaceTraffic(fsys, "../bpo-test"); ok {
		t.Fatal("read an interface outside the managed device names")
	}
}

func TestRoutedUnitStatesAndLogSelector(t *testing.T) {
	units := []string{"backpack-omni-gre.service", "bp-gost-direct-forward.service"}
	want := append([]string{"show", "--property=Id,ActiveState", "--"}, units...)
	states := routedUnitStates(units, func(args ...string) (string, error) {
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("systemctl args %v, want %v", args, want)
		}
		return "ActiveState=active\nId=backpack-omni-gre.service\n\nId=bp-gost-direct-forward.service\nActiveState=inactive\n", nil
	})
	if states[units[0]] != "active" || states[units[1]] != "inactive" {
		t.Fatal(states)
	}
	if got, ok := routedLogUnit("routed:backpack-omni-gre"); !ok || got != units[0] {
		t.Fatalf("log unit = %q, %v", got, ok)
	}
	for _, id := range []string{"gre", "routed:sshd", "routed:backpack-omni-../test", "routed:bp-gost-direct-"} {
		if _, ok := routedLogUnit(id); ok {
			t.Errorf("accepted %q as a routed log selector", id)
		}
	}
	var empty fstest.MapFS
	var files fs.FS = empty
	if rows := routedInventory(files, files); len(rows) != 0 {
		t.Fatal(rows)
	}
}
