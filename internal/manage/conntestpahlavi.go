package manage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/pahlavi"
)

func (p *ctHelperProcess) startPahlavi(ctx context.Context, name string, c config.PahlaviConfig) error {
	if err := pahlavi.Validate(c); err != nil {
		return err
	}
	if err := pahlavi.Ensure(ctx); err != nil {
		return err
	}
	var body bytes.Buffer
	if err := toml.NewEncoder(&body).Encode(struct {
		Pahlavi config.PahlaviConfig `toml:"pahlavi"`
	}{c}); err != nil {
		return err
	}
	p.label = pahlavi.Label
	var err error
	p.engine, err = startCTEngine(p.dir, name, body.String(), "TMPDIR="+p.dir)
	return err
}
func (s *ConnTestIran) setupPahlavi(ctx context.Context, c *connTestCase) error {
	if err := s.cores.prepare(ctx, pahlavi.Transport, s.link.CoreVersions); err != nil {
		return err
	}
	s.mu.Lock()
	port := ctPickPort(s.helperPorts, true)
	syncPort := ctPickPort(s.helperPorts, true)
	s.mu.Unlock()
	cfg := config.PahlaviConfig{Role: "server", IranHost: s.link.Host, Port: uint16(port), SyncPort: uint16(syncPort), Ports: []string{strconv.Itoa(s.link.TCP)}, Preset: s.link.Preset}
	cfg.Pool, _ = setupTuningValue(pahlavi.Transport, SetupTuning{Preset: s.link.Preset})
	if err := pahlavi.Validate(cfg); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(s.dir, "pahlavi-")
	if err != nil {
		return err
	}
	process := &ctHelperProcess{dir: dir}
	c.helper, c.localStarted = process, true
	if err := process.startPahlavi(ctx, c.name, cfg); err != nil {
		return err
	}
	c.entry = s.link.TCP
	cfg.Role, cfg.Ports = "client", nil
	raw, _ := json.Marshal(cfg)
	c.peerStarted = true
	if _, err := s.coord.extra.exchange(ctx, c.extraWorker, ctExtraJob{Action: "join", Name: c.name, Mode: pahlavi.Transport, Token: string(raw)}); err != nil {
		return err
	}
	return ctBackhaulStartupCheck(ctx, process)
}
func (w *ctExtraInstance) joinPahlavi(ctx context.Context, test ConnTestLink, job ctExtraJob) error {
	var c config.PahlaviConfig
	if json.Unmarshal([]byte(job.Token), &c) != nil || c.Role != "client" || c.IranHost != test.Host || c.AutoSync || len(c.Ports) != 0 {
		return errors.New("invalid Pahlavi test setup")
	}
	expected, _ := setupTuningValue(pahlavi.Transport, SetupTuning{Preset: test.Preset})
	if c.Pool != expected {
		return errors.New("unexpected Pahlavi test pool")
	}
	if err := pahlavi.Validate(c); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(w.dir, "pahlavi-")
	if err != nil {
		return err
	}
	w.name, w.mode, w.helper = job.Name, job.Mode, &ctHelperProcess{dir: dir}
	return w.helper.startPahlavi(ctx, job.Name, c)
}
