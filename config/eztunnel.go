package config

// EZTunnelSettings holds optional per-method parameters for EZ-Tunnel.
type EZTunnelSettings struct {
	// MTU overrides the transport packet size in bytes.
	MTU int `toml:"mtu,omitempty" json:"mtu,omitempty"`
	// Window overrides the transport flow-control window.
	Window int `toml:"window,omitempty" json:"window,omitempty"`
	// HTTPPath sets the HTTP/WebSocket upgrade request path.
	HTTPPath string `toml:"http_path,omitempty" json:"httpPath,omitempty"`
	// HTTPHost sets the HTTP Host header or SNI for HTTP-based modes.
	HTTPHost string `toml:"http_host,omitempty" json:"httpHost,omitempty"`
	// XHTTPMode selects the XHTTP transfer mode when using xhttp.
	XHTTPMode string `toml:"xhttp_mode,omitempty" json:"xhttpMode,omitempty"`
	// RawProfile selects the raw-packet encapsulation profile.
	RawProfile string `toml:"raw_profile,omitempty" json:"rawProfile,omitempty"`
	// TunIran is the TUN interface CIDR address on Iran.
	TunIran string `toml:"tun_iran,omitempty" json:"tunIran,omitempty"`
	// TunKharej is the TUN interface CIDR address on Kharej.
	TunKharej string `toml:"tun_kharej,omitempty" json:"tunKharej,omitempty"`
	// TunMTU overrides the TUN interface MTU in bytes.
	TunMTU int `toml:"tun_mtu,omitempty" json:"tunMtu,omitempty"`
	// GamePort is the auxiliary port used by game-mode duplication.
	GamePort uint16 `toml:"game_port,omitempty" json:"gamePort,omitempty"`
	// GameCopies sets how many redundant packet copies game mode sends.
	GameCopies int `toml:"game_copies,omitempty" json:"gameCopies,omitempty"`
	// MirageIran is the Iran Mirage endpoint address.
	MirageIran string `toml:"mirage_iran,omitempty" json:"mirageIran,omitempty"`
	// MirageKharej is the Kharej Mirage endpoint address.
	MirageKharej string `toml:"mirage_kharej,omitempty" json:"mirageKharej,omitempty"`
	// MirageAcknowledged records operator confirmation of Mirage network requirements.
	MirageAcknowledged bool `toml:"mirage_acknowledged,omitempty" json:"mirageAcknowledged,omitempty"`
}

// EZTunnelConfig describes one end of an external EZ-Tunnel service.
type EZTunnelConfig struct {
	// Side selects the geographic side ("iran" or "kharej").
	Side string `toml:"side"`
	// Direction selects whether the tunnel is "reverse" or "direct".
	Direction string `toml:"direction"`
	// Method selects the EZ-Tunnel transport protocol.
	Method string `toml:"method"`
	// IranHost is the Iran endpoint address.
	IranHost string `toml:"iran_host"`
	// KharejHost is the Kharej endpoint address when running direct.
	KharejHost string `toml:"kharej_host,omitempty"`
	// Port is the outer tunnel port.
	Port uint16 `toml:"port"`
	// Token is the shared secret authenticating both ends.
	Token string `toml:"token"`
	// Profile selects the EZ-Tunnel performance profile.
	Profile string `toml:"profile"`
	// Lanes sets the number of parallel transport lanes.
	Lanes int `toml:"lanes,omitempty"`
	// Ports lists the forwarded port mappings on Iran.
	Ports []string `toml:"ports"`
	// Settings holds optional method-specific EZ-Tunnel overrides.
	Settings EZTunnelSettings `toml:"settings"`
	// AcceptUDP enables UDP forwarding alongside TCP where supported.
	AcceptUDP bool `toml:"accept_udp"`
}

func (c EZTunnelConfig) Present() bool { return c.Side != "" }

func (c EZTunnelConfig) Listens() bool {
	return (c.Side == "iran") == (c.Direction == "reverse")
}
