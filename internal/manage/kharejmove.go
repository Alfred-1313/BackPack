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
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/enginectl"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/manage/tunnelspec"
	"github.com/backpack/backpack/internal/nativebackhaul"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

const kharejPeerDriver = "backpack-kharej"

func kharejSwitchTable(cfg config.Config) string {
	switch {
	case cfg.L3.Mode == "dial":
		switch cfg.L3.Carrier {
		case l3.CarrierGRE, l3.CarrierIP6GRE, l3.CarrierGRETAP:
			if cfg.L3.GREKey != 0 {
				return "l3"
			}
		case l3.CarrierL2TPv3, l3.CarrierWaterWall:
			return "l3"
		case "pck", "xdi", "sni":
			if cfg.L3.Token != "" {
				return "l3"
			}
		}
	case cfg.Server.BindAddr != "" && cfg.Server.Token != "":
		return "server"
	case cfg.Backhaul.Native && cfg.Backhaul.Role == "server" && nativebackhaul.Validate(cfg.Backhaul) == nil:
		return "backhaul"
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
		kind = "reverse"
		dialHost = orDefault(host, cfg.Backhaul.IranHost)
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
	stage, err := beginPeerJoinAt(ctx, host, name, kind, func(_ context.Context, _, peer string) (peerJoinResult, error) {
		if sameGREEndpoint(host, peer) {
			return peerJoinResult{}, errors.New("run this command on Kharej")
		}
		updated, err := kharejSwitchConfig(raw, cfg, peer)
		if err != nil {
			return peerJoinResult{}, err
		}
		var next config.Config
		if _, err := toml.Decode(updated, &next); err != nil {
			return peerJoinResult{}, err
		}
		if table == "backhaul" {
			next.Backhaul.IranHost = dialHost
		}
		setup, err := shareLinkOf(name, dialHost, next)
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
	if cfg.L3.Carrier == l3.CarrierL2TPv3 {
		stage.Install = app.SourceInstallVortexL2Command(stage.Link)
	}
	return stage, nil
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
		} else {
			oldHost, port, err := net.SplitHostPort(cfg.L3.Addr)
			if err != nil || !validPort(port) {
				return "", errors.New("the configured tunnel does not have a valid peer port")
			}
			if oldIP := net.ParseIP(oldHost); oldIP != nil && (oldIP.To4() != nil) != address.Unmap().Is4() {
				return "", errors.New("the new Kharej must use the tunnel's IP family")
			}
			table["addr"] = net.JoinHostPort(peer, port)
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
			if child, ok := table[helper].(map[string]any); ok && child["password"] != nil {
				password, err := ctunnelSecret()
				if err != nil {
					return "", err
				}
				child["password"] = password
			}
		}
		if xray, ok := table["xray"].(map[string]any); ok && xray["uuid"] != nil {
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
	var err error
	switch tableName {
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
	table["kharej_host"], table["token"] = peer, key
	return nil
}

func switchKharej(ctx context.Context, name string, raw []byte, updated string, next config.Config, peer string) (peerJoinResult, error) {
	service := app.ServiceName(name)
	apply := func() error {
		rebuildMu.Lock()
		defer rebuildMu.Unlock()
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
	verifyCtx, stop := context.WithTimeout(ctx, 22*time.Second)
	defer stop()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for verifyCtx.Err() == nil {
		if kharejConnected(verifyCtx, next, name) {
			return peerJoinResult{Name: name, Mode: "connected"}, nil
		}
		select {
		case <-verifyCtx.Done():
		case <-tick.C:
		}
	}
	return peerJoinResult{Name: name, Mode: "waiting"}, nil
}

// KharejSetupConnected checks the new peer without trusting a previous snapshot.
func KharejSetupConnected(cfg config.Config, name string) bool {
	return kharejConnected(context.Background(), cfg, name)
}

func kharejConnected(parent context.Context, cfg config.Config, name string) bool {
	switch {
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
	setup, err := DecodeShareLink(result.Token)
	if err != nil || setup.From != "iran" {
		return LinkApplied{}, errors.New("Iran returned invalid Kharej tunnel settings")
	}
	confirm, err := decodePeerJoin(result.Confirmation)
	host, _, addrErr := net.SplitHostPort(confirm.Addr)
	if err != nil || addrErr != nil || confirm.Matrix || !sameGREEndpoint(host, result.setupHost) {
		return LinkApplied{}, errors.New("Iran returned an invalid Kharej confirmation")
	}
	var done LinkApplied
	if l3.PortlessLinkCarrier(setup.Tr) {
		if !sameGREEndpoint(setup.Host, result.setupHost) {
			return done, errors.New("the tunnel and confirmation name different Iran addresses")
		}
		if setup.Tr == l3.CarrierWaterWall {
			done, err = applyWaterWallPeer(MirrorForPeer(setup).ToNewDirectTunnel())
		} else {
			done, err = applyGREPeer(MirrorForPeer(setup).ToNewDirectTunnel(), false, false, true)
		}
	} else {
		done, err = ApplySetupLink(result.Token, options)
	}
	if err != nil {
		return done, err
	}
	if !done.Active {
		return done, fmt.Errorf("the new Kharej service did not start. Check journalctl -u %s", done.Service)
	}
	finish, err := fetchPeerJoin(result.Confirmation)
	if err != nil {
		return done, fmt.Errorf("the Kharej service started, but Iran did not confirm Setup: %w", err)
	}
	if finish.Name != setup.Name || finish.Mode != "connected" && finish.Mode != "waiting" {
		return done, errors.New("Iran returned an invalid Setup result")
	}
	done.MovedKharej, done.WaitingKharej = true, finish.Mode == "waiting"
	done.Peer = setup.Host
	return done, nil
}
