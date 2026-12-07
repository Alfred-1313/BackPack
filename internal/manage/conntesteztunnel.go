package manage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/eztunnelcore"
)

func ezTunnelMode(id string) bool {
	return strings.HasPrefix(id, eztunnelcore.Prefix) && eztunnelcore.LabelFor(id) != ""
}

func (p *ctHelperProcess) startEZTunnel(ctx context.Context, name string, c config.EZTunnelConfig) error {
	if err := eztunnelcore.Validate(c); err != nil {
		return err
	}
	var body bytes.Buffer
	if err := toml.NewEncoder(&body).Encode(struct {
		EZTunnel config.EZTunnelConfig `toml:"eztunnel"`
	}{c}); err != nil {
		return err
	}
	p.label, p.secret = eztunnelcore.Label, c.Token
	var err error
	p.engine, err = startCTEngine(p.dir, name, body.String(), "TMPDIR="+p.dir)
	if err != nil {
		return err
	}
	return ctBackhaulStartupCheck(ctx, p)
}

func (s *ConnTestIran) setupEZTunnel(ctx context.Context, c *connTestCase) error {
	if eztunnelcore.Method(c.tr) == "mirage" {
		return errors.New("Mirage needs explicitly authorized alternative source addresses; test a configured peer pair with Add Tunnel")
	}
	if err := s.cores.prepare(ctx, c.tr, s.link.CoreVersions); err != nil {
		return err
	}
	iran, iranErr := netip.ParseAddr(s.link.Host)
	peer, peerErr := netip.ParseAddr(s.Kharej())
	if iranErr != nil || peerErr != nil || iran == peer || iran.Is4() != peer.Is4() {
		return errors.New("the EZTunnel test requires two different IP endpoints of the same family")
	}
	key, err := eztunnelcore.GenerateKey()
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
	if port < 1 || port > 65535 || c.entry == 0 {
		return errors.New("no free EZTunnel test port")
	}
	cfg := config.EZTunnelConfig{Side: "iran", Direction: c.kind, Method: eztunnelcore.Method(c.tr),
		IranHost: iran.String(), KharejHost: peer.String(), Port: uint16(port), Token: key,
		Profile: orDefault(s.link.Preset, "turbo"), Ports: []string{fmt.Sprintf("127.0.0.1:%d=%d", c.entry, s.link.TCP)}}
	dir, err := os.MkdirTemp(s.dir, "eztunnel-")
	if err != nil {
		return err
	}
	p := &ctHelperProcess{dir: dir}
	c.helper, c.localStarted = p, true
	if err := p.startEZTunnel(ctx, c.name, cfg); err != nil {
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

func (w *ctExtraInstance) joinEZTunnel(ctx context.Context, link ConnTestLink, job ctExtraJob) error {
	var c config.EZTunnelConfig
	if len(job.Token) > 2048 || json.Unmarshal([]byte(job.Token), &c) != nil ||
		c.Side != "kharej" || c.AcceptUDP || len(c.Ports) != 1 ||
		c.Method == "mirage" || c.Settings != (config.EZTunnelSettings{}) ||
		c.IranHost != link.Host ||
		eztunnelcore.IDFor(c.Method) != job.Mode || c.Profile != orDefault(link.Preset, "turbo") {
		return errors.New("invalid EZTunnel test setup")
	}
	entry, valid := strings.CutPrefix(c.Ports[0], "127.0.0.1:")
	forward, target, hasTarget := strings.Cut(entry, "=")
	if !valid || !hasTarget || target != strconv.Itoa(link.TCP) {
		return errors.New("invalid EZTunnel test forwarding")
	}
	if _, err := strconv.ParseUint(forward, 10, 16); err != nil {
		return errors.New("invalid EZTunnel test entry port")
	}
	if err := eztunnelcore.Validate(c); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(w.dir, "eztunnel-")
	if err != nil {
		return err
	}
	w.name, w.mode, w.helper = job.Name, job.Mode, &ctHelperProcess{dir: dir}
	return w.helper.startEZTunnel(ctx, job.Name, c)
}
