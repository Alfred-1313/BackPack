package manage

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"reflect"
	"strings"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/manage/core"
)

type EZTunnelForm struct {
	Name        string `json:"name"`
	Direction   string `json:"direction"`
	Method      string `json:"method"`
	Port        uint16 `json:"port"`
	Secret      string `json:"secret"`
	Ports       string `json:"ports"`
	Profile     string `json:"profile"`
	SetupFamily string `json:"setupFamily"`
	Lanes       int    `json:"lanes"`
	AcceptUDP   bool   `json:"acceptUDP"`
}

func CreateEZTunnel(ctx, lifetime context.Context, f EZTunnelForm) (SetupLinkInfo, error) {
	if err := core.CheckName(f.Name); err != nil {
		return SetupLinkInfo{}, err
	}
	host, err := setupPublicAddress(orDefault(f.SetupFamily, "ipv4"))
	if err != nil {
		return SetupLinkInfo{}, err
	}
	c := config.EZTunnelConfig{Side: "iran", Direction: f.Direction, Method: f.Method, Port: f.Port, IranHost: host,
		Token: strings.TrimSpace(f.Secret), Profile: orDefault(f.Profile, "turbo"), Lanes: f.Lanes, AcceptUDP: f.AcceptUDP,
		Ports: parsePorts(strings.ReplaceAll(f.Ports, "\n", ","))}
	if c.Token == "" {
		c.Token, err = eztunnelcore.GenerateKey()
	} else {
		c.Token, err = eztunnelcore.NormalizeKey(c.Token)
	}
	if err != nil {
		return SetupLinkInfo{}, err
	}
	preview := c
	if c.Direction == "direct" {
		preview.KharejHost = "192.0.2.1"
		if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
			preview.KharejHost = "2001:db8::1"
		}
	}
	if err := eztunnelcore.Validate(preview); err != nil {
		return SetupLinkInfo{}, err
	}
	if err := RequireInstalledCore(ctx, eztunnelcore.Label); err != nil {
		return SetupLinkInfo{}, err
	}
	if c.Direction == "direct" {
		if !canStageRebuild(lifetime, f.Name) && fileExists(app.ConfigPath(f.Name)) {
			return SetupLinkInfo{}, errors.New("a tunnel with this name already exists")
		}
		return beginPeerJoinAt(lifetime, host, f.Name, "direct", func(joinCtx context.Context, _, peer string) (peerJoinResult, error) {
			joined := c
			joined.KharejHost = peer
			if _, _, err := installEZTunnel(joinCtx, f.Name, joined); err != nil {
				return peerJoinResult{}, err
			}
			raw, err := eztunnelShare(f.Name, joined).Encode()
			return peerJoinResult{Link: raw}, err
		})
	}
	setup, err := importedSetupLink(eztunnelShare(f.Name, c))
	if err != nil {
		return SetupLinkInfo{}, err
	}
	_, _, err = installEZTunnel(ctx, f.Name, c)
	return setup, err
}

func installEZTunnel(ctx context.Context, name string, c config.EZTunnelConfig) (string, bool, error) {
	if err := eztunnelcore.Validate(c); err != nil {
		return "", false, err
	}
	if !fileExists(app.ConfigPath(name)) {
		if err := checkHelperEditPorts(config.Config{}, config.Config{EZTunnel: c}); err != nil {
			return "", false, err
		}
	}
	return installHelperTunnel(ctx, name, struct {
		EZTunnel config.EZTunnelConfig `toml:"eztunnel"`
	}{c}, eztunnelcore.Ensure)
}

func eztunnelShare(name string, c config.EZTunnelConfig) ShareLink {
	return ShareLink{Name: name, Kind: c.Direction, From: "iran", Tr: eztunnelcore.Prefix + c.Method, Host: c.IranHost,
		PeerHost: c.KharejHost, Port: linkPort(c.Port), Tok: c.Token, Profile: c.Profile, TunnelLanes: c.Lanes, AcceptUDP: c.AcceptUDP, Ports: strings.Join(c.Ports, ",")}
}

func applyEZTunnelPeer(ctx context.Context, l ShareLink, port uint16) (LinkApplied, error) {
	if l.From != "iran" {
		return LinkApplied{}, errors.New("invalid EZTunnel Setup link")
	}
	c := config.EZTunnelConfig{Side: "kharej", Direction: l.Kind, Method: strings.TrimPrefix(l.Tr, eztunnelcore.Prefix),
		IranHost: l.Host, KharejHost: l.PeerHost, Port: port, Token: l.Tok, Profile: l.Profile, Lanes: l.TunnelLanes, AcceptUDP: l.AcceptUDP, Ports: parsePorts(l.Ports)}
	if err := eztunnelcore.Validate(c); err != nil {
		return LinkApplied{}, err
	}
	out := LinkApplied{Name: l.Name, Kind: c.Direction, Transport: eztunnelcore.LabelFor(c.Method), Peer: c.IranHost}
	if !c.Listens() {
		out.Dials = net.JoinHostPort(c.IranHost, linkPort(c.Port))
	}
	return installLinkedHelper(out, func(cfg config.Config) bool { return reflect.DeepEqual(cfg.EZTunnel, c) },
		func() (string, bool, error) { return installEZTunnel(ctx, l.Name, c) })
}

func ezTunnelListen(host string, port uint16) string {
	ip, _ := netip.ParseAddr(host)
	if ip.Is6() {
		return net.JoinHostPort("::", linkPort(port))
	}
	return net.JoinHostPort("0.0.0.0", linkPort(port))
}
