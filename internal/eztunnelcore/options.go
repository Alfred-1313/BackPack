package eztunnelcore

import "strings"

const Prefix = "eztunnel-"
const LegacyPrefix = "eztunnel-parallax-"

type Option struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Method    string   `json:"method"`
	Network   string   `json:"network"`
	Reverse   bool     `json:"reverse"`
	Raw       bool     `json:"raw"`
	NeedsRoot bool     `json:"needsRoot"`
	Families  []string `json:"families"`
}

func IDFor(method string) string {
	if method == "stream" || method == "packet" {
		return LegacyPrefix + method
	}
	return Prefix + method
}
func Method(id string) string {
	if strings.HasPrefix(id, LegacyPrefix) {
		return strings.TrimPrefix(id, LegacyPrefix)
	}
	return strings.TrimPrefix(id, Prefix)
}
func Options() []Option {
	var out []Option
	for _, row := range [][3]string{
		{"tcp", "TCP", "tcp"}, {"tcp6", "TCP (IPv6)", "tcp"},
		{"http", "HTTP", "tcp"}, {"https", "HTTPS", "tcp"}, {"ws", "WebSocket", "tcp"}, {"wss", "WebSocket TLS", "tcp"},
		{"xhttp", "XHTTP", "tcp"}, {"xhttps", "XHTTPS", "tcp"}, {"kcp", "KCP", "udp"},
		{"fec-udp", "FEC UDP", "udp"}, {"game", "GAME", "udp"},
		{"stream", "Parallax Stream", "tcp"}, {"packet", "Parallax Packet", "tcp"},
		{"fec-raw", "FEC Raw", "raw"}, {"fec-raw-gaming", "FEC Raw Gaming", "raw"}, {"tun", "Raw TUN", "raw"}, {"mirage", "Mirage", "raw"},
	} {
		raw := row[2] == "raw"
		families := []string{"ipv4", "ipv6"}
		if raw {
			families = []string{"ipv4"}
		}
		if row[0] == "tcp6" {
			families = []string{"ipv6"}
		}
		out = append(out, Option{IDFor(row[0]), row[1], row[0], row[2], !raw, raw, raw, families})
	}
	return out
}
func Transport(id string) Option {
	for _, opt := range Options() {
		if opt.Method == Method(id) {
			return opt
		}
	}
	return Option{}
}
func LabelFor(id string) string { return Transport(id).Label }
