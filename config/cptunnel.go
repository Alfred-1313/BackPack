package config

// CPTunnelConfig describes the standalone CP-Tunnel split-path VLESS/XHTTP core.
type CPTunnelConfig struct {
	// Side selects the geographic side ("iran" or "kharej").
	Side string `toml:"side"`
	// Method selects the CP-Tunnel transport mode ("xhttp").
	Method string `toml:"method"`
	// IranHost is the Iran endpoint IP address.
	IranHost string `toml:"iran_host"`
	// KharejHost is the Kharej endpoint IP address.
	KharejHost string `toml:"kharej_host"`
	// Port is the mTLS HTTP/2 backhaul port on Kharej (upload path).
	Port uint16 `toml:"port"`
	// DownloadPort is the separate TLS HTTP/2 download port on Kharej.
	// Zero defaults to Port+1 (or Port-1 when Port is 65535).
	DownloadPort uint16 `toml:"download_port,omitempty"`
	// Token is the 64-character hexadecimal shared secret deriving mTLS CA,
	// TLS certificates, VLESS UUID and XHTTP path deterministically on both ends.
	Token string `toml:"token"`
	// Profile selects the tuning preset ("balance", "turbo" or "aggressive").
	Profile string `toml:"profile"`
	// SNI is the optional TLS server name / DownloadTLSName (empty uses "cp-tunnel.local").
	SNI string `toml:"sni,omitempty"`
	// MaxStreams limits concurrent CP-Tunnel streams (0 = unlimited).
	MaxStreams int `toml:"max_streams,omitempty"`
	// BackhaulMaxAge rotates upload backhaul HTTP/2 connections every N seconds
	// (0 uses the preset default; explicit values must be 30..86400).
	BackhaulMaxAge int `toml:"backhaul_max_age,omitempty"`
	// AcceptUDP forwards UDP alongside TCP on Iran's forwarded ports.
	AcceptUDP bool `toml:"accept_udp,omitempty"`
	// Ports lists the forwarded port mappings on Iran.
	Ports []string `toml:"ports,omitempty"`
}

func (c CPTunnelConfig) Present() bool { return c.Side != "" }
