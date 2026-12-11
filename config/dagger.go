package config

// DaggerConfig describes one endpoint of a DaggerConnect tunnel.
type DaggerConfig struct {
	// Role is server on Iran and client on Kharej.
	Role string `toml:"role"`
	// Flavor selects the DaggerConnect transport or Quantum Gaming profile.
	Flavor string `toml:"flavor"`
	// Free selects the supplied standalone edition for this tunnel.
	Free bool `toml:"free,omitempty" json:",omitempty"`
	// IranIP is the Iran endpoint's public IPv4.
	IranIP string `toml:"iran_ip"`
	// KharejIP is the authenticated Kharej endpoint. DC6 uses IPv6.
	KharejIP string `toml:"kharej_ip"`
	// IranIPv6 is the Iran endpoint's IPv6 for DC6.
	IranIPv6 string `toml:"iran_ipv6"`
	// Port is the DaggerConnect tunnel port.
	Port uint16 `toml:"port"`
	// License holds the issued PSK on licensed builds or the shared key on Free.
	License string `toml:"license"`
	// SetupProbePort is the private TCP health forward for a replacement peer.
	SetupProbePort uint16 `toml:"setup_probe_port,omitempty"`
	// SetupProbeKey authenticates the private health forward independently of the license PSK.
	SetupProbeKey string `toml:"setup_probe_key,omitempty"`
	// ConnectionPool applies to the dialing side of stream transports.
	ConnectionPool int `toml:"connection_pool,omitempty"`
	// HeartbeatSeconds applies to both ends of a TUN tunnel.
	HeartbeatSeconds int `toml:"heartbeat_seconds,omitempty"`
	// QuantumMTU is the packet size used by both ends of Quantum.
	QuantumMTU int `toml:"quantum_mtu,omitempty"`
	// QuantumCipher selects the Quantum header cipher on both ends.
	QuantumCipher string `toml:"quantum_cipher,omitempty"`
	// UploadMode is the streaming mode used by the split HTTP client.
	UploadMode string `toml:"upload_mode,omitempty"`
	// Ports are comma-separated mappings, optionally prefixed by tcp: or udp:.
	Ports string `toml:"ports"`
	// LoopbackOnly keeps temporary forwarded listeners private.
	LoopbackOnly bool `toml:"loopback_only,omitempty"`
	// HTTPHost is the host name sent by the HTTP or HTTPS transport.
	HTTPHost string `toml:"http_host"`
	// HTTPPath is shared by both ends of the HTTP and WebSocket transports.
	HTTPPath string `toml:"http_path"`
	// CertFile is the TLS listener's certificate file.
	CertFile string `toml:"cert_file"`
	// KeyFile is the TLS listener's private key file.
	KeyFile string `toml:"key_file"`
	// TUNProfile is the encapsulation of the TUN transport.
	TUNProfile string `toml:"tun_profile"`
	// TUNPort is the service port for the TCP and UDP TUN profiles.
	TUNPort uint16 `toml:"tun_port"`
	// IranTunnelIP is the Iran endpoint's IPv4 inside the TUN transport.
	IranTunnelIP string `toml:"iran_tunnel_ip"`
	// KharejTunnelIP is the Kharej endpoint's IPv4 inside the TUN transport.
	KharejTunnelIP string `toml:"kharej_tunnel_ip"`
}

func (c DaggerConfig) Present() bool { return c.Role != "" || c.Flavor != "" }
