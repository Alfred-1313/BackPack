package config

type EZTunnelSettings struct {
	MTU                int    `toml:"mtu,omitempty" json:"mtu,omitempty"`
	Window             int    `toml:"window,omitempty" json:"window,omitempty"`
	HTTPPath           string `toml:"http_path,omitempty" json:"httpPath,omitempty"`
	HTTPHost           string `toml:"http_host,omitempty" json:"httpHost,omitempty"`
	XHTTPMode          string `toml:"xhttp_mode,omitempty" json:"xhttpMode,omitempty"`
	RawProfile         string `toml:"raw_profile,omitempty" json:"rawProfile,omitempty"`
	TunIran            string `toml:"tun_iran,omitempty" json:"tunIran,omitempty"`
	TunKharej          string `toml:"tun_kharej,omitempty" json:"tunKharej,omitempty"`
	TunMTU             int    `toml:"tun_mtu,omitempty" json:"tunMtu,omitempty"`
	GamePort           uint16 `toml:"game_port,omitempty" json:"gamePort,omitempty"`
	GameCopies         int    `toml:"game_copies,omitempty" json:"gameCopies,omitempty"`
	MirageIran         string `toml:"mirage_iran,omitempty" json:"mirageIran,omitempty"`
	MirageKharej       string `toml:"mirage_kharej,omitempty" json:"mirageKharej,omitempty"`
	MirageAcknowledged bool   `toml:"mirage_acknowledged,omitempty" json:"mirageAcknowledged,omitempty"`
}

type EZTunnelConfig struct {
	Side       string           `toml:"side"`
	Direction  string           `toml:"direction"`
	Method     string           `toml:"method"`
	IranHost   string           `toml:"iran_host"`
	KharejHost string           `toml:"kharej_host,omitempty"`
	Port       uint16           `toml:"port"`
	Token      string           `toml:"token"`
	Profile    string           `toml:"profile"`
	Lanes      int              `toml:"lanes,omitempty"`
	Ports      []string         `toml:"ports"`
	Settings   EZTunnelSettings `toml:"settings"`
	AcceptUDP  bool             `toml:"accept_udp"`
}

func (c EZTunnelConfig) Present() bool { return c.Side != "" }

func (c EZTunnelConfig) Listens() bool {
	return (c.Side == "iran") == (c.Direction == "reverse")
}
