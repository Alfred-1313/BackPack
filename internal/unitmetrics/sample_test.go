package unitmetrics

import (
	"strings"
	"testing"
)

const service = "Id=backpack-TEST.service\nIPAccounting=yes\nActiveState=active\nInvocationID=one\nIPIngressBytes=123\nIPEgressBytes=456\n"
const socket = "0 0 [::ffff:192.0.2.1]:4262 [::ffff:203.0.113.1]:57128 ino:1 sk:123 cgroup:/system.slice/backpack-TEST.service <-> cubic rtt:23.6/1 bytes_received:100 bytes_acked:200\n"
const unit = "backpack-TEST.service"

func TestNoInventedTotals(t *testing.T) {
	for _, bad := range []string{"", strings.Replace(service, "yes", "no", 1), strings.Replace(service, "active", "inactive", 1), strings.Replace(service, "123", "18446744073709551615", 1), strings.Replace(service, "456", "[no data]", 1)} {
		if len(services(bad)) != 0 {
			t.Fatal(bad)
		}
	}
	s := services(strings.Replace(service, "123", "0", 1))[unit]
	if s.Source != "Service IP" || s.In != 0 || s.Out != 456 {
		t.Fatal(s)
	}
}
func TestReverseListener(t *testing.T) {
	targets := map[string]Target{unit: {Port: "4262", Peer: "203.0.113.1"}}
	data := socket + strings.Replace(socket, unit, "different.service", 1) + strings.Replace(socket, "4262", "8080", 1) + strings.Replace(socket, "203.0.113.1", "203.0.113.2", 1)
	for _, src := range []string{service, ""} {
		result := services(src)
		sockets(data, targets, result)
		s := result[unit]
		if s.RTT == nil || *s.RTT != 24 || s.Peer != "203.0.113.1" {
			t.Fatal(s)
		}
		if src == "" && (s.In != 100 || s.Out != 200 || s.Source != "Open TCP") {
			t.Fatal(s)
		}
		if src != "" && (s.In != 123 || s.Out != 456 || s.Source != "Service IP") {
			t.Fatal(s)
		}
	}
}
func TestDialAndAmbiguity(t *testing.T) {
	targets := map[string]Target{unit: {Dial: true, Port: "57128"}}
	result := services("")
	sockets(socket, targets, result)
	if result[unit].In != 100 {
		t.Fatal(result)
	}
	result = services(service)
	sockets(socket+strings.Replace(socket, "203.0.113.1", "203.0.113.2", 1), targets, result)
	if s := result[unit]; s.RTT != nil || s.Peer != "" || s.In != 123 {
		t.Fatal(s)
	}
}

func TestLatencyExcludesLocalAndStaleSockets(t *testing.T) {
	for _, data := range []string{strings.Replace(socket, "203.0.113.1", "127.0.0.1", 1),
		strings.Replace(socket, "203.0.113.1", "192.0.2.1", 1), strings.Replace(socket, "cubic", "cubic lastack:18000", 1)} {
		result := services(service)
		sockets(data, map[string]Target{unit: {Port: "4262"}}, result)
		if result[unit].RTT != nil || result[unit].In != 123 {
			t.Fatal(result)
		}
	}
}
