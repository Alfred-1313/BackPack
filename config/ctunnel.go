package config

// CTunnelConfig describes the original C-Tunnel layer-4 engine.
type CTunnelConfig struct {
	Side       string   `toml:"side"`
	Direction  string   `toml:"direction"`
	Method     string   `toml:"method"`
	IranHost   string   `toml:"iran_host"`
	KharejHost string   `toml:"kharej_host,omitempty"`
	Port       uint16   `toml:"port"`
	Token      string   `toml:"token"`
	Profile    string   `toml:"profile"`
	SNI        string   `toml:"sni,omitempty"`
	Ports      []string `toml:"ports,omitempty"`
}

func (c CTunnelConfig) Present() bool { return c.Side != "" }

func (c CTunnelConfig) Listens() bool {
	return (c.Side == "iran") == (c.Direction == "reverse")
}
