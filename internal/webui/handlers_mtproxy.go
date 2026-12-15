package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/manage"
	"github.com/backpack/backpack/internal/manage/core"
	"github.com/backpack/backpack/internal/mtproxy"
	"github.com/backpack/backpack/internal/node"
	"github.com/backpack/backpack/internal/omni"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/tunnel/portmap"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

type mtProxyPort struct {
	Public      int    `json:"public"`
	Destination int    `json:"destination"`
	Bind        string `json:"bind"`
	listen      string
	ingress     string
}

const mtProxyPahlaviCarrier = "pahlavi/tcp"

var mtProxyReverseCarriers = func() []string {
	carriers := []string{
		"tcp", "tcpmux", "sudoku", "ledger", "tide", "chameleon", "ws", "wss", "wsmux", "wssmux", "pck", "xdi", "quic", "kcp", "gost", "anytls",
		"stealth", "naive", "xhttp", "reality",
		"native/xtcpmux", "native/xwsmux", "native/dagger-http", "native/dagger-https", "native/dagger-xhttp",
		"paqet/kcp", mtProxyPahlaviCarrier,
	}
	for _, o := range backhaulpremium.Options() {
		carriers = append(carriers, "backhaul/"+o.Value)
	}
	for _, o := range daggerconnect.Options() {
		carriers = append(carriers, "dagger/"+o.Value)
	}
	for _, o := range pengutunnel.Options() {
		carriers = append(carriers, "pengu/"+o.ID)
	}
	return carriers
}()

func mtProxyEligible(t manage.Tunnel) bool {
	if t.Unrunnable != "" {
		return false
	}
	if t.Role == "iran" && strings.HasPrefix(t.Transport, "l3/") {
		return true
	}
	if t.Transport == "matrix" {
		return t.PeerAddr != "" && (t.MatrixDirection == "direct" && t.Role == "node" || t.MatrixDirection == "reverse" && t.Role == "main")
	}
	if t.Role != "server" {
		return false
	}
	if mtProxyCTunnel(t) || mtProxyCPTunnel(t) || mtProxyWatTunnel(t) || mtProxyEZTunnel(t) {
		return true
	}
	for _, carrier := range mtProxyReverseCarriers {
		if carrier == t.Transport {
			return true
		}
	}
	return false
}

func mtProxyCTunnel(t manage.Tunnel) bool {
	method, ok := strings.CutPrefix(t.Transport, "ctunnel/")
	return ok && ctunnelcore.LabelFor(method) != ""
}

func mtProxyCPTunnel(t manage.Tunnel) bool {
	method, ok := strings.CutPrefix(t.Transport, "cptunnel/")
	return ok && cptunnelcore.LabelFor(method) != ""
}

func mtProxyEZTunnel(t manage.Tunnel) bool {
	method, ok := strings.CutPrefix(t.Transport, "eztunnel/")
	return ok && eztunnelcore.LabelFor(method) != ""
}

func mtProxyWatTunnel(t manage.Tunnel) bool {
	method, ok := strings.CutPrefix(t.Transport, "wattunnel/")
	return ok && wattunnelcore.LabelFor(method) != ""
}

func mtProxyTCPRule(rule string) string {
	rule = strings.TrimSpace(rule)
	if strings.HasPrefix(rule, "udp:") || strings.HasPrefix(rule, "udp/") {
		return ""
	}
	return strings.TrimPrefix(rule, "tcp:")
}

func mtProxyPorts(t manage.Tunnel, exit, mode string) []mtProxyPort {
	out := make([]mtProxyPort, 0)
	exitIP, err := netip.ParseAddr(exit)
	if err != nil || !(exitIP.IsPrivate() || exitIP.IsLoopback()) ||
		(mode == mtproxy.ModeWeb && exit != "127.0.0.1") {
		return out
	}
	for _, rule := range t.Ports {
		rule = mtProxyTCPRule(rule)
		if rule == "" {
			continue
		}
		mappings, err := portmap.Expand([]string{rule}, exit)
		if err != nil {
			continue
		}
		for _, m := range mappings {
			if len(m.Targets) != 1 {
				continue
			}
			bind, dest, err := net.SplitHostPort(m.Targets[0])
			if err != nil || bind != exit {
				continue
			}
			host, port, err := net.SplitHostPort(m.Listen)
			if err != nil || (host != "" && net.ParseIP(host) == nil) {
				continue
			}
			if (mode == mtproxy.ModeWeb) != net.ParseIP(host).IsLoopback() {
				continue
			}
			ingress := host
			if host == "" || host == "0.0.0.0" {
				host = "127.0.0.1"
			}
			if host == "::" {
				host = "::1"
			}
			public, _ := strconv.Atoi(port)
			destination, _ := strconv.Atoi(dest)
			out = append(out, mtProxyPort{Public: public, Destination: destination,
				Bind: bind, listen: net.JoinHostPort(host, port), ingress: ingress})
		}
	}
	return out
}

type mtProxyDraft struct {
	// TLSBind is the Kharej HTTPS frontend for tunnels without a private ingress.
	// Telemt itself always listens on loopback in WEB mode.
	TLSBind string        `json:"tlsBind,omitempty"`
	TLSPort int           `json:"tlsPort,omitempty"`
	Host    string        `json:"host"`
	Public  int           `json:"public"`
	Setup   mtproxy.Setup `json:"setup"`
	Forward string        `json:"forward,omitempty"`
	Label   string        `json:"label,omitempty"`
	Limit   uint64        `json:"limit,omitempty"`
}

func (d mtProxyDraft) label(mode string) string {
	if d.Label != "" {
		return d.Label
	}
	if mode == mtproxy.ModeWeb {
		return "MTProxy WEB"
	}
	return "MTProxy"
}

func validateMTProxyLimit(limit uint64) error {
	if limit > (1<<53)-1 {
		return fmt.Errorf("enter a smaller traffic limit")
	}
	if limit != 0 {
		if _, err := exec.LookPath("nft"); err != nil {
			return fmt.Errorf("MTProxy traffic limits require nftables on Iran")
		}
	}
	return nil
}

func (d mtProxyDraft) display(port mtProxyPort) map[string]any {
	out := map[string]any{
		"address": d.Host, "public": d.Public, "destination": d.Setup.Port,
		"id": d.Setup.ID(), "domain": d.Setup.TLSHostname(), "webIp": d.Setup.WebIP,
		"link": d.Setup.Link(d.Host, d.Public), "command": d.Setup.Command(),
		"remove": "sudo backpack mtproxy remove " + d.Setup.ID(),
		"bind":   d.Setup.BindIP(), "engine": "Telemt " + mtproxy.Version,
		"ownsForward": d.Forward != "", "label": d.Label, "limit": d.Limit,
	}
	if d.Setup.Mode == "" {
		out["engine"] = "mtg " + mtproxy.LegacyVersion
	}
	if d.Setup.Mode == mtproxy.ModeWeb {
		if d.matches(port) {
			if d.TLSBind != "" {
				out["remoteTLS"] = true
				out["frontend"] = d.Setup.ForwardedTLSFrontend(d.TLSBind, d.TLSPort)
			} else {
				out["frontend"] = d.Setup.TLSFrontend(port.listen)
			}
		}
	} else {
		out["registrationSecret"] = d.Setup.RegistrationSecret()
		out["sponsor"] = d.Setup.Sponsor
	}
	return out
}

func (d mtProxyDraft) matches(p mtProxyPort) bool {
	if d.TLSBind != "" {
		return d.Setup.Mode == mtproxy.ModeWeb && d.Public == 443 && p.Public == 443 && d.TLSPort > 0 && p.Destination == d.TLSPort && p.Bind == d.TLSBind && d.Setup.Port != d.TLSPort
	}
	return p.Public == d.Public && p.Destination == d.Setup.Port && p.Bind == d.Setup.BindIP()
}

const mtProxyDraftDir = app.ConfigDir + "/mtproxy-panel"

func mtProxyModeDir(mode string) string {
	if mode == mtproxy.ModeWeb {
		return filepath.Join(mtProxyDraftDir, "web")
	}
	return mtProxyDraftDir
}

func mtProxyExit(cfg config.Config) (string, error) {
	if cfg.Matrix.Present() {
		if len(cfg.Matrix.Peers) != 1 {
			return "", fmt.Errorf("select a single Matrix peer")
		}
		return cfg.Matrix.Peers[0].IP, nil
	}
	if m, ok := pengutunnel.Find(cfg.Pengu.Mode); cfg.Pengu.Present() && ok && m.TUN {
		subnet, err := netip.ParsePrefix(cfg.Pengu.KharejTunnel)
		if err != nil {
			return "", err
		}
		return subnet.Addr().String(), nil
	}
	if cfg.L3.Enabled() && cfg.L3.Carrier != l3.CarrierPck {
		layer, err := l3.ConfigFromTable(cfg.L3)
		if err != nil {
			return "", err
		}
		return layer.PeerIP, nil
	}
	return "127.0.0.1", nil
}

func mtProxyHasProxyProtocol(cfg config.Config) bool {
	return cfg.Server.ProxyProtocol || (cfg.Backhaul.Mux != nil && cfg.Backhaul.Mux.ProxyProtocol)
}

type mtProxyTarget struct {
	tunnel manage.Tunnel
	cfg    config.Config
	exit   string
	routed bool
	gost   bool
}

func (t mtProxyTarget) nat() bool { return t.routed && t.exit != "127.0.0.1" }

func (t mtProxyTarget) webOnKharej() bool {
	return t.exit != "127.0.0.1" || t.routed || t.tunnel.IsDagger() || mtProxyCTunnel(t.tunnel) ||
		mtProxyCPTunnel(t.tunnel) || mtProxyWatTunnel(t.tunnel) || t.tunnel.Transport == mtProxyPahlaviCarrier
}

func existingMTProxyOnly(t manage.Tunnel) bool {
	return mtProxyWatTunnel(t) || mtProxyEZTunnel(t) || t.Transport == "omni-reverse-mux" || strings.HasPrefix(t.Transport, "gost-direct")
}

func loadMTProxyTarget(name string) (mtProxyTarget, error) {
	if instance, ok := strings.CutPrefix(name, "routed:bp-gost-direct-"); ok {
		return loadGOSTMTProxyTarget(name, instance)
	}
	if instance, routed := strings.CutPrefix(name, "routed:backpack-omni-"); routed {
		unit, valid := routedLogUnit(name)
		if !valid || unit != omni.ServiceName(instance) {
			return mtProxyTarget{}, fmt.Errorf("invalid OmniTunnel identity")
		}
		forward, err := manage.ReadOmniMTProxy(instance)
		if err != nil {
			return mtProxyTarget{}, err
		}
		t := manage.Tunnel{Name: instance, Role: "iran", Service: unit,
			Transport: "omni-" + forward.Mode, Ports: forward.Ports}
		return mtProxyTarget{tunnel: t, exit: forward.Exit, routed: true}, nil
	}
	if err := core.CheckName(name); err != nil {
		return mtProxyTarget{}, err
	}
	t, ok := manage.Find(name)
	if !ok || !mtProxyEligible(t) {
		return mtProxyTarget{}, fmt.Errorf("choose a tunnel that forwards TCP ports")
	}
	return loadNativeMTProxyTarget(t)
}

func loadNativeMTProxyTarget(t manage.Tunnel) (mtProxyTarget, error) {
	cfg, err := core.LoadTunnelConfig(t.Name)
	if err != nil {
		return mtProxyTarget{}, fmt.Errorf("could not read the tunnel configuration")
	}
	exit, err := mtProxyExit(cfg)
	if ip, e := netip.ParseAddr(exit); err != nil || e != nil || !(ip.IsPrivate() || exit == "127.0.0.1") {
		return mtProxyTarget{}, fmt.Errorf("could not read the private tunnel address")
	}
	return mtProxyTarget{tunnel: t, cfg: cfg, exit: exit}, nil
}

func (t mtProxyTarget) ports(mode string) []mtProxyPort {
	viaTLS := mode == mtproxy.ModeWeb && t.webOnKharej()
	if viaTLS {
		mode = mtproxy.ModeNative
	}
	ports := mtProxyPorts(t.tunnel, t.exit, mode)
	if viaTLS {
		filtered := ports[:0]
		for _, p := range ports {
			if p.Public == 443 {
				filtered = append(filtered, p)
			}
		}
		ports = filtered
	}
	if t.nat() {
		// OmniTunnel uses PREROUTING for the public ingress. Locally, verify
		// the expected MTProxy by addressing it through the private tunnel.
		for i := range ports {
			ports[i].listen = net.JoinHostPort(t.exit, strconv.Itoa(ports[i].Destination))
		}
	}
	return ports
}

func (t mtProxyTarget) apply(ctx context.Context, rule string, remove bool) error {
	if t.routed {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if t.gost {
			return fmt.Errorf("GOST forwards are managed by both endpoints")
		}
		return manage.ApplyOmniMTProxyForward(ctx, t.tunnel.Name, rule, remove)
	}
	return manage.ApplyMTProxyForward(t.tunnel, rule, remove)
}

func mtProxyStatePath(target mtProxyTarget, mode string) string {
	dir := mtProxyModeDir(mode)
	if target.gost {
		dir = filepath.Join(dir, "gost")
	} else if target.routed {
		dir = filepath.Join(dir, "omni")
	}
	return filepath.Join(dir, target.tunnel.Name+".json")
}

var mtProxyMu sync.Mutex

func (s *server) handleMTProxy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	name, mode := r.URL.Query().Get("name"), r.URL.Query().Get("mode")
	if mode == "" {
		mode = mtproxy.ModeNative
	}
	if mode != mtproxy.ModeNative && mode != mtproxy.ModeWeb {
		http.Error(w, "unknown MTProxy mode", http.StatusBadRequest)
		return
	}
	mtProxyMu.Lock()
	locked := true
	defer func() {
		if locked {
			mtProxyMu.Unlock()
		}
	}()
	target, err := loadMTProxyTarget(name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	t, cfg, exit := target.tunnel, target.cfg, target.exit
	ports := target.ports(mode)
	var note string
	viaTLS := mode == mtproxy.ModeWeb && target.webOnKharej()
	proxyBind := exit
	if viaTLS {
		proxyBind = "127.0.0.1"
	}
	samePort := cfg.Pahlavi.Present() && !viaTLS
	if cfg.Pahlavi.Present() && cfg.Pahlavi.AutoSync {
		note = "Turn off Pahlavi AutoSync to reserve a TCP port for MTProxy."
	}
	if existingMTProxyOnly(t) && len(ports) == 0 {
		note = "Set up a dedicated TCP forward on both ends first."
		if viaTLS {
			note = "WEB needs a dedicated TCP forward from port 443 on Iran. Apply the tunnel setup on both ends first."
		}
	}
	if cfg.Dagger.LoopbackOnly {
		note = "This tunnel is restricted to local connections."
	}
	if mtProxyHasProxyProtocol(cfg) {
		ports = nil
		note = "Choose a tunnel with PROXY protocol disabled."
	}

	var pair manage.Pair
	var run node.Runner
	if !target.routed && s.nodes != nil {
		pair, _ = manage.PairFor(name)
		run = s.nodes.Runner()
	}
	managed := pair.Node != "" && run != nil
	udp := (cfg.Server.BindAddr != "" && cfg.Server.ForwardsUDP()) || cfg.L3.AcceptUDP || cfg.CTunnel.Present() || (cfg.CPTunnel.Present() && cfg.CPTunnel.AcceptUDP)
	reserved := routedPortReservations(os.DirFS(app.ConfigDir), os.DirFS(app.ServiceDir), name)
	otherMode := mtproxy.ModeNative
	if mode == mtproxy.ModeNative {
		otherMode = mtproxy.ModeWeb
	}
	var other mtProxyDraft
	if err := app.LoadState(mtProxyStatePath(target, otherMode), &other); err != nil {
		http.Error(w, "could not read the other MTProxy setup", http.StatusInternalServerError)
		return
	}
	plan := func(public, destination int) (mtProxyPort, string, error) {
		if note != "" {
			return mtProxyPort{}, "", fmt.Errorf("%s", note)
		}
		if other.Public != 0 && (other.Public == public || other.Setup.BindIP() == proxyBind && other.Setup.Port == destination) {
			return mtProxyPort{}, "", fmt.Errorf("choose separate ports for the two MTProxy modes")
		}
		if viaTLS {
			tlsPort := 443
			if p, err := chooseMTProxyPort(ports, 443); err == nil {
				tlsPort = p.Destination
			}
			if public != 443 || destination < 0 || destination > 65535 || destination == tlsPort {
				return mtProxyPort{}, "", fmt.Errorf("WEB needs TCP 443 on Iran and a different local Telemt port on Kharej")
			}
			return planMTProxyForward(t, ports, 443, tlsPort, exit, mtproxy.ModeNative, udp, reserved)
		}
		return planMTProxyForward(t, ports, public, destination, exit, mode, udp, reserved)
	}

	path := mtProxyStatePath(target, mode)
	var draft mtProxyDraft
	if err := app.LoadState(path, &draft); err != nil {
		http.Error(w, "could not read the saved MTProxy setup", http.StatusInternalServerError)
		return
	}
	saved := draft.Setup.Validate() == nil && mtproxy.ValidPublicHost(draft.Host)
	current, _ := chooseMTProxyPort(ports, draft.Public)
	if saved && !draft.matches(current) && note == "" {
		note = "The private address or forwarding rule has changed. Remove this setup and create it again."
	}

	switch r.Method {
	case http.MethodGet:
		locked = false
		mtProxyMu.Unlock()
		out := map[string]any{"ports": ports, "host": panelHost(r), "version": mtproxy.Version, "note": note,
			"name": t.Name, "routed": target.routed, "bind": exit, "managed": managed, "samePort": samePort,
			"webOnKharej": viaTLS, "existingOnly": existingMTProxyOnly(t), "active": manage.IsActive(t.Service)}
		if saved {
			out["proxy"] = draft.display(current)
			out["quota"] = s.mtProxyTraffic.status(name, draft, mode)
		}
		writeJSON(w, out)
	case http.MethodPost:
		var req struct {
			Action               string `json:"action"`
			Host                 string `json:"host"`
			Domain               string `json:"domain"`
			Port                 int    `json:"port"`
			WebIP                string `json:"webIp"`
			Sponsor              string `json:"sponsor"`
			Destination          int    `json:"destination"`
			SkipDestinationCheck bool   `json:"skipDestinationCheck"`
			PortResult           string `json:"portResult"` // Accepted from older panels. Join checks the port directly.
			ID                   string `json:"id"`
			Confirmed            bool   `json:"confirmed"`
			Label                string `json:"label"`
			Limit                uint64 `json:"limit"`
		}
		if err := decodeJSON(w, r, &req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch req.Action {
		case "check-ports":
			locked = false
			mtProxyMu.Unlock()
			errors := map[string]string{}
			reusesForward := saved && draft.Forward != "" && draft.matches(current) && req.Port == draft.Public
			if _, _, err := plan(req.Port, req.Destination); req.Port != 0 && err != nil && !reusesForward {
				errors["public"] = err.Error()
			}
			if managed && req.Destination != 0 && !req.SkipDestinationCheck {
				if saved && req.Destination == draft.Setup.Port && proxyBind == draft.Setup.BindIP() {
					errors["destinationHint"] = "This port will be checked after the current proxy is removed."
				} else {
					check := mtproxy.PortCheck{Bind: proxyBind, Port: req.Destination}
					var status mtproxy.PortStatus
					if err := run.Call(pair.Node, node.OpMTProxyPort, check, &status); err != nil {
						errors["destinationHint"] = "The setup command will check this port on Kharej."
					} else if status.Busy {
						errors["destination"] = mtProxyBusy(status.Port)
					}
				}
			}
			writeJSON(w, errors)
		case "random-public":
			if viaTLS || existingMTProxyOnly(t) {
				if len(ports) > 0 {
					start := rand.IntN(len(ports))
					for i := range ports {
						p := ports[(start+i)%len(ports)]
						if p.Public != other.Public {
							writeJSON(w, map[string]int{"port": p.Public, "destination": p.Destination})
							return
						}
					}
				}
				http.Error(w, "choose a supported TCP forward first", http.StatusConflict)
				return
			}
			for i := 0; i < 16; i++ {
				p := manage.SuggestPort()
				if p == 0 {
					break
				}
				if _, _, err := plan(p, req.Destination); err == nil {
					writeJSON(w, map[string]int{"port": p})
					return
				}
			}
			http.Error(w, "could not find a free port on Iran", http.StatusConflict)
		case "random-destination":
			locked = false
			mtProxyMu.Unlock()
			if managed {
				var status mtproxy.PortStatus
				if err := run.Call(pair.Node, node.OpMTProxyPort, mtproxy.PortCheck{Bind: proxyBind}, &status); err == nil {
					writeJSON(w, map[string]any{"port": status.Port, "checked": true})
					return
				}
			}
			// This is only a suggestion. Join binds the exact destination on
			// Kharej before attempting installation.
			port := 49152 + rand.IntN(16384)
			writeJSON(w, map[string]any{"port": port, "checked": false})
		case "quota":
			if !saved || req.ID != draft.Setup.ID() {
				http.Error(w, "the MTProxy setup changed. Reopen this dialog and try again", http.StatusConflict)
				return
			}
			if err := validateMTProxyLimit(req.Limit); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			before := draft
			draft.Limit = req.Limit
			if err := writeMTProxyDraft(path, draft); err != nil {
				http.Error(w, "could not save the MTProxy traffic limit", http.StatusInternalServerError)
				return
			}
			ctx := context.WithoutCancel(r.Context())
			if err := s.mtProxyTraffic.refresh(ctx); err != nil {
				if writeMTProxyDraft(path, before) == nil {
					_ = s.mtProxyTraffic.refresh(ctx)
				}
				http.Error(w, "could not apply the MTProxy traffic limit: "+err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, s.mtProxyTraffic.status(name, draft, mode))
		case "create":
			if saved {
				http.Error(w, "remove the current MTProxy setup before creating another one on this tunnel", http.StatusConflict)
				return
			}
			label := strings.TrimSpace(req.Label)
			if utf8.RuneCountInString(label) > 48 || strings.ContainsFunc(label, unicode.IsControl) {
				http.Error(w, "enter a proxy name of up to 48 characters", http.StatusBadRequest)
				return
			}
			if err := validateMTProxyLimit(req.Limit); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			port, forward, err := plan(req.Port, req.Destination)
			if err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.Host), "."))
			if !mtproxy.ValidPublicHost(host) {
				http.Error(w, "enter the public address", http.StatusBadRequest)
				return
			}
			setupPort := port.Destination
			if viaTLS {
				setupPort = req.Destination
				if other.Public != 0 && other.Setup.Port == port.Destination && other.Setup.BindIP() == port.Bind {
					http.Error(w, "the HTTPS port is already reserved by Fake TLS", http.StatusConflict)
					return
				}
			} else if other.TLSBind == proxyBind && other.TLSPort == setupPort {
				http.Error(w, "the destination is reserved by the WEB frontend", http.StatusConflict)
				return
			}
			if other.Public != 0 && other.Setup.BindIP() == proxyBind && other.Setup.Port == setupPort {
				http.Error(w, "choose separate ports for the two MTProxy modes", http.StatusConflict)
				return
			}
			check := mtproxy.PortCheck{Bind: proxyBind, Port: setupPort}
			if managed {
				var status mtproxy.PortStatus
				if err := run.Call(pair.Node, node.OpMTProxyPort, check, &status); err == nil && status.Busy {
					http.Error(w, mtProxyBusy(status.Port), http.StatusConflict)
					return
				}
			}
			domain := req.Domain
			if mode == mtproxy.ModeWeb {
				domain = host
			} else if port.Public == 443 && strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(domain), "."), host) {
				http.Error(w, "choose a TLS hostname that will not forward back to this proxy", http.StatusBadRequest)
				return
			}
			setup, err := mtproxy.NewProxy(mode, setupPort, proxyBind, domain, req.WebIP, req.Sponsor)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			draft = mtProxyDraft{Host: host, Public: port.Public, Setup: setup, Forward: forward, Label: label, Limit: req.Limit}
			if viaTLS {
				draft.TLSBind = exit
				draft.TLSPort = port.Destination
			}
			if err := writeMTProxyDraft(path, draft); err != nil {
				http.Error(w, "could not save the MTProxy setup", http.StatusInternalServerError)
				return
			}
			if forward != "" {
				if err := target.apply(r.Context(), forward, false); err != nil {
					_ = os.Remove(path)
					http.Error(w, err.Error(), http.StatusConflict)
					return
				}
			}
			s.tunnelList.invalidate()
			writeJSON(w, draft.display(port))
		case "sponsor":
			tag := strings.ToLower(strings.TrimSpace(req.Sponsor))
			if mode != mtproxy.ModeNative || !saved || (tag != "" && !mtproxy.ValidTag(tag)) {
				http.Error(w, "enter the sponsor tag from @MTProxybot", http.StatusBadRequest)
				return
			}
			draft.Setup.Mode, draft.Setup.Sponsor = mtproxy.ModeNative, tag
			saveMTProxy(w, path, draft, current)
		case "check":
			if !saved || !draft.matches(current) {
				http.Error(w, "the saved TCP forwarding rule is unavailable", http.StatusConflict)
				return
			}
			if s.mtProxyTraffic.status(name, draft, mode).Hit {
				http.Error(w, "this proxy has reached its traffic limit", http.StatusConflict)
				return
			}
			locked = false
			mtProxyMu.Unlock()
			var elapsed time.Duration
			var err error
			if draft.TLSBind != "" {
				elapsed, err = draft.Setup.CheckForwardedWeb(r.Context(), current.listen)
			} else if mode == mtproxy.ModeWeb {
				elapsed, err = draft.Setup.CheckWeb(r.Context(), current.listen)
			} else {
				elapsed, err = draft.Setup.CheckPath(r.Context(), current.listen)
			}
			if err != nil {
				http.Error(w, fmt.Sprintf("MTProxy check failed. %s", err), http.StatusBadGateway)
				return
			}
			writeJSON(w, map[string]int64{"ms": elapsed.Milliseconds()})
		case "remove", "clear":
			if saved && req.ID != draft.Setup.ID() {
				http.Error(w, "the MTProxy setup changed. Reopen this dialog and try again", http.StatusConflict)
				return
			}
			if saved && req.Action == "remove" && managed {
				if err := run.Call(pair.Node, node.OpMTProxyRemove, draft.Setup.ID(), nil); err != nil {
					http.Error(w, err.Error(), http.StatusBadGateway)
					return
				}
			} else if saved && !req.Confirmed {
				http.Error(w, "confirm that the proxy was removed from Kharej or the setup was never run", http.StatusBadRequest)
				return
			}
			if saved && draft.Forward != "" {
				if err := target.apply(r.Context(), draft.Forward, true); err != nil {
					http.Error(w, err.Error(), http.StatusConflict)
					return
				}
			}
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				http.Error(w, "could not remove the saved MTProxy setup", http.StatusInternalServerError)
				return
			}
			s.tunnelList.invalidate()
			writeJSON(w, map[string]bool{"cleared": true})
		default:
			http.Error(w, "unknown MTProxy action", http.StatusBadRequest)
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func saveMTProxy(w http.ResponseWriter, path string, draft mtProxyDraft, port mtProxyPort) {
	if err := writeMTProxyDraft(path, draft); err != nil {
		http.Error(w, "could not save the MTProxy setup", http.StatusInternalServerError)
		return
	}
	writeJSON(w, draft.display(port))
}

func writeMTProxyDraft(path string, draft mtProxyDraft) error {
	data, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return app.WriteFileAtomic(path, data, 0600)
}

func mtProxyBusy(port int) string {
	return fmt.Sprintf("Port %d (TCP) is already in use on Kharej.", port)
}

func planMTProxyForward(t manage.Tunnel, ports []mtProxyPort, public, destination int, exit, mode string, udp bool, reserved string) (mtProxyPort, string, error) {
	if public < 1 || public > 65535 || destination < 0 || destination > 65535 {
		return mtProxyPort{}, "", fmt.Errorf("enter port numbers from 1 to 65535")
	}
	if t.Transport == mtProxyPahlaviCarrier && destination != 0 && destination != public {
		return mtProxyPort{}, "", fmt.Errorf("Pahlavi requires the same MTProxy port on Iran and Kharej")
	}
	existing, err := chooseMTProxyPort(ports, public)
	if err == nil && (destination == 0 || destination == existing.Destination) {
		return existing, "", nil
	}
	host := ""
	if mode == mtproxy.ModeWeb {
		host = "127.0.0.1"
	}
	if destination == 0 {
		destination = public
	}
	listen := net.JoinHostPort(host, strconv.Itoa(public))
	if existingMTProxyOnly(t) {
		return mtProxyPort{}, "", fmt.Errorf("Add this TCP forward in Edit Tunnel and apply its Setup command on Kharej first.")
	}
	for _, rule := range t.Ports {
		rule = mtProxyTCPRule(rule)
		if rule == "" {
			continue
		}
		left, _, _ := strings.Cut(rule, "=")
		mappings, _ := portmap.Expand([]string{left}, exit)
		for _, mapping := range mappings {
			other, port, _ := net.SplitHostPort(mapping.Listen)
			if port == strconv.Itoa(public) && (other == host || host == "" || other == "" || other == "0.0.0.0" || other == "::") {
				return mtProxyPort{}, "", fmt.Errorf("Port %d already forwards to a service on this tunnel. Choose a separate port on Iran.", public)
			}
		}
	}
	left := strings.TrimPrefix(listen, ":")
	control := ""
	if t.Role == "server" && t.CTunnelDirection != "direct" && !mtProxyCPTunnel(t) {
		control = t.Addr
	}
	check := manage.CheckForwardPorts(manage.ForwardPortCheck{
		Ports: left, TCP: true, UDP: udp, TunnelPort: control, TunnelTransport: t.Transport, Reserved: reserved,
	})
	if check.Ports != "" {
		return mtProxyPort{}, "", fmt.Errorf("%s", check.Ports)
	}
	rule := left + "=" + net.JoinHostPort(exit, strconv.Itoa(destination))
	if mtProxyCTunnel(t) || mtProxyCPTunnel(t) || t.IsDagger() || strings.HasPrefix(t.Transport, "pengu/") {
		rule = left + "=" + strconv.Itoa(destination)
	}
	return mtProxyPort{Public: public, Destination: destination, Bind: exit, listen: net.JoinHostPort("127.0.0.1", strconv.Itoa(public))}, rule, nil
}

func chooseMTProxyPort(ports []mtProxyPort, port int) (mtProxyPort, error) {
	var selected mtProxyPort
	for _, p := range ports {
		if p.Public != port {
			continue
		}
		if selected.Public != 0 {
			return mtProxyPort{}, fmt.Errorf("the forwarding port is configured on multiple addresses")
		}
		selected = p
	}
	if selected.Public == 0 {
		return mtProxyPort{}, fmt.Errorf("the forwarding port is not configured for MTProxy")
	}
	return selected, nil
}
