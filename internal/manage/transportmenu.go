package manage

import (
	"cmp"
	"slices"
	"strings"
)

func reverseWizardFamilies(extended bool) []transportGroup {
	groups := make([]transportGroup, len(reverseMenuFamilies))
	for i, family := range reverseMenuFamilies {
		groups[i].label = family.Label
		for _, original := range cliTransportGroups() {
			if original.label == family.Label {
				groups[i].desc = original.desc
				break
			}
		}
	}
	for _, entry := range reverseTransportChoices(extended) {
		i, _, _ := transportMenuPosition("reverse", entry.value)
		groups[i].entries = append(groups[i].entries, entry)
	}
	for i := range groups {
		slices.SortStableFunc(groups[i].entries, func(a, b transportEntry) int {
			_, ar, _ := transportMenuPosition("reverse", a.value)
			_, br, _ := transportMenuPosition("reverse", b.value)
			return cmp.Compare(ar, br)
		})
	}
	return slices.DeleteFunc(groups, func(group transportGroup) bool { return len(group.entries) == 0 })
}

// TransportMenuFamily describes presentation only. The IDs remain those of
// the existing setup handlers, including the core-specific prefixes.
type TransportMenuFamily struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Members []string `json:"members"`
}

// The first six reverse families follow AminMGMT/BackPack. Keep the original
// members first, then the additional cores in a deliberate, stable order.
// Classify the actual carrier: a WebSocket still belongs to WebSocket even
// though its socket uses TCP. Protocols with an independent mode selector
// (e.g. EasyTier, Dagger TUN) have a single setup entry.
var reverseMenuFamilies = []TransportMenuFamily{
	{"tcp", "TCP", []string{
		"tcp", "tcpmux", "stealth", "pck", ctStripe,
		"backhaul-tcp", "backhaul-tcpmux", "backhaul-xtcpmux", "backhaul-tun-tcp", "dagger-tcp",
		"pengu-tcpfwd", "pengu-tcp", "pahlavi-tcp", "ctunnel-tcp", "ctunnel-tcpmux",
		"ctunnel-pck", "wattunnel-tcp", "eztunnel-tcp", "eztunnel-tcp6",
	}},
	{"udp", "UDP", []string{
		"udp", "kcp", "quic", "udp-padder", "pengu-udp",
		"ctunnel-udp", "ctunnel-udpmux", "ctunnel-game-kcp", "wattunnel-udp", "eztunnel-kcp",
		"eztunnel-fec-udp", "eztunnel-game",
	}},
	{"websocket", "WebSocket", []string{
		"ws", "wsmux", "wss", "wssmux", "backhaul-ws",
		"backhaul-wsmux", "backhaul-wss", "backhaul-wssmux", "backhaul-xwsmux", "dagger-ws",
		"dagger-wss", "pengu-ws", "pengu-wss", "ctunnel-ws", "ctunnel-wsmux",
		"ctunnel-wss", "ctunnel-wssmux", "wattunnel-ws", "wattunnel-wss", "eztunnel-ws",
		"eztunnel-wss",
	}},
	{"https", "HTTPS", []string{
		"naive", "xhttp", "reality", "dagger-https", "dagger-xhttps",
		"pengu-xhttps", "wattunnel-grpc", "wattunnel-h2", "eztunnel-https", "eztunnel-xhttps",
	}},
	{"icmp", "ICMP", []string{
		"xdi", "omni-reverse-mux", "wattunnel-icmp",
	}},
	{"experimental", "Experimental", []string{
		"sudoku", "ledger", "tide", "chameleon",
	}},
	{"http", "HTTP / XHTTP", []string{
		"dagger-http", "dagger-xhttp", "pengu-xhttp", "wattunnel-h2c", "eztunnel-http",
		"eztunnel-xhttp",
	}},
	{"tls", "TLS", []string{
		"anytls", "backhaul-anytls", "pengu-tls", "wattunnel-tls",
	}},
	{"network", "Network tunnels", []string{
		"matrix-reverse", "easytier-reverse",
	}},
	{"other", "Other protocols", []string{
		"pengu-dns", "pengu-ssh", "pengu-num1", "pengu-num2", "pengu-num3",
		"dagger-quantum", "dagger-quantum+", "dagger-quantum-gaming", "dagger-nova", "dagger-dc6",
		"eztunnel-parallax-stream", "eztunnel-parallax-packet",
	}},
}

var directMenuFamilies = []TransportMenuFamily{
	{"icmp", "ICMP", []string{
		"xdi", ctXdiFEC, "omni-icmp", "pengu-icmp", "wattunnel-icmp",
		"udp2raw-icmp",
	}},
	{"tcp", "TCP", []string{
		"pck", "spoof", "sni", "omni-tcp", "omni-mux",
		"omni-stripe", "omni-ackless", "pengu-tcpfwd", "pengu-tcp", "pengu-tcp-dualway",
		"ctunnel-tcp", "ctunnel-tcpmux", "ctunnel-pck", "wattunnel-tcp", "wattunnel-ptcp",
		"eztunnel-tcp", "eztunnel-tcp6", "udp2raw-easy-faketcp", "udp2raw-faketcp",
	}},
	{"ip", "IP / Ethernet", []string{
		"gre", "gretap", "l2tpv3", "waterwall-packet", "omni-gre",
		"pengu-ipip", "pengu-ospf", "pengu-gre", "pengu-ah", "pengu-esp",
		"wattunnel-gre", "wattunnel-ipip", "wattunnel-sit", "wattunnel-6to4", "wattunnel-xfrm-ipsec",
		"wattunnel-etherip", "wattunnel-l2tpv3", "backhaul-tun-ipx", "eztunnel-fec-raw", "eztunnel-fec-raw-gaming",
		"eztunnel-tun",
	}},
	{"udp", "UDP", []string{
		"paqet-kcp", "omni-udp", "omni-hysteria", "omni-fou", "omni-vxlan",
		"pengu-udp", "pengu-udp-dualway", "ctunnel-udp", "ctunnel-udpmux", "ctunnel-game-kcp",
		"wattunnel-udp", "wattunnel-spray", "wattunnel-fou-gre", "wattunnel-gue-ipip", "wattunnel-vxlan",
		"wattunnel-geneve", "wattunnel-dnscrypt-udp", "wattunnel-ntp-direct", "wattunnel-openvpn-dco", "wattunnel-srtp-direct",
		"eztunnel-kcp", "eztunnel-fec-udp", "eztunnel-game", "udp2raw-udp",
	}},
	{"websocket", "WebSocket", []string{
		"omni-ws", "pengu-ws", "pengu-wss", "ctunnel-ws", "ctunnel-wsmux",
		"ctunnel-wss", "ctunnel-wssmux", "wattunnel-ws", "wattunnel-wss", "eztunnel-ws",
		"eztunnel-wss",
	}},
	{"https", "HTTPS", []string{
		"pengu-xhttps", "wattunnel-grpc", "wattunnel-h2", "eztunnel-https", "eztunnel-xhttps",
		"cptunnel-xhttp",
	}},
	{"http", "HTTP / XHTTP", []string{
		"pengu-xhttp", "wattunnel-h2c", "eztunnel-http", "eztunnel-xhttp",
	}},
	{"tls", "TLS", []string{
		"pengu-tls", "wattunnel-tls",
	}},
	{"network", "Network tunnels", []string{
		"easytier", "dagger-tun", "matrix-direct", "gost-direct", "gost-direct-v2",
	}},
	{"other", "Other protocols", []string{
		"pengu-dns", "pengu-ssh", "pengu-num1", "pengu-num2", "pengu-num3",
		"eztunnel-parallax-stream", "eztunnel-parallax-packet", "eztunnel-mirage",
	}},
}

func TransportMenuFamilies(direction string) []TransportMenuFamily {
	source := reverseMenuFamilies
	if direction == "direct" {
		source = directMenuFamilies
	}
	out := make([]TransportMenuFamily, len(source))
	for i, family := range source {
		out[i] = family
		out[i].Members = slices.Clone(family.Members)
	}
	return out
}

// Test variants and CLI aliases refer to the same setup choice for display.
// Never use this normalized ID for dispatching an engine or constructing links.
func menuTransportID(direction, id string) string {
	id = strings.Replace(id, "omni:", "omni-", 1)
	id = strings.Replace(id, "pengu-"+direction+"-", "pengu-", 1)
	if strings.HasPrefix(id, "dagger-tun-") {
		return "dagger-tun"
	}
	if strings.HasPrefix(id, "easytier-"+direction+"-") {
		if direction == "direct" {
			return "easytier"
		}
		return "easytier-reverse"
	}
	return id
}

func transportMenuPosition(direction, id string) (int, int, string) {
	id = menuTransportID(direction, id)
	families := reverseMenuFamilies
	if direction == "direct" {
		families = directMenuFamilies
	}
	for i, family := range families {
		if j := slices.Index(family.Members, id); j >= 0 {
			return i, j, family.Label
		}
	}
	return len(families) - 1, len(families[len(families)-1].Members), "Other protocols"
}
