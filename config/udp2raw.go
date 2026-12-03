package config

// UDP2RawConfig describes one native UDP forwarding pair.
type UDP2RawConfig struct {
	Side           string `toml:"side"`
	Method         string `toml:"method"`
	IranHost       string `toml:"iran_host"`
	KharejHost     string `toml:"kharej_host"`
	TunnelPort     uint16 `toml:"tunnel_port"`
	Listen         string `toml:"listen"`
	Target         string `toml:"target"`
	Token          string `toml:"token"`
	Cipher         string `toml:"cipher"`
	BufferKiB      int    `toml:"buffer_kib"`
	MTUWarning     int    `toml:"mtu_warning"`
	HeartbeatBytes int    `toml:"heartbeat_bytes"`
	SequenceMode   *int   `toml:"sequence_mode,omitempty"`
	ManualFirewall bool   `toml:"manual_firewall"`
	FixGRO         bool   `toml:"fix_gro"`
}

func (c UDP2RawConfig) Present() bool { return c.Side != "" }
