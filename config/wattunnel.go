package config

// WatTunnelConfig is the configuration shared by both ends of a WatTunnel.
type WatTunnelConfig struct {
	Side       string   `toml:"side"`
	Direction  string   `toml:"direction"`
	Method     string   `toml:"method"`
	IranHost   string   `toml:"iran_host"`
	KharejHost string   `toml:"kharej_host,omitempty"`
	PortEnd    uint16   `toml:"port_end,omitempty"`
	MTU        int      `toml:"mtu,omitempty"`
	AcceptUDP  bool     `toml:"accept_udp,omitempty"`
	Port       uint16   `toml:"port"`
	Token      string   `toml:"token"`
	Profile    string   `toml:"profile"`
	Ports      []string `toml:"ports"`
}

func (c WatTunnelConfig) Present() bool { return c.Side != "" }

func (c WatTunnelConfig) Listens() bool {
	return (c.Side == "iran") == (c.Direction == "reverse")
}
