package manage

import (
	"context"
	"errors"
	"reflect"
	"strings"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/manage/core"
)

type CPTunnelForm struct {
	Name           string `json:"name"`
	Method         string `json:"method"`
	Port           uint16 `json:"port"`
	DownloadPort   uint16 `json:"downloadPort"`
	Secret         string `json:"secret"`
	Ports          string `json:"ports"`
	AcceptUDP      *bool  `json:"acceptUdp"`
	Profile        string `json:"profile"`
	SNI            string `json:"sni"`
	MaxStreams     int    `json:"maxStreams"`
	BackhaulMaxAge int    `json:"backhaulMaxAge"`
	SetupFamily    string `json:"setupFamily"`
}

func CreateCPTunnel(ctx, lifetime context.Context, f CPTunnelForm) (SetupLinkInfo, error) {
	if err := core.CheckName(f.Name); err != nil {
		return SetupLinkInfo{}, err
	}
	family := strings.ToLower(strings.TrimSpace(f.SetupFamily))
	if family == "" {
		family = "ipv4"
	}
	if family != "ipv4" && family != "ipv6" {
		return SetupLinkInfo{}, errors.New("CP-Tunnel supports ipv4 or ipv6 endpoints")
	}
	host, err := setupPublicAddress(family)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	acceptUDP := true
	if f.AcceptUDP != nil {
		acceptUDP = *f.AcceptUDP
	}
	method := strings.TrimPrefix(strings.TrimSpace(f.Method), cptunnelcore.Prefix)
	if method == "" {
		method = "xhttp"
	}
	c := config.CPTunnelConfig{
		Side:           "iran",
		Method:         method,
		IranHost:       host,
		Port:           f.Port,
		DownloadPort:   f.DownloadPort,
		Token:          strings.ToLower(strings.TrimSpace(f.Secret)),
		Profile:        cptunnelcore.Profile(f.Profile),
		SNI:            strings.ToLower(strings.TrimSpace(f.SNI)),
		MaxStreams:     f.MaxStreams,
		BackhaulMaxAge: f.BackhaulMaxAge,
		AcceptUDP:      acceptUDP,
		Ports:          parsePorts(strings.ReplaceAll(f.Ports, "\n", ",")),
	}
	if c.Token == "" {
		c.Token, err = ctunnelSecret()
		if err != nil {
			return SetupLinkInfo{}, err
		}
	}
	preview := c
	if family == "ipv6" {
		preview.KharejHost = "2001:db8::2"
	} else {
		preview.KharejHost = "192.0.2.1"
	}
	if err := cptunnelcore.Validate(preview); err != nil {
		return SetupLinkInfo{}, err
	}
	if err := cptunnelcore.Ensure(ctx); err != nil {
		return SetupLinkInfo{}, err
	}
	if !canStageRebuild(lifetime, f.Name) && fileExists(app.ConfigPath(f.Name)) {
		return SetupLinkInfo{}, errors.New("a tunnel with this name already exists")
	}
	setup, err := beginPeerJoinAt(lifetime, host, f.Name, "direct", func(joinCtx context.Context, _, peer string) (peerJoinResult, error) {
		joined := c
		joined.KharejHost = peer
		if _, _, err := installCPTunnel(joinCtx, f.Name, joined); err != nil {
			return peerJoinResult{}, err
		}
		raw, err := cpTunnelShare(f.Name, joined).Encode()
		return peerJoinResult{Link: raw}, err
	})
	if err != nil {
		return SetupLinkInfo{}, err
	}
	setup.Host = host
	setup.Install = app.SourceInstallCPTunnelCommand(FindSetupLink(setup.Apply))
	return setup, nil
}

func installCPTunnel(ctx context.Context, name string, c config.CPTunnelConfig) (string, bool, error) {
	if err := cptunnelcore.Validate(c); err != nil {
		return "", false, err
	}
	if err := checkHelperEditPorts(config.Config{}, config.Config{CPTunnel: c}); err != nil {
		return "", false, err
	}
	return installHelperTunnel(ctx, name, struct {
		CPTunnel config.CPTunnelConfig `toml:"cptunnel"`
	}{c}, cptunnelcore.Ensure)
}

func cpTunnelShare(name string, c config.CPTunnelConfig) ShareLink {
	return ShareLink{
		Name:          name,
		Kind:          "direct",
		From:          "iran",
		Tr:            cptunnelcore.Prefix + c.Method,
		Host:          c.IranHost,
		PeerHost:      c.KharejHost,
		Port:          linkPort(c.Port),
		PortEnd:       int(cptunnelcore.EffectiveDownloadPort(c)),
		Tok:           c.Token,
		Profile:       c.Profile,
		SNI:           c.SNI,
		TunnelLanes:   c.MaxStreams,
		TunnelTimeout: c.BackhaulMaxAge,
		AcceptUDP:     c.AcceptUDP,
	}
}

func applyCPTunnelPeer(ctx context.Context, l ShareLink, port uint16) (LinkApplied, error) {
	if l.From != "iran" {
		return LinkApplied{}, errors.New("invalid CP-Tunnel Setup link")
	}
	c := config.CPTunnelConfig{
		Side:           "kharej",
		Method:         strings.TrimPrefix(l.Tr, cptunnelcore.Prefix),
		IranHost:       l.Host,
		KharejHost:     l.PeerHost,
		Port:           port,
		DownloadPort:   uint16(l.PortEnd),
		Token:          l.Tok,
		Profile:        cptunnelcore.Profile(l.Profile),
		SNI:            l.SNI,
		MaxStreams:     l.TunnelLanes,
		BackhaulMaxAge: l.TunnelTimeout,
		AcceptUDP:      l.AcceptUDP,
	}
	if err := cptunnelcore.Validate(c); err != nil {
		return LinkApplied{}, err
	}
	out := LinkApplied{
		Name:      l.Name,
		Kind:      "direct",
		Transport: cptunnelcore.LabelFor(c.Method),
		Peer:      c.IranHost,
	}
	return installLinkedHelper(out, func(cfg config.Config) bool { return reflect.DeepEqual(cfg.CPTunnel, c) },
		func() (string, bool, error) { return installCPTunnel(ctx, l.Name, c) })
}
