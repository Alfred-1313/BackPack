package manage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

func wattunnelMode(id string) bool {
	return strings.HasPrefix(id, wattunnelcore.Prefix) && wattunnelcore.LabelFor(id) != ""
}

func (p *ctHelperProcess) startWatTunnel(ctx context.Context, name string, c config.WatTunnelConfig) error {
	if err := wattunnelcore.Validate(c); err != nil {
		return err
	}
	var body bytes.Buffer
	if err := toml.NewEncoder(&body).Encode(struct {
		WatTunnel config.WatTunnelConfig `toml:"wattunnel"`
	}{c}); err != nil {
		return err
	}
	p.label, p.secret = wattunnelcore.Label, c.Token
	var err error
	p.engine, err = startCTEngine(p.dir, name, body.String(), "TMPDIR="+p.dir)
	if err != nil {
		return err
	}
	return ctBackhaulStartupCheck(ctx, p)
}

func (s *ConnTestIran) setupWatTunnel(ctx context.Context, c *connTestCase) error {
	if err := s.cores.prepare(ctx, c.tr, s.link.CoreVersions); err != nil {
		return err
	}
	iran, peer := ctIPv4Context(ctx, s.link.Host), ctIPv4Context(ctx, s.Kharej())
	if iran == "" || peer == "" || iran == peer {
		return errors.New("the WatTunnel test requires two different IPv4 endpoints")
	}
	key, err := ctunnelSecret()
	if err != nil {
		return err
	}
	s.mu.Lock()
	c.entry = ctPickPort(s.helperPorts, true)
	port := 0
	if c.kind == "reverse" {
		port = ctPickPort(s.helperPorts, true)
	}
	s.mu.Unlock()
	if c.kind == "direct" {
		reply, err := s.coord.extra.exchange(ctx, c.extraWorker, ctExtraJob{Action: "port", Name: c.name, Mode: c.tr})
		if err != nil {
			return err
		}
		port = reply.Port
	}
	if !wattunnelcore.Transport(c.tr).Port {
		port = 0
	}
	if wattunnelcore.Transport(c.tr).Port && (port < 1 || port > 65535) || c.entry == 0 {
		return errors.New("no free WatTunnel test port")
	}
	cfg := config.WatTunnelConfig{Side: "iran", Direction: c.kind, Method: strings.TrimPrefix(c.tr, wattunnelcore.Prefix),
		IranHost: iran, KharejHost: peer, Port: uint16(port), Token: key,
		Profile: orDefault(s.link.Preset, "turbo"), Ports: []string{fmt.Sprintf("%d=%d", c.entry, s.link.TCP)}}
	dir, err := os.MkdirTemp(s.dir, "wattunnel-")
	if err != nil {
		return err
	}
	p := &ctHelperProcess{dir: dir}
	c.helper, c.localStarted = p, true
	if err := p.startWatTunnel(ctx, c.name, cfg); err != nil {
		return err
	}
	cfg.Side = "kharej"
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	c.peerStarted = true
	_, err = s.coord.extra.exchange(ctx, c.extraWorker, ctExtraJob{Action: "join", Name: c.name, Mode: c.tr, Token: string(raw)})
	return err
}

func (w *ctExtraInstance) joinWatTunnel(ctx context.Context, link ConnTestLink, job ctExtraJob) error {
	var c config.WatTunnelConfig
	if len(job.Token) > 2048 || json.Unmarshal([]byte(job.Token), &c) != nil ||
		c.Side != "kharej" || len(c.Ports) != 1 || !strings.HasSuffix(c.Ports[0], fmt.Sprintf("=%d", link.TCP)) ||
		c.IranHost != ctIPv4Context(ctx, link.Host) ||
		wattunnelcore.Prefix+c.Method != job.Mode || c.Profile != orDefault(link.Preset, "turbo") {
		return errors.New("invalid WatTunnel test setup")
	}
	if err := wattunnelcore.Validate(c); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(w.dir, "wattunnel-")
	if err != nil {
		return err
	}
	w.name, w.mode, w.helper = job.Name, job.Mode, &ctHelperProcess{dir: dir}
	return w.helper.startWatTunnel(ctx, job.Name, c)
}
