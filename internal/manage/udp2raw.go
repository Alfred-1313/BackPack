package manage

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"reflect"
	"strings"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/tunnel/portmap"
	"github.com/backpack/backpack/internal/udp2rawcore"
)

type udp2rawSettings struct {
	Cipher         string `json:"cipher"`
	BufferKiB      int    `json:"bufferKiB"`
	MTUWarning     int    `json:"mtuWarning"`
	HeartbeatBytes int    `json:"heartbeatBytes"`
	SequenceMode   *int   `json:"sequenceMode,omitempty"`
	ManualFirewall bool   `json:"manualFirewall"`
	FixGRO         bool   `json:"fixGRO"`
}

type UDP2RawForm struct {
	Name        string          `json:"name"`
	Method      string          `json:"method"`
	Port        uint16          `json:"port"`
	Secret      string          `json:"secret"`
	Ports       string          `json:"ports"`
	SetupFamily string          `json:"setupFamily"`
	Settings    udp2rawSettings `json:"settings"`
}

func (s udp2rawSettings) apply(c *config.UDP2RawConfig) {
	c.Cipher, c.BufferKiB, c.MTUWarning = orDefault(s.Cipher, "aes128cbc"), s.BufferKiB, s.MTUWarning
	if c.BufferKiB == 0 {
		c.BufferKiB = 1024
	}
	if c.MTUWarning == 0 {
		c.MTUWarning = 1375
	}
	c.HeartbeatBytes, c.SequenceMode = s.HeartbeatBytes, s.SequenceMode
	c.ManualFirewall, c.FixGRO = s.ManualFirewall, s.FixGRO
}

func CreateUDP2Raw(ctx, lifetime context.Context, f UDP2RawForm) (SetupLinkInfo, error) {
	if err := core.CheckName(f.Name); err != nil {
		return SetupLinkInfo{}, err
	}
	if f.SetupFamily != "" && f.SetupFamily != "ipv4" {
		return SetupLinkInfo{}, errors.New("BackPack udp2raw setup requires IPv4")
	}
	host, err := setupPublicAddress("ipv4")
	if err != nil {
		return SetupLinkInfo{}, err
	}
	c := config.UDP2RawConfig{Side: "iran", Method: f.Method, TunnelPort: f.Port, IranHost: host,
		KharejHost: "192.0.2.1", Token: strings.ToLower(strings.TrimSpace(f.Secret))}
	f.Settings.apply(&c)
	if c.Token == "" {
		c.Token, err = ctunnelSecret()
		if err != nil {
			return SetupLinkInfo{}, err
		}
	}
	c.Listen, c.Target, err = udp2rawEndpoints(f.Ports)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	if err := udp2rawcore.Validate(c); err != nil {
		return SetupLinkInfo{}, err
	}
	if err := udp2rawcore.CheckRuntime(c); err != nil {
		return SetupLinkInfo{}, err
	}
	if err := RequireInstalledCore(ctx, udp2rawcore.Label); err != nil {
		return SetupLinkInfo{}, err
	}
	if err := checkHelperEditPorts(config.Config{}, config.Config{UDP2Raw: c}); err != nil && !canStageRebuild(lifetime, f.Name) {
		return SetupLinkInfo{}, err
	}
	if !canStageRebuild(lifetime, f.Name) && fileExists(app.ConfigPath(f.Name)) {
		return SetupLinkInfo{}, errors.New("a tunnel with this name already exists")
	}
	return beginPeerJoinAt(lifetime, host, f.Name, "direct", func(joinCtx context.Context, _, peer string) (peerJoinResult, error) {
		joined := c
		joined.KharejHost = peer
		raw, err := udp2rawShare(f.Name, joined)
		if err != nil {
			return peerJoinResult{}, err
		}
		if _, _, err := installUDP2Raw(joinCtx, f.Name, joined); err != nil {
			return peerJoinResult{}, err
		}
		return peerJoinResult{Link: raw}, nil
	})
}

func udp2rawEndpoints(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(strings.TrimPrefix(raw, "udp:"), "udp/")
	if strings.ContainsAny(raw, ",\n") {
		return "", "", errors.New("udp2raw forwards one UDP port per tunnel")
	}
	left, right, mapped := strings.Cut(raw, "=")
	left, right = strings.TrimSpace(left), strings.TrimSpace(right)
	if validPort(left) {
		left = net.JoinHostPort("127.0.0.1", left)
	}
	if !mapped {
		_, port, _ := net.SplitHostPort(left)
		right = port
	}
	if validPort(right) {
		right = net.JoinHostPort("127.0.0.1", right)
	}
	mappings, err := portmap.Expand([]string{left + "=" + right}, "127.0.0.1")
	if err != nil || len(mappings) != 1 || len(mappings[0].Targets) != 1 {
		return "", "", errors.New("enter one UDP port or one mapping such as 51820=51821")
	}
	return mappings[0].Listen, mappings[0].Targets[0], nil
}

func installUDP2Raw(ctx context.Context, name string, c config.UDP2RawConfig) (string, bool, error) {
	if err := udp2rawcore.Validate(c); err != nil {
		return "", false, err
	}
	if err := udp2rawcore.CheckRuntime(c); err != nil {
		return "", false, err
	}
	if err := checkHelperEditPorts(config.Config{}, config.Config{UDP2Raw: c}); err != nil {
		return "", false, err
	}
	return installHelperTunnel(ctx, name, struct {
		UDP2Raw config.UDP2RawConfig `toml:"udp2raw"`
	}{c}, udp2rawcore.Ensure)
}

func udp2rawLink(name string, c config.UDP2RawConfig) (ShareLink, error) {
	settings := udp2rawSettings{
		Cipher: c.Cipher, BufferKiB: c.BufferKiB, MTUWarning: c.MTUWarning, HeartbeatBytes: c.HeartbeatBytes,
		SequenceMode: c.SequenceMode, ManualFirewall: c.ManualFirewall, FixGRO: c.FixGRO,
	}
	options, err := json.Marshal(settings)
	return ShareLink{Name: name, Kind: "direct", From: "iran", Tr: udp2rawcore.Prefix + c.Method, Host: c.IranHost,
		PeerHost: c.KharejHost, Port: linkPort(c.TunnelPort), Tok: c.Token, Ports: c.Listen + "=" + c.Target,
		AcceptUDP: true, UDP2RawOptions: string(options)}, err
}

func udp2rawShare(name string, c config.UDP2RawConfig) (string, error) {
	l, err := udp2rawLink(name, c)
	if err != nil {
		return "", err
	}
	return l.Encode()
}

func udp2rawSetupLink(name string, c config.UDP2RawConfig) (SetupLinkInfo, error) {
	l, err := udp2rawLink(name, c)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	return importedSetupLink(l)
}

func udp2rawPeer(l ShareLink, port uint16) (config.UDP2RawConfig, error) {
	var settings udp2rawSettings
	if l.From != "iran" || l.Kind != "direct" || len(l.UDP2RawOptions) > 512 || json.Unmarshal([]byte(l.UDP2RawOptions), &settings) != nil {
		return config.UDP2RawConfig{}, errors.New("invalid udp2raw Setup link")
	}
	c := config.UDP2RawConfig{Side: "kharej", Method: strings.TrimPrefix(l.Tr, udp2rawcore.Prefix), TunnelPort: port,
		IranHost: l.Host, KharejHost: l.PeerHost, Token: l.Tok}
	settings.apply(&c)
	var err error
	c.Listen, c.Target, err = udp2rawEndpoints(l.Ports)
	if err != nil {
		return c, err
	}
	return c, udp2rawcore.Validate(c)
}

func applyUDP2RawPeer(ctx context.Context, l ShareLink, port uint16) (LinkApplied, error) {
	c, err := udp2rawPeer(l, port)
	if err != nil {
		return LinkApplied{}, err
	}
	out := LinkApplied{Name: l.Name, Kind: "direct", Transport: udp2rawcore.LabelFor(c.Method), Peer: c.IranHost, StatusUnavailable: true}
	return installLinkedHelper(out, func(cfg config.Config) bool { return reflect.DeepEqual(cfg.UDP2Raw, c) },
		func() (string, bool, error) { return installUDP2Raw(ctx, l.Name, c) })
}
