package config

// PaqetConfig controls the original external Paqet optimized core. Geographic
// side is independent of its client/server role: Iran is the dialing client.
type PaqetConfig struct {
	Side        string       `toml:"side"`
	IranHost    string       `toml:"iran_host"`
	KharejHost  string       `toml:"kharej_host"`
	Port        uint16       `toml:"port"`
	Key         string       `toml:"key"`
	Ports       []string     `toml:"ports"`
	AcceptUDP   bool         `toml:"accept_udp"`
	Preset      string       `toml:"preset"`
	Connections int          `toml:"connections"`
	Mode        string       `toml:"mode"`
	Cipher      string       `toml:"cipher"`
	MTU         int          `toml:"mtu"`
	Interface   string       `toml:"interface"`
	GatewayMAC  string       `toml:"gateway_mac"`
	Options     PaqetOptions `toml:"options" json:"options"`
}

func (c PaqetConfig) Present() bool { return c.Side != "" }

// Zero leaves each optional parameter at the publisher's default.
type PaqetOptions struct {
	PcapSockbuf  int   `toml:"pcap_sockbuf" json:"pcapSockbuf,omitempty"`
	TCPBuf       int   `toml:"tcpbuf" json:"tcpbuf,omitempty"`
	UDPBuf       int   `toml:"udpbuf" json:"udpbuf,omitempty"`
	Nodelay      *int  `toml:"nodelay" json:"nodelay,omitempty"`
	Interval     int   `toml:"interval" json:"interval,omitempty"`
	Resend       *int  `toml:"resend" json:"resend,omitempty"`
	NoCongestion *int  `toml:"nocongestion" json:"nocongestion,omitempty"`
	RcvWnd       int   `toml:"rcvwnd" json:"rcvwnd,omitempty"`
	SndWnd       int   `toml:"sndwnd" json:"sndwnd,omitempty"`
	WDelay       *bool `toml:"wdelay" json:"wdelay,omitempty"`
	AckNoDelay   *bool `toml:"acknodelay" json:"acknodelay,omitempty"`
	SMuxBuf      int   `toml:"smuxbuf" json:"smuxbuf,omitempty"`
	StreamBuf    int   `toml:"streambuf" json:"streambuf,omitempty"`
	DataShards   int   `toml:"dshard" json:"dshard,omitempty"`
	ParityShards int   `toml:"pshard" json:"pshard,omitempty"`

	// Setup reserves a private loopback forward to verify a new peer.
	ProbePort uint16 `toml:"probe_port,omitempty" json:"probePort,omitempty"`
}
