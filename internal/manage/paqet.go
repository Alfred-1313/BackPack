package manage

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/paqetcore"
)

type PaqetForm struct {
	Name        string              `json:"name"`
	Port        uint16              `json:"port"`
	Secret      string              `json:"secret"`
	Ports       string              `json:"ports"`
	AcceptUDP   bool                `json:"acceptUdp"`
	SetupFamily string              `json:"setupFamily"`
	Mode        string              `json:"mode"`
	Cipher      string              `json:"cipher"`
	Options     config.PaqetOptions `json:"options"`
	Tuning      SetupTuning         `json:"tuning"`
}
type PaqetSetup struct {
	Setup SetupLinkInfo `json:"setup"`
}

func paqetFromForm(f PaqetForm, host, peer string) (config.PaqetConfig, error) {
	c := config.PaqetConfig{Side: "iran", IranHost: host, KharejHost: peer, Port: f.Port, Key: strings.TrimSpace(f.Secret), Ports: parsePorts(strings.ReplaceAll(f.Ports, "\n", ",")), AcceptUDP: f.AcceptUDP, Preset: orDefault(f.Tuning.Preset, PresetTurbo), Mode: orDefault(f.Mode, "fast"), Cipher: orDefault(f.Cipher, "aes"), MTU: 1350, Options: f.Options}
	if f.SetupFamily != "" && f.SetupFamily != "ipv4" {
		return c, errors.New("Paqet v2.5.0 supports IPv4 only")
	}
	var err error
	c.Connections, err = setupTuningValue(paqetcore.Transport, f.Tuning)
	if err != nil {
		return c, err
	}
	if f.Tuning.MTU != nil {
		c.MTU = *f.Tuning.MTU
	}
	if c.Key == "" {
		c.Key, err = backhaulToken()
		if err != nil {
			return c, err
		}
	}
	return c, paqetcore.Validate(c)
}
func StartPaqet(request, lifetime context.Context, f PaqetForm) (PaqetSetup, error) {
	if err := core.CheckName(f.Name); err != nil {
		return PaqetSetup{}, err
	}
	host, err := setupPublicAddress("ipv4")
	if err != nil {
		return PaqetSetup{}, err
	}
	preview, err := paqetFromForm(f, host, "192.0.2.1")
	if err != nil {
		return PaqetSetup{}, err
	}
	// Validate and install the original core before handing out a Setup command.
	if err := paqetcore.Ensure(request); err != nil {
		return PaqetSetup{}, err
	}
	if !canStageRebuild(lifetime, f.Name) && fileExists(app.ConfigPath(f.Name)) {
		return PaqetSetup{}, errors.New("a tunnel with this name already exists")
	}
	info, err := beginPeerJoinAt(lifetime, host, f.Name, "direct", func(ctx context.Context, _, peer string) (peerJoinResult, error) {
		c := preview
		c.KharejHost = peer
		if err := paqetcore.Validate(c); err != nil {
			return peerJoinResult{}, err
		}
		_, _, err := installPaqet(ctx, f.Name, c)
		if err != nil {
			return peerJoinResult{}, err
		}
		raw, err := paqetShare(f.Name, c).Encode()
		return peerJoinResult{Link: raw}, err
	})
	return PaqetSetup{info}, err
}
func installPaqet(ctx context.Context, name string, c config.PaqetConfig) (string, bool, error) {
	if err := paqetcore.Validate(c); err != nil {
		return "", false, err
	}
	if err := checkHelperEditPorts(config.Config{}, config.Config{Paqet: c}); err != nil {
		return "", false, err
	}
	return installHelperTunnel(ctx, name, struct {
		Paqet config.PaqetConfig `toml:"paqet"`
	}{c}, paqetcore.Ensure)
}
func paqetShare(name string, c config.PaqetConfig) ShareLink {
	o, _ := json.Marshal(c.Options)
	return ShareLink{Name: name, Kind: "direct", From: "iran", Tr: paqetcore.Transport, Host: c.IranHost, PeerHost: c.KharejHost, Port: linkPort(c.Port), Tok: c.Key, Preset: c.Preset, TunnelLanes: c.Connections, MTU: c.MTU, Profile: c.Mode, HelperHost: c.Cipher, PaqetOptions: string(o)}
}
func paqetPeer(l ShareLink, port uint16) (config.PaqetConfig, error) {
	c := config.PaqetConfig{Side: "kharej", IranHost: l.Host, KharejHost: l.PeerHost, Port: port, Key: l.Tok, Preset: l.Preset, Connections: l.TunnelLanes, MTU: l.MTU, Mode: l.Profile, Cipher: l.HelperHost}
	if l.Kind != "direct" || l.From != "iran" || l.Tr != paqetcore.Transport {
		return c, errors.New("invalid Paqet Setup link")
	}
	if l.PaqetOptions != "" {
		if len(l.PaqetOptions) > 4096 || json.Unmarshal([]byte(l.PaqetOptions), &c.Options) != nil {
			return c, errors.New("invalid Paqet advanced settings")
		}
	}
	return c, paqetcore.Validate(c)
}
func applyPaqetPeer(ctx context.Context, name string, c config.PaqetConfig) (LinkApplied, error) {
	out := LinkApplied{Name: name, Kind: "direct", Transport: "KCP / Paqet", Peer: c.IranHost, StatusUnavailable: true}
	return installLinkedHelper(out, func(cfg config.Config) bool { return reflect.DeepEqual(cfg.Paqet, c) }, func() (string, bool, error) { return installPaqet(ctx, name, c) })
}
