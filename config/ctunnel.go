package config

// CTunnelConfig describes the original C-Tunnel layer-4 engine.
type CTunnelConfig struct {
	// Side selects the geographic side ("iran" or "kharej").
	Side string `toml:"side"`
	// Direction selects whether the tunnel is "reverse" or "direct".
	Direction string `toml:"direction"`
	// Method selects the C-Tunnel transport mode.
	Method string `toml:"method"`
	// IranHost is the Iran endpoint address.
	IranHost string `toml:"iran_host"`
	// KharejHost is the Kharej endpoint address when running direct.
	KharejHost string `toml:"kharej_host,omitempty"`
	// Port is the outer C-Tunnel listener port.
	Port uint16 `toml:"port"`
	// Token is the shared secret between both C-Tunnel ends.
	Token string `toml:"token"`
	// Profile selects the C-Tunnel tuning preset.
	Profile string `toml:"profile"`
	// SNI is the optional TLS/WebSocket server name.
	SNI string `toml:"sni,omitempty"`
	// Ports lists the forwarded port mappings on Iran.
	Ports []string `toml:"ports,omitempty"`
}

func (c CTunnelConfig) Present() bool { return c.Side != "" }

func (c CTunnelConfig) Listens() bool {
	return (c.Side == "iran") == (c.Direction == "reverse")
}
