package manage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"reflect"
	"strings"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/manage/core"
)

type CTunnelForm struct {
	Name        string `json:"name"`
	Direction   string `json:"direction"`
	Method      string `json:"method"`
	Port        uint16 `json:"port"`
	Secret      string `json:"secret"`
	Ports       string `json:"ports"`
	Profile     string `json:"profile"`
	SNI         string `json:"sni"`
	SetupFamily string `json:"setupFamily"`
}

func ctunnelSecret() (string, error) {
	var secret [32]byte
	_, err := rand.Read(secret[:])
	return hex.EncodeToString(secret[:]), err
}

func CreateCTunnel(ctx, lifetime context.Context, f CTunnelForm) (SetupLinkInfo, error) {
	if err := core.CheckName(f.Name); err != nil {
		return SetupLinkInfo{}, err
	}
	if f.SetupFamily != "" && f.SetupFamily != "ipv4" {
		return SetupLinkInfo{}, errors.New("C-Tunnel in BackPack requires IPv4 endpoints")
	}
	host, err := setupPublicAddress("ipv4")
	if err != nil {
		return SetupLinkInfo{}, err
	}
	c := config.CTunnelConfig{Side: "iran", Direction: f.Direction, Method: f.Method, Port: f.Port, IranHost: host,
		Token: strings.ToLower(strings.TrimSpace(f.Secret)), Profile: orDefault(f.Profile, "turbo"),
		SNI:   strings.ToLower(strings.TrimSpace(f.SNI)),
		Ports: parsePorts(strings.ReplaceAll(f.Ports, "\n", ","))}
	if c.Token == "" {
		c.Token, err = ctunnelSecret()
		if err != nil {
			return SetupLinkInfo{}, err
		}
	}
	preview := c
	if c.Direction == "direct" {
		preview.KharejHost = "192.0.2.1"
	}
	if err := ctunnelcore.Validate(preview); err != nil {
		return SetupLinkInfo{}, err
	}
	if err := ctunnelcore.Ensure(ctx); err != nil {
		return SetupLinkInfo{}, err
	}
	if c.Direction == "direct" {
		if !canStageRebuild(lifetime, f.Name) && fileExists(app.ConfigPath(f.Name)) {
			return SetupLinkInfo{}, errors.New("a tunnel with this name already exists")
		}
		setup, err := beginPeerJoinAt(lifetime, host, f.Name, "direct", func(joinCtx context.Context, _, peer string) (peerJoinResult, error) {
			joined := c
			joined.KharejHost = peer
			if _, _, err := installCTunnel(joinCtx, f.Name, joined); err != nil {
				return peerJoinResult{}, err
			}
			raw, err := ctunnelShare(f.Name, joined).Encode()
			return peerJoinResult{Link: raw}, err
		})
		if err != nil {
			return SetupLinkInfo{}, err
		}
		setup.Host = host
		return setup, nil
	}
	setup, err := importedSetupLink(ctunnelShare(f.Name, c))
	if err != nil {
		return SetupLinkInfo{}, err
	}
	_, _, err = installCTunnel(ctx, f.Name, c)
	return setup, err
}

func installCTunnel(ctx context.Context, name string, c config.CTunnelConfig) (string, bool, error) {
	if err := ctunnelcore.Validate(c); err != nil {
		return "", false, err
	}
	if err := checkHelperEditPorts(config.Config{}, config.Config{CTunnel: c}); err != nil {
		return "", false, err
	}
	return installHelperTunnel(ctx, name, struct {
		CTunnel config.CTunnelConfig `toml:"ctunnel"`
	}{c}, ctunnelcore.Ensure)
}

func ctunnelShare(name string, c config.CTunnelConfig) ShareLink {
	return ShareLink{Name: name, Kind: c.Direction, From: "iran", Tr: ctunnelcore.Prefix + c.Method, Host: c.IranHost,
		PeerHost: c.KharejHost, Port: linkPort(c.Port), Tok: c.Token, Profile: c.Profile, SNI: c.SNI}
}

func applyCTunnelPeer(ctx context.Context, l ShareLink, port uint16) (LinkApplied, error) {
	if l.From != "iran" {
		return LinkApplied{}, errors.New("invalid C-Tunnel Setup link")
	}
	c := config.CTunnelConfig{Side: "kharej", Direction: l.Kind, Method: strings.TrimPrefix(l.Tr, ctunnelcore.Prefix),
		IranHost: l.Host, KharejHost: l.PeerHost, Port: port, Token: l.Tok, Profile: l.Profile, SNI: l.SNI}
	if err := ctunnelcore.Validate(c); err != nil {
		return LinkApplied{}, err
	}
	out := LinkApplied{Name: l.Name, Kind: c.Direction, Transport: ctunnelcore.LabelFor(c.Method), Peer: c.IranHost, StatusUnavailable: true}
	if !c.Listens() {
		out.Dials = net.JoinHostPort(c.IranHost, linkPort(c.Port))
	}
	return installLinkedHelper(out, func(cfg config.Config) bool { return reflect.DeepEqual(cfg.CTunnel, c) },
		func() (string, bool, error) { return installCTunnel(ctx, l.Name, c) })
}
