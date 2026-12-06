package manage

import (
	"context"
	"errors"
	"net"
	"reflect"
	"strings"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

type WatTunnelForm struct {
	Name        string `json:"name"`
	Direction   string `json:"direction"`
	Method      string `json:"method"`
	Port        uint16 `json:"port"`
	Secret      string `json:"secret"`
	Ports       string `json:"ports"`
	Profile     string `json:"profile"`
	MTU         int    `json:"mtu"`
	PortEnd     uint16 `json:"portEnd"`
	AcceptUDP   bool   `json:"acceptUdp"`
	SetupFamily string `json:"setupFamily"`
}

func CreateWatTunnel(ctx, lifetime context.Context, f WatTunnelForm) (SetupLinkInfo, error) {
	if err := core.CheckName(f.Name); err != nil {
		return SetupLinkInfo{}, err
	}
	if f.SetupFamily != "" && f.SetupFamily != "ipv4" {
		return SetupLinkInfo{}, errors.New("WatTunnel in BackPack requires IPv4 endpoints")
	}
	host, err := setupPublicAddress("ipv4")
	if err != nil {
		return SetupLinkInfo{}, err
	}
	c := config.WatTunnelConfig{Side: "iran", Direction: f.Direction, Method: f.Method, Port: f.Port, IranHost: host,
		MTU: f.MTU, PortEnd: f.PortEnd, AcceptUDP: f.AcceptUDP,
		Token: strings.ToLower(strings.TrimSpace(f.Secret)), Profile: orDefault(f.Profile, "turbo"),
		Ports: parsePorts(strings.ReplaceAll(f.Ports, "\n", ","))}
	if c.Token == "" {
		c.Token, err = ctunnelSecret()
		if err != nil {
			return SetupLinkInfo{}, err
		}
	}
	preview := c
	if c.Direction == "direct" || !wattunnelcore.Transport(c.Method).Port {
		preview.KharejHost = "192.0.2.1"
	}
	if err := wattunnelcore.Validate(preview); err != nil {
		return SetupLinkInfo{}, err
	}
	if err := wattunnelcore.Ensure(ctx); err != nil {
		return SetupLinkInfo{}, err
	}
	if c.Direction == "direct" || !wattunnelcore.Transport(c.Method).Port {
		if !canStageRebuild(lifetime, f.Name) && fileExists(app.ConfigPath(f.Name)) {
			return SetupLinkInfo{}, errors.New("a tunnel with this name already exists")
		}
		return beginPeerJoinAt(describePeerSetup(lifetime, wattunnelcore.Prefix+c.Method, f.Ports, c.Profile), host, f.Name, c.Direction, func(joinCtx context.Context, _, peer string) (peerJoinResult, error) {
			joined := c
			joined.KharejHost = peer
			if _, _, err := installWatTunnel(joinCtx, f.Name, joined); err != nil {
				return peerJoinResult{}, err
			}
			raw, err := wattunnelShare(f.Name, joined).Encode()
			return peerJoinResult{Link: raw}, err
		})
	}
	setup, err := importedSetupLink(wattunnelShare(f.Name, c))
	if err != nil {
		return SetupLinkInfo{}, err
	}
	_, _, err = installWatTunnel(ctx, f.Name, c)
	return setup, err
}

func installWatTunnel(ctx context.Context, name string, c config.WatTunnelConfig) (string, bool, error) {
	if err := wattunnelcore.Validate(c); err != nil {
		return "", false, err
	}
	if err := checkHelperEditPorts(config.Config{}, config.Config{WatTunnel: c}); err != nil {
		return "", false, err
	}
	return installHelperTunnel(ctx, name, struct {
		WatTunnel config.WatTunnelConfig `toml:"wattunnel"`
	}{c}, wattunnelcore.Ensure)
}

func wattunnelShare(name string, c config.WatTunnelConfig) ShareLink {
	return ShareLink{Name: name, Kind: c.Direction, From: "iran", Tr: wattunnelcore.Prefix + c.Method, Host: c.IranHost,
		PeerHost: c.KharejHost, Port: linkPort(c.Port), MTU: c.MTU, AcceptUDP: c.AcceptUDP, PortEnd: int(c.PortEnd), Tok: c.Token, Profile: c.Profile, Ports: strings.Join(c.Ports, ",")}
}

func applyWatTunnelPeer(ctx context.Context, l ShareLink, port uint16) (LinkApplied, error) {
	if l.From != "iran" {
		return LinkApplied{}, errors.New("invalid WatTunnel Setup link")
	}
	c := config.WatTunnelConfig{Side: "kharej", Direction: l.Kind, Method: strings.TrimPrefix(l.Tr, wattunnelcore.Prefix),
		IranHost: l.Host, KharejHost: l.PeerHost, Port: port, MTU: l.MTU, AcceptUDP: l.AcceptUDP, PortEnd: uint16(l.PortEnd), Token: l.Tok, Profile: l.Profile, Ports: parsePorts(l.Ports)}
	if err := wattunnelcore.Validate(c); err != nil {
		return LinkApplied{}, err
	}
	out := LinkApplied{Name: l.Name, Kind: c.Direction, Transport: wattunnelcore.LabelFor(c.Method), Peer: c.IranHost}
	if wattunnelcore.Transport(c.Method).Port && !c.Listens() {
		out.Dials = net.JoinHostPort(c.IranHost, linkPort(c.Port))
	}
	return installLinkedHelper(out, func(cfg config.Config) bool { return reflect.DeepEqual(cfg.WatTunnel, c) },
		func() (string, bool, error) { return installWatTunnel(ctx, l.Name, c) })
}
