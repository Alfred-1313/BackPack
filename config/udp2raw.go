package config

// UDP2RawConfig describes one native UDP forwarding pair.
type UDP2RawConfig struct {
	// Side selects the geographic side ("iran" or "kharej").
	Side string `toml:"side"`
	// Method selects the udp2raw raw-packet mode (faketcp, udp or icmp).
	Method string `toml:"method"`
	// IranHost is the Iran endpoint address.
	IranHost string `toml:"iran_host"`
	// KharejHost is the Kharej endpoint address.
	KharejHost string `toml:"kharej_host"`
	// TunnelPort is the outer raw-packet tunnel port.
	TunnelPort uint16 `toml:"tunnel_port"`
	// Listen is the local UDP listen address on Iran.
	Listen string `toml:"listen"`
	// Target is the local UDP target address on Kharej.
	Target string `toml:"target"`
	// Token is the shared authentication key for udp2raw.
	Token string `toml:"token"`
	// Cipher selects the udp2raw encryption cipher.
	Cipher string `toml:"cipher"`
	// BufferKiB overrides the udp2raw socket buffer size in KiB.
	BufferKiB int `toml:"buffer_kib"`
	// MTUWarning sets the payload size threshold in bytes that logs an MTU warning.
	MTUWarning int `toml:"mtu_warning"`
	// HeartbeatBytes sets the udp2raw keepalive packet length in bytes.
	HeartbeatBytes int `toml:"heartbeat_bytes"`
	// SequenceMode selects the udp2raw sequence number mode.
	SequenceMode *int `toml:"sequence_mode,omitempty"`
	// ManualFirewall skips automatic iptables rule management when true.
	ManualFirewall bool `toml:"manual_firewall"`
	// FixGRO adjusts network interface GRO settings to prevent raw-packet issues.
	FixGRO bool `toml:"fix_gro"`
}

func (c UDP2RawConfig) Present() bool { return c.Side != "" }
