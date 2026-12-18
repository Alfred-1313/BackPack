package manage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/daggerconnect"
	"github.com/backpack/backpack/internal/enginectl"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/manage/tunnelspec"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/nativebackhaul"
	"github.com/backpack/backpack/internal/pahlavi"
	"github.com/backpack/backpack/internal/paqetcore"
	"github.com/backpack/backpack/internal/peerprobe"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/udp2rawcore"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

const kharejPeerDriver = "backpack-kharej"

func kharejSwitchTable(cfg config.Config) string {
	switch {
	case cfg.L3.Mode == "dial" || cfg.L3.Carrier == l3.CarrierEasyTier && cfg.L3.EasyTierReverse && cfg.L3.Mode == "listen":
		switch cfg.L3.Carrier {
		case l3.CarrierGRE, l3.CarrierIP6GRE, l3.CarrierGRETAP, l3.CarrierL2TPv3, l3.CarrierWaterWall:
			return "l3"
		case "pck", "xdi", "sni", "spoof", l3.CarrierEasyTier:
			if cfg.L3.Token != "" {
				return "l3"
			}
		}
	case cfg.Server.BindAddr != "" && cfg.Server.Token != "":
		return "server"
	case cfg.Backhaul.Role == "server":
		if cfg.Backhaul.Native && nativebackhaul.Validate(cfg.Backhaul) == nil ||
			!cfg.Backhaul.Native && backhaulpremium.Validate(cfg.Backhaul) == nil {
			return "backhaul"
		}
	case cfg.Pahlavi.Role == "server" && pahlavi.Validate(cfg.Pahlavi) == nil:
		return "pahlavi"
	case cfg.Paqet.Side == "iran" && paqetcore.Validate(cfg.Paqet) == nil:
		return "paqet"
	case cfg.Dagger.Role == "server":
		return "dagger"
	case cfg.Pengu.Side == "iran" && pengutunnel.Validate(cfg.Pengu) == nil:
		return "pengu"
	case cfg.UDP2Raw.Side == "iran" && udp2rawcore.Validate(cfg.UDP2Raw) == nil:
		return "udp2raw"
	case cfg.CPTunnel.Side == "iran" && cptunnelcore.Validate(cfg.CPTunnel) == nil:
		return "cptunnel"
	case cfg.CTunnel.Side == "iran" && ctunnelcore.Validate(cfg.CTunnel) == nil:
		return "ctunnel"
	case cfg.WatTunnel.Side == "iran" && wattunnelcore.Validate(cfg.WatTunnel) == nil:
		return "wattunnel"
	case cfg.EZTunnel.Side == "iran" && eztunnelcore.Validate(cfg.EZTunnel) == nil:
		return "eztunnel"
	}
	return ""
}

// PrepareKharejSetup authorizes changing the peer of this specific config.
// Nothing is written until the new Kharej has prepared its local service.
func PrepareKharejSetup(ctx context.Context, name, requestedHost string) (SetupLinkInfo, error) {
	if !validName(name) {
		return SetupLinkInfo{}, errors.New("invalid tunnel name")
	}
	raw, err := os.ReadFile(app.ConfigPath(name))
	if err != nil {
		return SetupLinkInfo{}, err
	}
	var cfg config.Config
	if _, err := toml.Decode(string(raw), &cfg); err != nil {
		return SetupLinkInfo{}, err
	}
	table := kharejSwitchTable(cfg)
	if table == "" {
		return SetupLinkInfo{}, errors.New("this tunnel cannot switch Kharej through Setup")
	}
	kind, host := "direct", strings.Trim(strings.TrimSpace(requestedHost), "[]")
	portless := table == "l3" && l3.PortlessLinkCarrier(cfg.L3.Carrier)
	dialHost := host
	switch {
	case table == "backhaul":
		kind, host = backhaulShare(name, cfg.Backhaul).Kind, cfg.Backhaul.IranHost
		dialHost = orDefault(dialHost, host)
	case table == "pahlavi":
		kind, host = "reverse", cfg.Pahlavi.IranHost
	case table == "paqet":
		host = cfg.Paqet.IranHost
	case table == "dagger":
		kind, host = daggerShare(name, cfg.Dagger).Kind, cfg.Dagger.IranIP
		if cfg.Dagger.Flavor == "dc6" {
			host = cfg.Dagger.IranIPv6
		}
	case table == "pengu":
		kind, host = cfg.Pengu.Direction, cfg.Pengu.IranHost
		if _, err := netip.ParseAddr(host); err != nil {
			host, err = setupPublicAddress(cfg.Pengu.Family)
			if err != nil {
				return SetupLinkInfo{}, err
			}
		}
	case table == "udp2raw":
		host = cfg.UDP2Raw.IranHost
	case table == "l3" && cfg.L3.Carrier == l3.CarrierEasyTier && cfg.L3.EasyTierReverse:
		kind = "reverse"
		if host == "" && strings.HasPrefix(cfg.L3.Addr, "[::]") {
			host, err = setupPublicAddress("ipv6")
		}
	case table == "cptunnel":
		kind, host = "direct", cfg.CPTunnel.IranHost
	case table == "ctunnel":
		kind, host = cfg.CTunnel.Direction, cfg.CTunnel.IranHost
	case table == "wattunnel":
		kind, host = cfg.WatTunnel.Direction, cfg.WatTunnel.IranHost
	case table == "eztunnel":
		kind, host = cfg.EZTunnel.Direction, cfg.EZTunnel.IranHost
	case portless:
		host = greShareHost(host, directSpecFrom(name, cfg.L3))
		dialHost = host
	case table == "server":
		kind = "reverse"
		dialHost = orDefault(LinkDial(name), host)
	case host == "":
		oldHost, _, _ := net.SplitHostPort(cfg.L3.Addr)
		if ip := net.ParseIP(oldHost); ip != nil && ip.To4() == nil {
			host, err = setupPublicAddress("ipv6")
		}
	}
	if err != nil {
		return SetupLinkInfo{}, err
	}
	if _, err := netip.ParseAddr(host); err != nil {
		host = linkHost()
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || ip.Zone() != "" || !ip.IsGlobalUnicast() {
		return SetupLinkInfo{}, errors.New("could not determine Iran's reachable address for Setup")
	}
	host = ip.Unmap().String()
	if portless && !l3.GREEndpointMatches(cfg.L3.Carrier, net.ParseIP(host)) {
		return SetupLinkInfo{}, errors.New("could not determine Iran's reachable address in the tunnel's IP family")
	}
	dialHost = orDefault(dialHost, host)
	hours, minute := ScheduledRestart(name)
	extras := linkExtras{hosts: LinkHosts(name), edge: LinkEdge(name), restartHours: hours, restartMinute: minute}
	stage, err := beginPeerJoinAt(ctx, host, name, kind, func(_ context.Context, _, peer string) (peerJoinResult, error) {
		if sameGREEndpoint(host, peer) {
			return peerJoinResult{}, errors.New("run this command on Kharej")
		}
		if _, err := netip.ParseAddr(peer); err != nil || (net.ParseIP(peer).To4() != nil) != (ip.Unmap().Is4()) {
			return peerJoinResult{}, errors.New("run Setup from a Kharej address in the same IP family")
		}
		if sameGREEndpoint(configuredKharej(cfg), peer) {
			current, err := os.ReadFile(app.ConfigPath(name))
			if err != nil || !bytes.Equal(current, raw) {
				return peerJoinResult{}, errors.New("the tunnel changed. Reopen Setup link in the Iran panel")
			}
			setup, err := shareLinkWith(name, dialHost, cfg, extras)
			return peerJoinResult{Link: setup}, err
		}
		updated, err := kharejSwitchConfig(raw, cfg, peer)
		if err != nil {
			return peerJoinResult{}, err
		}
		var next config.Config
		if _, err := toml.Decode(updated, &next); err != nil {
			return peerJoinResult{}, err
		}
		if table == "backhaul" && next.Backhaul.Mode != "tun-ipx" {
			next.Backhaul.IranHost = dialHost
		}
		setup, err := shareLinkWith(name, dialHost, next, extras)
		if err != nil {
			return peerJoinResult{}, err
		}
		confirm, err := beginPeerJoinAt(ctx, host, name, kind, func(joinCtx context.Context, _, from string) (peerJoinResult, error) {
			if !sameGREEndpoint(from, peer) {
				return peerJoinResult{}, errors.New("confirm Setup from the same Kharej address")
			}
			return switchKharej(joinCtx, name, raw, updated, next, peer)
		})
		if err != nil {
			return peerJoinResult{}, err
		}
		return peerJoinResult{Driver: kharejPeerDriver, Token: setup, Confirmation: FindSetupLink(confirm.Apply)}, nil
	})
	if err != nil {
		return SetupLinkInfo{}, err
	}
	stage.Link = FindSetupLink(stage.Apply)
	stage.GRE, stage.Host, stage.SetupMayMoveKharej = portless, host, true
	stage.Pengu = cfg.Pengu.Present()
	switch {
	case cfg.CPTunnel.Present():
		stage.Install = app.SourceInstallCPTunnelCommand(stage.Link)
	case cfg.L3.Carrier == l3.CarrierL2TPv3:
		stage.Install = app.SourceInstallVortexL2Command(stage.Link)
	case cfg.L3.Carrier == l3.CarrierGRETAP:
		stage.Install = app.SourceInstallGretapCommand(stage.Link)
	case cfg.Server.Gost.Enabled():
		stage.Install = app.SourceInstallGostCommand(stage.Link, 3)
	case cfg.Server.Naive.Mode == "anytls":
		stage.Install = app.SourceInstallAnyTLSCommand(stage.Link)
	case cfg.Server.Naive.Enabled() || cfg.Server.Xray.Enabled():
		stage.Install = app.SourceInstallHTTPSCommand(stage.Link)
	}
	return stage, nil
}

// configuredKharej lets a repeated Setup reuse its installed identity.
func configuredKharej(cfg config.Config) string {
	switch {
	case cfg.L3.Enabled():
		if cfg.L3.EasyTierReverse {
			return cfg.KharejSetupPeer
		}
		if cfg.L3.Carrier == l3.CarrierSpoof && cfg.L3.SpoofPeerIP != "" {
			return cfg.L3.SpoofPeerIP
		}
		return hostOnly(cfg.L3.Addr)
	case cfg.Dagger.Present():
		return orDefault(cfg.Dagger.KharejIP, cfg.KharejSetupPeer)
	case cfg.Backhaul.Present():
		return orDefault(cfg.Backhaul.KharejIP, cfg.KharejSetupPeer)
	case cfg.Pengu.Present():
		return cfg.Pengu.KharejHost
	case cfg.UDP2Raw.Present():
		return cfg.UDP2Raw.KharejHost
	case cfg.Pahlavi.Present():
		return cfg.Pahlavi.KharejHost
	case cfg.Paqet.Present():
		return cfg.Paqet.KharejHost
	case cfg.CPTunnel.Present():
		return cfg.CPTunnel.KharejHost
	case cfg.CTunnel.Present():
		return cfg.CTunnel.KharejHost
	case cfg.WatTunnel.Present():
		return cfg.WatTunnel.KharejHost
	case cfg.EZTunnel.Present():
		return cfg.EZTunnel.KharejHost
	}
	return cfg.KharejSetupPeer
}

func kharejSwitchConfig(raw []byte, cfg config.Config, peer string) (string, error) {
	address, err := netip.ParseAddr(peer)
	if err != nil || !address.IsGlobalUnicast() || address.Zone() != "" {
		return "", errors.New("Setup requires a reachable unicast Kharej IP address")
	}
	peer = address.Unmap().String()
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return "", err
	}
	tableName := kharejSwitchTable(cfg)
	table, ok := doc[tableName].(map[string]any)
	if !ok {
		return "", errors.New("this tunnel cannot switch Kharej through Setup")
	}
	if tableName == "l3" {
		if l3.PortlessLinkCarrier(cfg.L3.Carrier) {
			if !l3.GREEndpointMatches(cfg.L3.Carrier, net.ParseIP(peer)) {
				return "", errors.New("the new Kharej must use the tunnel's IP family")
			}
			table["addr"] = peer
			if l3.KernelCarrier(cfg.L3.Carrier) && cfg.L3.Carrier != l3.CarrierL2TPv3 && cfg.L3.GREKey == 0 {
				// Upgrade unkeyed imports as part of their first replacement.
				table["gre_key"] = freeGREKey()
			}
		} else {
			oldHost, port, err := net.SplitHostPort(cfg.L3.Addr)
			if err != nil || !validPort(port) {
				return "", errors.New("the configured tunnel does not have a valid peer port")
			}
			if oldIP := net.ParseIP(oldHost); oldIP != nil && (oldIP.To4() != nil) != address.Unmap().Is4() {
				return "", errors.New("the new Kharej must use the tunnel's IP family")
			}
			if cfg.L3.Carrier != l3.CarrierEasyTier || !cfg.L3.EasyTierReverse {
				table["addr"] = net.JoinHostPort(peer, port)
			}
			key, err := ctunnelSecret()
			if err != nil {
				return "", err
			}
			table["token"] = key
			if cfg.L3.Carrier == l3.CarrierSpoof {
				if !address.Unmap().Is4() {
					return "", errors.New("the spoof carrier requires Kharej IPv4")
				}
				table["spoof_peer_ip"] = peer
			}
		}
	} else if tableName == "server" {
		// A reverse client can reconnect with its old credential indefinitely.
		// Invalidate it on Iran along with the helper login, if there is one.
		key, err := ctunnelSecret()
		if err != nil {
			return "", err
		}
		table["token"] = key
		for _, helper := range []string{"naive", "gost"} {
			if helper == "naive" && !cfg.Server.Naive.Enabled() || helper == "gost" && !cfg.Server.Gost.Enabled() {
				continue
			}
			if child, ok := table[helper].(map[string]any); ok && child["password"] != nil {
				password, err := ctunnelSecret()
				if err != nil {
					return "", err
				}
				child["password"] = password
			}
		}
		if xray, ok := table["xray"].(map[string]any); ok && cfg.Server.Xray.Enabled() && xray["uuid"] != nil {
			id, err := managedUUID()
			if err != nil {
				return "", err
			}
			xray["uuid"] = id
		}
	} else if tableName == "backhaul" {
		key, err := backhaulToken()
		if err != nil {
			return "", err
		}
		table["token"] = key
		if !cfg.Backhaul.Native && !backhaulpremium.IsTUN(cfg.Backhaul.Mode) {
			port, err := peerprobe.NewPort()
			if err != nil {
				return "", err
			}
			table["setup_probe_port"] = port
		}
		if cfg.Backhaul.Mode == "tun-ipx" {
			next := cfg.Backhaul
			next.Token, next.KharejIP = key, peer
			if err := backhaulpremium.Validate(next); err != nil {
				return "", err
			}
			table["kharej_ip"] = peer
		}
	} else if tableName == "pahlavi" {
		if !address.Unmap().Is4() {
			return "", errors.New("Pahlavi requires a Kharej IPv4 address")
		}
		key, err := ctunnelSecret()
		if err != nil {
			return "", err
		}
		table["token"], table["kharej_host"] = key, peer
	} else if tableName == "dagger" {
		next := cfg.Dagger
		if next.Free {
			var err error
			next.License, err = daggerconnect.NewFreeKey()
			if err != nil {
				return "", err
			}
			table["license"] = next.License
		}
		if next.Flavor != "tun" {
			port, err := peerprobe.NewPort()
			if err != nil {
				return "", err
			}
			table["setup_probe_port"] = port
		}
		next.KharejIP = peer
		table["kharej_ip"] = peer
		if next.Flavor != "tun" {
			probeKey, err := ctunnelSecret()
			if err != nil {
				return "", err
			}
			table["setup_probe_key"] = probeKey
		}
	} else if err := changeHelperKharej(table, cfg, tableName, peer); err != nil {
		return "", err
	}
	doc["kharej_setup_peer"] = peer
	var rendered bytes.Buffer
	if err := toml.NewEncoder(&rendered).Encode(doc); err != nil {
		return "", err
	}
	updated := rendered.String()
	if merged, ok := preserveComments(string(raw), updated); ok {
		updated = merged
	}
	return updated, validateRendered(updated)
}

func changeHelperKharej(table map[string]any, cfg config.Config, tableName, peer string) error {
	var key string
	keyField := "token"
	var err error
	switch tableName {
	case "paqet":
		next := cfg.Paqet
		next.KharejHost = peer
		next.Key, err = ctunnelSecret()
		if err != nil {
			return err
		}
		next.Options.ProbePort, err = peerprobe.NewPort()
		if err == nil {
			err = paqetcore.Validate(next)
		}
		if err == nil {
			options, _ := table["options"].(map[string]any)
			if options == nil {
				options = make(map[string]any)
				table["options"] = options
			}
			options["probe_port"] = next.Options.ProbePort
		}
		key, keyField = next.Key, "key"
	case "pengu":
		next := cfg.Pengu
		next.KharejHost = peer
		next.Key, err = backhaulToken()
		if err == nil {
			err = pengutunnel.Validate(next)
		}
		key, keyField = next.Key, "key"
	case "udp2raw":
		next := cfg.UDP2Raw
		next.KharejHost = peer
		next.Token, err = ctunnelSecret()
		if err == nil {
			err = udp2rawcore.Validate(next)
		}
		key = next.Token
	case "cptunnel":
		next := cfg.CPTunnel
		next.KharejHost = peer
		next.Token, err = ctunnelSecret()
		if err == nil {
			err = cptunnelcore.Validate(next)
		}
		key = next.Token
	case "ctunnel":
		next := cfg.CTunnel
		next.KharejHost = peer
		next.Token, err = ctunnelSecret()
		if err == nil {
			err = ctunnelcore.Validate(next)
		}
		key = next.Token
	case "wattunnel":
		next := cfg.WatTunnel
		next.KharejHost = peer
		next.Token, err = ctunnelSecret()
		if err == nil {
			err = wattunnelcore.Validate(next)
		}
		key = next.Token
	case "eztunnel":
		next := cfg.EZTunnel
		next.KharejHost = peer
		next.Token, err = eztunnelcore.GenerateKey()
		if err == nil {
			err = eztunnelcore.Validate(next)
		}
		key = next.Token
	default:
		return errors.New("this helper cannot switch Kharej through Setup")
	}
	if err != nil {
		return err
	}
	table["kharej_host"], table[keyField] = peer, key
	return nil
}

func switchKharej(ctx context.Context, name string, raw []byte, updated string, next config.Config, peer string) (peerJoinResult, error) {
	maintenance, err := lockTunnelChange()
	if err != nil {
		return peerJoinResult{}, err
	}
	defer maintenance.Close()
	service := app.ServiceName(name)
	apply := func() error {
		rebuildMu.Lock()
		defer rebuildMu.Unlock()
		if next.Matrix.Present() {
			matrixMu.Lock()
			defer matrixMu.Unlock()
		}
		body, err := os.ReadFile(app.ConfigPath(name))
		if err != nil || !bytes.Equal(body, raw) {
			return errors.New("the tunnel changed. Reopen Setup link in the Iran panel")
		}
		if l3.KernelCarrier(next.L3.Carrier) {
			if other := greTunnelJoining(next.L3.Carrier, peer, next.L3.GREKey); other != "" && other != name {
				return fmt.Errorf("this GRE key is already in use for the new Kharej on %q", other)
			}
		}
		if string(body) == updated && IsActive(service) {
			return nil
		}
		if err := app.WriteFileAtomic(app.ConfigPath(name), []byte(updated), app.TunnelConfigMode); err != nil {
			return err
		}
		tunnelspec.RecordChange(name, raw, "switched Kharej peer")
		err = RestartService(service)
		if err != nil {
			// The destination was saved. Keep it even if the new service
			// cannot start so the operator sees the failure on this tunnel.
			return errors.Join(fmt.Errorf("new Kharej saved; Iran could not restart %s", service), StopService(service))
		}
		return nil
	}
	if err := apply(); err != nil {
		return peerJoinResult{}, err
	}
	return waitForKharej(ctx, name, func(probe context.Context) bool {
		return kharejConnected(probe, next, name)
	}), nil
}

func waitForKharej(ctx context.Context, name string, connected func(context.Context) bool) peerJoinResult {
	verifyCtx, stop := context.WithTimeout(ctx, 22*time.Second)
	defer stop()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for verifyCtx.Err() == nil {
		if connected(verifyCtx) {
			return peerJoinResult{Name: name, Mode: "connected"}
		}
		select {
		case <-verifyCtx.Done():
		case <-tick.C:
		}
	}
	return peerJoinResult{Name: name, Mode: "waiting"}
}

// KharejSetupConnected checks the new peer without trusting a previous snapshot.
func KharejSetupConnected(cfg config.Config, name string) bool {
	return kharejConnected(context.Background(), cfg, name)
}

func kharejConnected(parent context.Context, cfg config.Config, name string) bool {
	switch {
	case cfg.Pahlavi.Present():
		return IsActive(app.ServiceName(name)) && pahlavi.PeerConnected(parent, cfg.Pahlavi)
	case cfg.Dagger.Present() && cfg.Dagger.Flavor == "tun":
		return switchedRoutedPeer(parent, name, cfg.Dagger.IranTunnelIP, cfg.Dagger.KharejTunnelIP)
	case cfg.Dagger.SetupProbePort != 0:
		return IsActive(app.ServiceName(name)) && peerprobe.Verify(parent, cfg.Dagger.SetupProbePort, cfg.Dagger.SetupProbeKey)
	case cfg.Backhaul.Present() && !cfg.Backhaul.Native && backhaulpremium.IsTUN(cfg.Backhaul.Mode):
		return switchedRoutedPeer(parent, name, cfg.Backhaul.IranTunnel, cfg.Backhaul.KharejTunnel)
	case cfg.Backhaul.SetupProbePort != 0:
		return IsActive(app.ServiceName(name)) && peerprobe.Verify(parent, cfg.Backhaul.SetupProbePort, cfg.Backhaul.Token)
	case cfg.Matrix.Present():
		if !IsActive(app.ServiceName(name)) {
			return false
		}
		for _, peer := range cfg.Matrix.Peers {
			if peer.Name == cfg.KharejSetupNode && peer.Address == cfg.KharejSetupPeer && matrix.Online(name, peer.Name) {
				return true
			}
		}
		return false
	case cfg.Paqet.Present():
		return IsActive(app.ServiceName(name)) && peerprobe.Verify(parent, cfg.Paqet.Options.ProbePort, cfg.Paqet.Key)
	case cfg.Pengu.Present():
		reading, err := pengutunnel.ReadHealth(parent, cfg.Pengu.HealthPort, cfg.Pengu.Mode)
		return err == nil && IsActive(app.ServiceName(name)) && reading.Connected()
	case cfg.L3.Carrier == l3.CarrierEasyTier:
		return switchedRoutedPeer(parent, name, cfg.L3.LocalIP, cfg.L3.PeerIP)
	case cfg.CPTunnel.Present():
		return IsActive(app.ServiceName(name)) && cptunnelcore.Connected(name)
	case cfg.CTunnel.Present():
		return IsActive(app.ServiceName(name)) && ctunnelcore.Connected(name)
	case cfg.WatTunnel.Present():
		return IsActive(app.ServiceName(name)) && wattunnelcore.Connected(name)
	case cfg.EZTunnel.Present():
		return IsActive(app.ServiceName(name)) && eztunnelcore.Connected(name)
	}
	ctx, cancel := context.WithTimeout(parent, 250*time.Millisecond)
	defer cancel()
	var status enginectl.Status
	err := enginectl.AskContext(ctx, name, enginectl.OpStatus, &status)
	return err == nil && status.Name == name && verifiedKharej(status, cfg, cfg.KharejSetupPeer)
}

func verifiedKharej(status enginectl.Status, next config.Config, peer string) bool {
	if !status.Connected {
		return false
	}
	if next.UDP2Raw.Present() {
		return status.Role == "iran" && status.Transport == udp2rawcore.Prefix+next.UDP2Raw.Method &&
			sameGREEndpoint(status.Peer, peer)
	}
	if next.Server.BindAddr != "" {
		// On managed helpers the socket only sees loopback. A fresh service
		// accepting a session with the rotated secret is proof in that case.
		if status.Role != "server" || status.Transport != string(next.Server.Transport) {
			return false
		}
		if next.Server.HasManagedHelper() || next.Server.Transport == config.UDPPadder {
			return true
		}
	} else if next.Backhaul.Native {
		if status.Role != "server" || status.Transport != next.Backhaul.Mode {
			return false
		}
	} else if status.Transport != "l3-"+next.L3.Carrier {
		return false
	}
	host, _, err := net.SplitHostPort(status.Peer)
	if err != nil {
		host = status.Peer
	}
	return sameGREEndpoint(host, peer)
}

func applyKharejPeer(result peerJoinResult, options LinkApplyOptions) (LinkApplied, error) {
	if options != (LinkApplyOptions{}) {
		return LinkApplied{}, errors.New("run the Setup command on Kharej as shown")
	}
	if err := validateKharejConfirmation(result.Confirmation, result.setupHost); err != nil {
		return LinkApplied{}, err
	}
	var done LinkApplied
	var expected string
	var err error
	if strings.HasPrefix(result.Token, routedLinkScheme) {
		done, expected, err = applyRoutedKharej(result.Token, result.setupHost)
	} else {
		done, expected, err = stageKharejTunnel(result.Token, result.setupHost)
	}
	if err != nil {
		return done, err
	}
	return confirmKharej(done, result.Confirmation, expected)
}

func validateKharejConfirmation(raw, iran string) error {
	confirm, err := decodePeerJoin(raw)
	host, _, splitErr := net.SplitHostPort(confirm.Addr)
	if err != nil || splitErr != nil || confirm.Matrix || !sameGREEndpoint(host, iran) {
		return errors.New("Iran returned an invalid Kharej confirmation")
	}
	return nil
}

func confirmKharej(done LinkApplied, raw, expected string) (LinkApplied, error) {
	if !done.Active {
		return done, fmt.Errorf("the new Kharej service did not start. Check journalctl -u %s", done.Service)
	}
	finish, err := fetchPeerJoin(raw)
	if err != nil {
		return done, fmt.Errorf("the Kharej service started, but Iran did not confirm Setup: %w", err)
	}
	if finish.Name != expected || finish.Mode != "connected" && finish.Mode != "waiting" {
		return done, errors.New("Iran returned an invalid Setup result")
	}
	done.MovedKharej, done.WaitingKharej = true, finish.Mode == "waiting"
	return done, nil
}

func stageKharejTunnel(raw, host string) (LinkApplied, string, error) {
	var done LinkApplied
	setup, err := DecodeShareLink(raw)
	if err != nil || setup.From != "iran" {
		return done, "", errors.New("Iran returned invalid Kharej tunnel settings")
	}
	if l3.PortlessLinkCarrier(setup.Tr) {
		if !sameGREEndpoint(setup.Host, host) {
			return done, "", errors.New("the tunnel and confirmation name different Iran addresses")
		}
		if setup.Tr == l3.CarrierWaterWall {
			done, err = applyWaterWallPeer(MirrorForPeer(setup).ToNewDirectTunnel())
		} else {
			done, err = applyGREPeer(MirrorForPeer(setup).ToNewDirectTunnel(), false, false, true)
		}
	} else {
		done, err = ApplySetupLink(raw, LinkApplyOptions{})
	}
	done.Peer = setup.Host
	return done, setup.Name, err
}
