package webui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNetSpeedRestorePreservesPreviousTCPDefaults(t *testing.T) {
	dir := t.TempDir()
	conf, legacy := filepath.Join(dir, "tcp.conf"), filepath.Join(dir, "sysctl.conf")
	original := "# Keep me\nnet.ipv4.ip_forward=1\n  -net/ipv4/tcp_congestion_control = cubic\nnet.core.default_qdisc=fq_codel\n"
	if err := os.WriteFile(legacy, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	initial := netSpeedTCPDefaults{"cubic", "fq_codel"}
	active := netSpeedTCPDefaults{"bbr", "cake"}
	live := initial
	write := func(key, value string) error {
		switch key {
		case netSpeedTCPKey:
			live.Algorithm = value
		case netSpeedQueueKey:
			live.Queue = value
		default:
			t.Fatalf("unexpected setting: %s", key)
		}
		return nil
	}
	if err := commitNetSpeedTCP(conf, legacy, live, active, &initial, write); err != nil || live != active {
		t.Fatalf("activate: live=%+v err=%v", live, err)
	}
	data, err := os.ReadFile(conf)
	if err != nil {
		t.Fatal(err)
	}
	restore := netSpeedTCPRestore(string(data), "", nil, live)
	if restore.Source != "saved" || restore.netSpeedTCPDefaults != initial {
		t.Fatalf("incorrect restore plan: %+v", restore)
	}
	if err := commitNetSpeedTCP(conf, legacy, live, restore.netSpeedTCPDefaults, nil, write); err != nil || live != initial {
		t.Fatalf("restore: live=%+v err=%v", live, err)
	}
	data, err = os.ReadFile(conf)
	if err != nil {
		t.Fatal(err)
	}
	if next := netSpeedTCPRestore(string(data), "", nil, live); next.Source != "restored" || next.netSpeedTCPDefaults != initial {
		t.Fatalf("repeating reset would change defaults: %+v", next)
	}
	if data, err := os.ReadFile(legacy); err != nil || string(data) != "# Keep me\nnet.ipv4.ip_forward=1\n" {
		t.Fatalf("unrelated sysctl settings were changed: %s, %v", data, err)
	}
}

func TestNetSpeedRestoreWithoutSnapshotUsesKernelDefaults(t *testing.T) {
	restore := netSpeedTCPRestore("", "CONFIG_DEFAULT_TCP_CONG=\"cubic\"\n# CONFIG_NET_SCH_DEFAULT is not set\n",
		[]string{"bbr", "cubic", "reno"}, netSpeedTCPDefaults{"bbr", "cake"})
	if restore.Source != "kernel" || restore.Algorithm != "cubic" || restore.Queue != "pfifo_fast" {
		t.Fatalf("bad defaults: %+v", restore)
	}
}

func TestNetSpeedRestoreRevertsOnPersistenceError(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "sysctl.conf")
	original := netSpeedTCPKey + "=bbr\n"
	if err := os.WriteFile(legacy, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	live := map[string]string{netSpeedTCPKey: "bbr", netSpeedQueueKey: "cake"}
	write := func(key, value string) error { live[key] = value; return nil }
	// A directory cannot be replaced by the managed configuration file.
	err := commitNetSpeedTCP(dir, legacy, netSpeedTCPDefaults{"bbr", "cake"}, netSpeedTCPDefaults{"cubic", "fq"}, nil, write)
	if err == nil || live[netSpeedTCPKey] != "bbr" || live[netSpeedQueueKey] != "cake" {
		t.Fatalf("persistence error left partial live defaults: %v (%v)", live, err)
	}
	if saved, err := os.ReadFile(legacy); err != nil || string(saved) != original {
		t.Fatalf("persistence error left a modified sysctl.conf: %s, %v", saved, err)
	}
	write = func(key, value string) error {
		if key == netSpeedQueueKey && value == "fq" {
			return errors.New("unsupported queue")
		}
		live[key] = value
		return nil
	}
	err = commitNetSpeedTCP(filepath.Join(dir, "new.conf"), legacy, netSpeedTCPDefaults{"bbr", "cake"}, netSpeedTCPDefaults{"cubic", "fq"}, nil, write)
	if err == nil || !strings.Contains(err.Error(), "unsupported queue") || live[netSpeedTCPKey] != "bbr" {
		t.Fatalf("rejected queue was not rolled back: %v (%v)", live, err)
	}
}
