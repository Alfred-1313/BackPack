package manage

import (
	"strings"
	"testing"
)

func TestMTProxyForwardOnlyChangesTheManagedRule(t *testing.T) {
	raw := `[backhaul]
native = true
role = "server"
mode = "dagger-https"
ports = ["2083", "2087"] # existing services
[backhaul.mux]
pool = 4
[future]
setting = "keep"
`
	tunnel := Tunnel{Role: "server"}
	rule := "22222=127.0.0.1:32123"
	changed, err := mtProxyForwardBody([]byte(raw), tunnel, rule, false)
	if err != nil || !strings.Contains(changed, rule) || !strings.Contains(changed, "# existing services") {
		t.Fatalf("add forward: %v (%s)", err, changed)
	}
	reverted, err := mtProxyForwardBody([]byte(changed), tunnel, rule, true)
	if err != nil || reverted != raw {
		t.Fatalf("remove forward did not restore the original config: %v (%s)", err, reverted)
	}
}

func TestMTProxyDaggerPreservesExistingTCPAndUDP(t *testing.T) {
	raw := `[dagger]
role = "server"
flavor = "tcp"
ports = "udp:80=8080,tcp:80=8080"
`
	tnl := Tunnel{Role: "server", Transport: "dagger/tcp"}
	body, err := mtProxyForwardBody([]byte(raw), tnl, "8443=9443", false)
	if err != nil || !strings.Contains(body, `ports = "udp:80=8080,tcp:80=8080,8443=9443"`) {
		t.Fatalf("Dagger mapping %v %s", err, body)
	}
	after, err := mtProxyForwardBody([]byte(body), tnl, "8443=9443", true)
	if err != nil || after != raw {
		t.Fatalf("mapping cleanup %v %s", err, after)
	}
}
