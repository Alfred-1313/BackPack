package manage

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/nativebackhaul"
)

const ctBackhaulPrefix = "native-"
const ctBackhaulIPX = backhaulpremium.Prefix + "tun-ipx"

func ctBackhaulMode(id string) (backhaulpremium.Option, bool, bool) {
	if trafficIPXProfile(id) != "" {
		id = ctBackhaulIPX
	}
	if value, native := strings.CutPrefix(id, ctBackhaulPrefix); native {
		option, ok := nativebackhaul.Find(value)
		return option, true, ok
	}
	if value, external := strings.CutPrefix(id, backhaulpremium.Prefix); external {
		option, ok := backhaulpremium.Find(value)
		return option, false, ok
	}
	return backhaulpremium.Option{}, false, false
}

func ctBackhaulTransport(id string) bool {
	_, _, ok := ctBackhaulMode(id)
	return ok
}

func ctBackhaulCases() []*connTestCase {
	var cases []*connTestCase
	for _, item := range BackhaulOptions() {
		cases = append(cases, &connTestCase{kind: item.Direction, tr: item.ID, extra: true})
	}
	return cases
}

func ctBackhaulLabel(tr string) string {
	if profile := trafficIPXProfile(tr); profile != "" {
		return "TUN / IPX (" + strings.ToUpper(profile) + ")"
	}
	item, _, ok := ctBackhaulMode(tr)
	if !ok {
		return tr
	}
	return item.Label
}

func backhaulTUNAvailable(address string) error {
	prefix, err := netip.ParsePrefix(address)
	if err != nil {
		return err
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	for _, raw := range addrs {
		existing, err := netip.ParsePrefix(raw.String())
		if err == nil && (existing.Contains(prefix.Addr()) || prefix.Contains(existing.Addr())) {
			return fmt.Errorf("Backhaul TUN subnet %s overlaps an existing interface", prefix.Masked())
		}
	}
	return nil
}

func ctBackhaulPair(name string) (string, string) {
	near, far := ctDaggerTUNPair(name)
	return near + "/30", far + "/30"
}

func (p *ctHelperProcess) startBackhaul(ctx context.Context, name string, c config.BackhaulConfig, ca string) error {
	validate := nativebackhaul.Validate
	if !c.Native {
		if err := backhaulpremium.BinaryStatus(); err != nil {
			return err
		}
		validate = backhaulpremium.Validate
		if c.Mode == "tun-ipx" {
			local := c.IranHost
			if c.Role == "client" {
				local = c.KharejIP
			}
			if _, err := backhaulpremium.LocalInterface(local); err != nil {
				return err
			}
		}
	}
	if err := validate(c); err != nil {
		return err
	}
	var doc bytes.Buffer
	if err := toml.NewEncoder(&doc).Encode(struct {
		Backhaul config.BackhaulConfig `toml:"backhaul"`
	}{Backhaul: c}); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p.label, p.secret = "BackPack", c.Token
	if !c.Native {
		p.label, p.licenseExitCode = "Backhaul Premium", backhaulpremium.LicenseExitCode
	}
	env := []string{"TMPDIR=" + p.dir}
	if ca != "" {
		if !x509.NewCertPool().AppendCertsFromPEM([]byte(ca)) {
			return errors.New("invalid Backhaul TLS test certificate")
		}
		trust := filepath.Join(p.dir, "test-ca.pem")
		if err := os.WriteFile(trust, []byte(ca), 0600); err != nil {
			return err
		}
		env = append(env, "SSL_CERT_FILE="+trust)
	}
	var err error
	p.engine, err = startCTEngine(p.dir, name, doc.String(), env...)
	return err
}

func (s *ConnTestIran) setupBackhaul(ctx context.Context, c *connTestCase, tr string) error {
	option, native, ok := ctBackhaulMode(tr)
	if !ok {
		return errors.New("unknown Backhaul test transport")
	}
	mode := option.Value
	ipx := mode == "tun-ipx"
	tun := backhaulpremium.IsTUN(mode)
	token, err := backhaulToken()
	if err != nil {
		return err
	}
	cfg := config.BackhaulConfig{Native: native, Role: "server", Mode: mode, IranHost: s.link.Host, Token: token}
	s.mu.Lock()
	port := uint16(ctPickPort(s.helperPorts, true))
	if ipx {
		cfg.HealthPort = port
	} else {
		cfg.Port = port
		if tun && !native {
			cfg.HealthPort = uint16(ctPickPort(s.helperPorts, true))
		}
	}
	if !tun {
		c.entry = ctPickPort(s.helperPorts, false)
	}
	s.mu.Unlock()
	if !native {
		value, err := setupTuningValue(tr, SetupTuning{Preset: s.link.Preset})
		if err != nil {
			return err
		}
		switch mode {
		case "tun-ipx":
			cfg.KharejIP, cfg.IPXProfile, cfg.MTU = s.Kharej(), trafficIPXProfile(tr), value
		case "tun-tcp":
			cfg.PacketQueue = value
		default:
			cfg.Lanes = value
		}
	}
	if tun {
		cfg.IranTunnel, cfg.KharejTunnel = ctBackhaulPair(c.name)
		if err := backhaulTUNAvailable(cfg.IranTunnel); err != nil {
			return err
		}
		far, _ := netip.ParsePrefix(cfg.KharejTunnel)
		c.peerIP = far.Addr().String()
	} else {
		if c.entry == 0 {
			return errors.New("no free tunnel forwarding port")
		}
		cfg.Ports = []string{fmt.Sprintf("127.0.0.1:%d=127.0.0.1:%d", c.entry, s.link.TCP)}
	}
	dir, err := os.MkdirTemp(s.dir, "backhaul-")
	if err != nil {
		return err
	}
	process := &ctHelperProcess{dir: dir}
	c.helper, c.localStarted = process, true
	var ca string
	if !native && backhaulpremium.UsesTLS(mode) {
		cfg.CertFile, cfg.KeyFile, ca, err = ctCertificate(dir, c.name, cfg.IranHost)
		if err != nil {
			return err
		}
		if mode == "anytls" {
			cfg.TLSSNI = "conntest.backpack.invalid"
		}
	}
	if err := process.startBackhaul(ctx, c.name, cfg, ""); err != nil {
		return err
	}
	c.peerStarted = true
	_, err = s.coord.extra.exchange(ctx, c.extraWorker, ctExtraJob{
		Action: "join", Mode: tr, Name: c.name, Token: backhaulPeerToken(c.name, cfg, ca),
	})
	if err == nil {
		if exited, detail := process.startupFailure(); exited {
			err = errors.New(detail)
		}
	}
	return err
}

func (w *ctExtraInstance) joinBackhaul(ctx context.Context, link ConnTestLink, job ctExtraJob) error {
	var peer backhaulLink
	data, err := base64.RawURLEncoding.DecodeString(job.Token)
	if err != nil || json.Unmarshal(data, &peer) != nil || peer.Name != job.Name {
		return errors.New("invalid Backhaul test setup")
	}
	c := peer.Side
	option, native, ok := ctBackhaulMode(job.Mode)
	mode := option.Value
	if !ok || c.Native != native || c.Role != "client" || c.Mode != mode || c.IranHost != link.Host || len(c.Ports) != 0 ||
		(!native && backhaulpremium.UsesTLS(mode)) != (peer.CA != "") ||
		mode == "tun-ipx" && (c.Port != 0 || c.IPXProfile != trafficIPXProfile(job.Mode)) {
		return errors.New("unexpected Backhaul test configuration")
	}
	if backhaulpremium.IsTUN(mode) {
		near, far := ctBackhaulPair(job.Name)
		if c.IranTunnel != near || c.KharejTunnel != far {
			return errors.New("unexpected Backhaul test subnet")
		}
		if err := backhaulTUNAvailable(far); err != nil {
			return err
		}
	}
	dir, err := os.MkdirTemp(w.dir, "backhaul-")
	if err != nil {
		return err
	}
	w.name, w.mode, w.helper = job.Name, job.Mode, &ctHelperProcess{dir: dir}
	if err := w.helper.startBackhaul(ctx, job.Name, c, peer.CA); err != nil {
		return err
	}
	if !backhaulpremium.IsTUN(mode) {
		return ctBackhaulStartupCheck(ctx, w.helper)
	}
	far, _ := netip.ParsePrefix(c.KharejTunnel)
	address := net.JoinHostPort(far.Addr().String(), fmt.Sprint(link.L3))
	echoCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for echoCtx.Err() == nil {
		if l, err := net.Listen("tcp4", address); err == nil {
			w.echo = &ctEchoes{source: w.source}
			w.echo.add(l)
			go ctServeTCPEcho(l, w.echo)
			return ctBackhaulStartupCheck(ctx, w.helper)
		}
		if exited, detail := w.helper.startupFailure(); exited {
			return errors.New(detail)
		}
		ctSleep(echoCtx, 250*time.Millisecond)
	}
	return fmt.Errorf("%s did not bring up the Kharej TUN interface", w.helper.label)
}

func ctBackhaulStartupCheck(ctx context.Context, process *ctHelperProcess) error {
	window, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for window.Err() == nil {
		if failed, detail := process.startupFailure(); failed {
			return errors.New(detail)
		}
		ctSleep(window, 200*time.Millisecond)
	}
	return ctx.Err()
}
