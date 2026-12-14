package config

// WatTunnelConfig is the configuration shared by both ends of a WatTunnel.
type WatTunnelConfig struct {
	// Side selects the geographic side ("iran" or "kharej").
	Side string `toml:"side"`
	// Direction selects whether the tunnel is "reverse" or "direct".
	Direction string `toml:"direction"`
	// Method selects the WatTunnel transport mode.
	Method string `toml:"method"`
	// IranHost is the Iran endpoint address.
	IranHost string `toml:"iran_host"`
	// KharejHost is the Kharej endpoint address when running direct.
	KharejHost string `toml:"kharej_host,omitempty"`
	// PortEnd sets the upper bound of a port-hopping range when nonzero.
	PortEnd uint16 `toml:"port_end,omitempty"`
	// MTU overrides the tunnel packet MTU in bytes.
	MTU int `toml:"mtu,omitempty"`
	// AcceptUDP enables UDP forwarding alongside TCP where supported.
	AcceptUDP bool `toml:"accept_udp,omitempty"`
	// Port is the outer WatTunnel listener port.
	Port uint16 `toml:"port"`
	// Token is the shared secret authenticating both ends.
	Token string `toml:"token"`
	// Profile selects the WatTunnel tuning profile.
	Profile string `toml:"profile"`
	// Ports lists the forwarded port mappings on Iran.
	Ports []string `toml:"ports"`
}

func (c WatTunnelConfig) Present() bool { return c.Side != "" }

func (c WatTunnelConfig) Listens() bool {
	return (c.Side == "iran") == (c.Direction == "reverse")
}
