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
	"github.com/backpack/backpack/internal/cptunnelcore"
)

func cptunnelMode(id string) bool {
	return strings.HasPrefix(id, cptunnelcore.Prefix) && cptunnelcore.LabelFor(id) != ""
}

func (p *ctHelperProcess) startCPTunnel(ctx context.Context, name string, c config.CPTunnelConfig) error {
	if err := cptunnelcore.Validate(c); err != nil {
		return err
	}
	var body bytes.Buffer
	if err := toml.NewEncoder(&body).Encode(struct {
		CPTunnel config.CPTunnelConfig `toml:"cptunnel"`
	}{c}); err != nil {
		return err
	}
	p.label, p.secret = cptunnelcore.Label, c.Token
	var err error
	p.engine, err = startCTEngine(p.dir, name, body.String(), "TMPDIR="+p.dir)
	if err != nil {
		return err
	}
	return ctBackhaulStartupCheck(ctx, p)
}

func (s *ConnTestIran) setupCPTunnel(ctx context.Context, c *connTestCase) error {
	if err := s.cores.prepare(ctx, c.tr, s.link.CoreVersions); err != nil {
		return err
	}
	iran, peer := ctIPv4Context(ctx, s.link.Host), ctIPv4Context(ctx, s.Kharej())
	if iran == "" || peer == "" || iran == peer {
		return errors.New("the CP-Tunnel test requires two different endpoints")
	}
	key, err := ctunnelSecret()
	if err != nil {
		return err
	}
	s.mu.Lock()
	c.entry = ctPickPort(s.helperPorts, true)
	s.mu.Unlock()
	reply, err := s.coord.extra.exchange(ctx, c.extraWorker, ctExtraJob{Action: "port", Name: c.name, Mode: c.tr})
	if err != nil {
		return err
	}
	port := reply.Port
	if port < 1 || port >= 65535 || c.entry == 0 {
		return errors.New("no free CP-Tunnel test ports")
	}
	cfg := config.CPTunnelConfig{
		Side:         "iran",
		Method:       strings.TrimPrefix(c.tr, cptunnelcore.Prefix),
		IranHost:     iran,
		KharejHost:   peer,
		Port:         uint16(port),
		DownloadPort: uint16(port + 1),
		Token:        key,
		Profile:      cptunnelcore.Profile(s.link.Preset),
		AcceptUDP:    true,
		Ports:        []string{fmt.Sprintf("%d=%d", c.entry, s.link.TCP)},
	}
	// Start Kharej exit first so Iran's split-path client connects immediately.
	peerCfg := cfg
	peerCfg.Side, peerCfg.Ports = "kharej", nil
	raw, err := json.Marshal(peerCfg)
	if err != nil {
		return err
	}
	c.peerStarted = true
	if _, err := s.coord.extra.exchange(ctx, c.extraWorker, ctExtraJob{Action: "join", Name: c.name, Mode: c.tr, Token: string(raw)}); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(s.dir, "cptunnel-")
	if err != nil {
		return err
	}
	p := &ctHelperProcess{dir: dir}
	c.helper, c.localStarted = p, true
	return p.startCPTunnel(ctx, c.name, cfg)
}

func (w *ctExtraInstance) joinCPTunnel(ctx context.Context, link ConnTestLink, job ctExtraJob) error {
	var c config.CPTunnelConfig
	if len(job.Token) > 2048 || json.Unmarshal([]byte(job.Token), &c) != nil ||
		c.Side != "kharej" || len(c.Ports) != 0 || c.IranHost != ctIPv4Context(ctx, link.Host) ||
		cptunnelcore.Prefix+c.Method != job.Mode || c.Profile != cptunnelcore.Profile(link.Preset) {
		return errors.New("invalid CP-Tunnel test setup")
	}
	if err := cptunnelcore.Validate(c); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(w.dir, "cptunnel-")
	if err != nil {
		return err
	}
	w.name, w.mode, w.helper = job.Name, job.Mode, &ctHelperProcess{dir: dir}
	return w.helper.startCPTunnel(ctx, job.Name, c)
}
