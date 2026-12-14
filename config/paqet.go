package config

// PaqetConfig controls the original external Paqet optimized core. Geographic
// side is independent of its client/server role: Iran is the dialing client.
type PaqetConfig struct {
	// Side selects the geographic side ("iran" or "kharej").
	Side string `toml:"side"`
	// IranHost is the Iran endpoint address.
	IranHost string `toml:"iran_host"`
	// KharejHost is the Kharej endpoint address.
	KharejHost string `toml:"kharej_host"`
	// Port is the outer Paqet raw-packet tunnel port.
	Port uint16 `toml:"port"`
	// Key is the shared encryption key for Paqet.
	Key string `toml:"key"`
	// Ports lists the forwarded port mappings on Iran.
	Ports []string `toml:"ports"`
	// AcceptUDP enables UDP forwarding alongside TCP.
	AcceptUDP bool `toml:"accept_udp"`
	// Preset records the tuning preset applied to Paqet.
	Preset string `toml:"preset"`
	// Connections sets the number of parallel KCP connections.
	Connections int `toml:"connections"`
	// Mode selects the Paqet KCP speed mode (e.g. normal, fast, fast2, fast3).
	Mode string `toml:"mode"`
	// Cipher selects the Paqet stream cipher.
	Cipher string `toml:"cipher"`
	// MTU sets the maximum packet size in bytes.
	MTU int `toml:"mtu"`
	// Interface optionally pins the egress network interface.
	Interface string `toml:"interface"`
	// GatewayMAC optionally overrides the detected next-hop gateway MAC address.
	GatewayMAC string `toml:"gateway_mac"`
	// Options holds fine-grained KCP and socket buffer overrides for Paqet.
	Options PaqetOptions `toml:"options" json:"options"`
}

func (c PaqetConfig) Present() bool { return c.Side != "" }

// Zero leaves each optional parameter at the publisher's default.
type PaqetOptions struct {
	// PcapSockbuf overrides the pcap capture socket buffer size in bytes.
	PcapSockbuf int `toml:"pcap_sockbuf" json:"pcapSockbuf,omitempty"`
	// TCPBuf overrides the TCP socket buffer size in bytes.
	TCPBuf int `toml:"tcpbuf" json:"tcpbuf,omitempty"`
	// UDPBuf overrides the UDP socket buffer size in bytes.
	UDPBuf int `toml:"udpbuf" json:"udpbuf,omitempty"`
	// Nodelay toggles KCP low-latency nodelay mode.
	Nodelay *int `toml:"nodelay" json:"nodelay,omitempty"`
	// Interval sets the KCP ARQ tick interval in milliseconds.
	Interval int `toml:"interval" json:"interval,omitempty"`
	// Resend sets the KCP fast-retransmit trigger count.
	Resend *int `toml:"resend" json:"resend,omitempty"`
	// NoCongestion toggles KCP congestion control.
	NoCongestion *int `toml:"nocongestion" json:"nocongestion,omitempty"`
	// RcvWnd sets the KCP receive window size in packets.
	RcvWnd int `toml:"rcvwnd" json:"rcvwnd,omitempty"`
	// SndWnd sets the KCP send window size in packets.
	SndWnd int `toml:"sndwnd" json:"sndwnd,omitempty"`
	// WDelay toggles KCP write coalescing delay.
	WDelay *bool `toml:"wdelay" json:"wdelay,omitempty"`
	// AckNoDelay toggles immediate KCP acknowledgements.
	AckNoDelay *bool `toml:"acknodelay" json:"acknodelay,omitempty"`
	// SMuxBuf sets the smux total buffer size in bytes.
	SMuxBuf int `toml:"smuxbuf" json:"smuxbuf,omitempty"`
	// StreamBuf sets the per-stream smux buffer size in bytes.
	StreamBuf int `toml:"streambuf" json:"streambuf,omitempty"`
	// DataShards sets the Reed-Solomon FEC data shard count.
	DataShards int `toml:"dshard" json:"dshard,omitempty"`
	// ParityShards sets the Reed-Solomon FEC parity shard count.
	ParityShards int `toml:"pshard" json:"pshard,omitempty"`

	// Setup reserves a private loopback forward to verify a new peer.
	ProbePort uint16 `toml:"probe_port,omitempty" json:"probePort,omitempty"`
}
