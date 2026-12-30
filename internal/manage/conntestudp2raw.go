package manage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/udp2rawcore"
)

func udp2rawMode(id string) bool {
	return strings.HasPrefix(id, udp2rawcore.Prefix) && udp2rawcore.LabelFor(id) != ""
}

func (p *ctHelperProcess) startUDP2Raw(ctx context.Context, name string, c config.UDP2RawConfig) error {
	if err := udp2rawcore.Validate(c); err != nil {
		return err
	}
	var body bytes.Buffer
	if err := toml.NewEncoder(&body).Encode(struct {
		UDP2Raw config.UDP2RawConfig `toml:"udp2raw"`
	}{c}); err != nil {
		return err
	}
	p.label, p.secret = udp2rawcore.Label, c.Token
	p.cleanup = func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_ = udp2rawcore.CleanupFirewall(cleanupCtx, name)
	}
	var err error
	p.engine, err = startCTEngine(p.dir, name, body.String(), "TMPDIR="+p.dir)
	if err != nil {
		return err
	}
	return ctBackhaulStartupCheck(ctx, p)
}

func (s *ConnTestIran) setupUDP2Raw(ctx context.Context, c *connTestCase) error {
	if err := s.cores.prepare(ctx, c.tr, s.link.CoreVersions); err != nil {
		return err
	}
	iran, peer := ctIPv4Context(ctx, s.link.Host), ctIPv4Context(ctx, s.Kharej())
	if iran == "" || peer == "" || iran == peer {
		return errors.New("udp2raw test requires two different IPv4 endpoints")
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
	if c.entry == 0 || reply.Port < 1 || reply.Port > 65535 || reply.Port == s.link.UDP {
		return errors.New("no free udp2raw test port")
	}
	cfg := config.UDP2RawConfig{Side: "iran", Method: strings.TrimPrefix(c.tr, udp2rawcore.Prefix),
		IranHost: iran, KharejHost: peer, TunnelPort: uint16(reply.Port), Token: key,
		Listen: net.JoinHostPort("127.0.0.1", strconv.Itoa(c.entry)), Target: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.link.UDP))}
	udp2rawSettings{}.apply(&cfg)
	dir, err := os.MkdirTemp(s.dir, "udp2raw-")
	if err != nil {
		return err
	}
	p := &ctHelperProcess{dir: dir}
	c.helper, c.localStarted = p, true
	if err := p.startUDP2Raw(ctx, c.name, cfg); err != nil {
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

func (w *ctExtraInstance) joinUDP2Raw(ctx context.Context, link ConnTestLink, job ctExtraJob) error {
	var c config.UDP2RawConfig
	if len(job.Token) > 2048 || json.Unmarshal([]byte(job.Token), &c) != nil || c.Side != "kharej" ||
		c.Target != net.JoinHostPort("127.0.0.1", strconv.Itoa(link.UDP)) ||
		c.IranHost != ctIPv4Context(ctx, link.Host) || udp2rawcore.Prefix+c.Method != job.Mode || c.ManualFirewall {
		return errors.New("invalid udp2raw test configuration")
	}
	if err := udp2rawcore.Validate(c); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(w.dir, "udp2raw-")
	if err != nil {
		return err
	}
	w.name, w.mode, w.helper = job.Name, job.Mode, &ctHelperProcess{dir: dir}
	return w.helper.startUDP2Raw(ctx, job.Name, c)
}
