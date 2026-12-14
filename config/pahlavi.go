package config

// PahlaviConfig describes the original Python reverse TCP core. Token identifies
// the paired panel setup; the upstream transport has no on-wire authentication.
type PahlaviConfig struct {
	// Role selects the Iran server ("server") or the Kharej client ("client").
	Role string `toml:"role"`
	// IranHost is the Iran listener address.
	IranHost string `toml:"iran_host"`
	// KharejHost is the optional Kharej peer address for reference.
	KharejHost string `toml:"kharej_host,omitempty"`
	// Port is the Pahlavi reverse tunnel port on Iran.
	Port uint16 `toml:"port"`
	// SyncPort is the auxiliary port used for automatic port synchronization.
	SyncPort uint16 `toml:"sync_port"`
	// AutoSync enables automatic forwarded-port synchronization with Kharej.
	AutoSync bool `toml:"auto_sync"`
	// Ports lists the forwarded TCP ports on Iran.
	Ports []string `toml:"ports"`
	// Pool sets the reverse connection pool size.
	Pool int `toml:"pool"`
	// Preset records the performance preset used to populate Pahlavi settings.
	Preset string `toml:"preset"`
	// Token identifies the paired panel setup.
	Token string `toml:"token"`
}

func (c PahlaviConfig) Present() bool { return c.Role != "" }
