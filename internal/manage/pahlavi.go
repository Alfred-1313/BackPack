package manage

import (
	"context"
	"errors"
	"net"
	"reflect"
	"strings"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/pahlavi"
)

type PahlaviForm struct {
	Name        string      `json:"name"`
	Port        uint16      `json:"port"`
	SyncPort    uint16      `json:"syncPort"`
	AutoSync    bool        `json:"autoSync"`
	Ports       string      `json:"ports"`
	SetupFamily string      `json:"setupFamily"`
	Tuning      SetupTuning `json:"tuning"`
}
type PahlaviSetup struct {
	Service string        `json:"service"`
	Active  bool          `json:"active"`
	Setup   SetupLinkInfo `json:"setup"`
}

func pahlaviFromForm(f PahlaviForm) (config.PahlaviConfig, error) {
	c := config.PahlaviConfig{Role: "server", Port: f.Port, SyncPort: f.SyncPort, AutoSync: f.AutoSync, Preset: orDefault(f.Tuning.Preset, PresetTurbo)}
	if f.SetupFamily != "" && f.SetupFamily != "ipv4" {
		return c, errors.New("Pahlavi supports IPv4 only")
	}
	var err error
	c.IranHost, err = setupPublicAddress("ipv4")
	if err != nil {
		return c, err
	}
	c.Pool, err = setupTuningValue(pahlavi.Transport, f.Tuning)
	if err != nil {
		return c, err
	}
	c.Token, err = backhaulToken()
	if err != nil {
		return c, err
	}
	if !c.AutoSync {
		c.Ports = parsePorts(strings.ReplaceAll(f.Ports, "\n", ","))
	}
	return c, pahlavi.Validate(c)
}
func CreatePahlavi(ctx context.Context, f PahlaviForm) (PahlaviSetup, error) {
	if err := core.CheckName(f.Name); err != nil {
		return PahlaviSetup{}, err
	}
	c, err := pahlaviFromForm(f)
	if err != nil {
		return PahlaviSetup{}, err
	}
	setup, err := importedSetupLink(pahlaviShare(f.Name, c))
	if err != nil {
		return PahlaviSetup{}, err
	}
	service, active, err := installPahlavi(ctx, f.Name, c)
	return PahlaviSetup{service, active, setup}, err
}
func installPahlavi(ctx context.Context, name string, c config.PahlaviConfig) (string, bool, error) {
	if err := pahlavi.Validate(c); err != nil {
		return "", false, err
	}
	if err := checkHelperEditPorts(config.Config{}, config.Config{Pahlavi: c}); err != nil {
		return "", false, err
	}
	return installHelperTunnel(ctx, name, struct {
		Pahlavi config.PahlaviConfig `toml:"pahlavi"`
	}{c}, pahlavi.Ensure)
}
func pahlaviShare(name string, c config.PahlaviConfig) ShareLink {
	return ShareLink{Name: name, Kind: "reverse", From: "iran", Tr: pahlavi.Transport, Host: c.IranHost, Port: linkPort(c.Port), HealthPort: uint32(c.SyncPort), TunnelLanes: c.Pool, Preset: c.Preset, Tok: c.Token}
}
func pahlaviPeer(l ShareLink, port uint16) config.PahlaviConfig {
	return config.PahlaviConfig{Role: "client", IranHost: l.Host, Port: port, SyncPort: uint16(l.HealthPort), Pool: l.TunnelLanes, Preset: l.Preset, Token: l.Tok}
}
func applyPahlaviPeer(ctx context.Context, name string, c config.PahlaviConfig) (LinkApplied, error) {
	if err := pahlavi.Validate(c); err != nil {
		return LinkApplied{}, err
	}
	out := LinkApplied{Name: name, Kind: "reverse", Transport: "TCP / Pahlavi", StatusUnavailable: true, Dials: net.JoinHostPort(c.IranHost, linkPort(c.Port))}
	return installLinkedHelper(out, func(cfg config.Config) bool { return reflect.DeepEqual(cfg.Pahlavi, c) }, func() (string, bool, error) { return installPahlavi(ctx, name, c) })
}
