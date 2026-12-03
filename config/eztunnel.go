package config

type EZTunnelConfig struct {
	Side       string   `toml:"side"`
	Direction  string   `toml:"direction"`
	Method     string   `toml:"method"`
	IranHost   string   `toml:"iran_host"`
	KharejHost string   `toml:"kharej_host,omitempty"`
	Port       uint16   `toml:"port"`
	Token      string   `toml:"token"`
	Profile    string   `toml:"profile"`
	Lanes      int      `toml:"lanes,omitempty"`
	Ports      []string `toml:"ports"`
	AcceptUDP  bool     `toml:"accept_udp"`
}

func (c EZTunnelConfig) Present() bool { return c.Side != "" }

func (c EZTunnelConfig) Listens() bool {
	return (c.Side == "iran") == (c.Direction == "reverse")
}
