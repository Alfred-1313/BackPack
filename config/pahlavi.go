package config

// PahlaviConfig describes the original Python reverse TCP core. Token identifies
// the paired panel setup; the upstream transport has no on-wire authentication.
type PahlaviConfig struct {
	Role       string   `toml:"role"`
	IranHost   string   `toml:"iran_host"`
	KharejHost string   `toml:"kharej_host,omitempty"`
	Port       uint16   `toml:"port"`
	SyncPort   uint16   `toml:"sync_port"`
	AutoSync   bool     `toml:"auto_sync"`
	Ports      []string `toml:"ports"`
	Pool       int      `toml:"pool"`
	Preset     string   `toml:"preset"`
	Token      string   `toml:"token"`
}

func (c PahlaviConfig) Present() bool { return c.Role != "" }
