package manage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/paqetcore"
)

func (p *ctHelperProcess) startPaqet(ctx context.Context, name string, c config.PaqetConfig) error {
	if err := paqetcore.Validate(c); err != nil {
		return err
	}
	if err := paqetcore.Ensure(ctx); err != nil {
		return err
	}
	var body bytes.Buffer
	if err := toml.NewEncoder(&body).Encode(struct {
		Paqet config.PaqetConfig `toml:"paqet"`
	}{c}); err != nil {
		return err
	}
	p.label, p.secret = paqetcore.Label, c.Key
	var err error
	p.engine, err = startCTEngine(p.dir, name, body.String(), "TMPDIR="+p.dir)
	return err
}
func (s *ConnTestIran) setupPaqet(ctx context.Context, c *connTestCase) error {
	if err := s.cores.prepare(ctx, paqetcore.Transport, s.link.CoreVersions); err != nil {
		return err
	}
	reply, err := s.coord.extra.exchange(ctx, c.extraWorker, ctExtraJob{Action: "port", Name: c.name, Mode: paqetcore.Transport})
	if err != nil {
		return err
	}
	if reply.Port < 1 || reply.Port > 65535 {
		return errors.New("invalid Paqet port on Kharej")
	}
	key, err := backhaulToken()
	if err != nil {
		return err
	}
	s.mu.Lock()
	c.entry = ctPickPort(s.helperPorts, false)
	s.mu.Unlock()
	if c.entry == 0 {
		return errors.New("no free Paqet test entry")
	}
	connections, _ := setupTuningValue(paqetcore.Transport, SetupTuning{Preset: s.link.Preset})
	cfg := config.PaqetConfig{Side: "iran", IranHost: s.link.Host, KharejHost: s.Kharej(), Port: uint16(reply.Port), Key: key, Preset: s.link.Preset, Mode: "fast", Cipher: "aes", MTU: 1350, Connections: connections, Ports: []string{fmt.Sprintf("127.0.0.1:%d=127.0.0.1:%d", c.entry, s.link.TCP)}}
	if err := paqetcore.Validate(cfg); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(s.dir, "paqet-")
	if err != nil {
		return err
	}
	p := &ctHelperProcess{dir: dir}
	c.helper, c.localStarted = p, true
	if err := p.startPaqet(ctx, c.name, cfg); err != nil {
		return err
	}
	cfg.Side, cfg.Ports = "kharej", nil
	raw, _ := json.Marshal(cfg)
	c.peerStarted = true
	if _, err := s.coord.extra.exchange(ctx, c.extraWorker, ctExtraJob{Action: "join", Name: c.name, Mode: paqetcore.Transport, Token: string(raw)}); err != nil {
		return err
	}
	return ctBackhaulStartupCheck(ctx, p)
}
func (w *ctExtraInstance) joinPaqet(ctx context.Context, test ConnTestLink, job ctExtraJob) error {
	var c config.PaqetConfig
	if json.Unmarshal([]byte(job.Token), &c) != nil || c.Side != "kharej" || c.IranHost != test.Host || len(c.Ports) != 0 || c.AcceptUDP || c.Interface != "" || c.GatewayMAC != "" {
		return errors.New("invalid Paqet test setup")
	}
	expected, _ := setupTuningValue(paqetcore.Transport, SetupTuning{Preset: test.Preset})
	if c.Connections != expected || c.MTU != 1350 || c.Mode != "fast" || c.Cipher != "aes" || c.Options != (config.PaqetOptions{}) {
		return errors.New("unexpected Paqet test options")
	}
	if err := paqetcore.Validate(c); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(w.dir, "paqet-")
	if err != nil {
		return err
	}
	w.name, w.mode, w.helper = job.Name, job.Mode, &ctHelperProcess{dir: dir}
	return w.helper.startPaqet(ctx, job.Name, c)
}
