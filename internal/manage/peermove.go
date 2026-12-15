package manage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/cptunnelcore"
	"github.com/backpack/backpack/internal/ctunnelcore"
	"github.com/backpack/backpack/internal/enginectl"
	"github.com/backpack/backpack/internal/eztunnelcore"
	"github.com/backpack/backpack/internal/manage/tunnelspec"
	"github.com/backpack/backpack/internal/pahlavi"
	"github.com/backpack/backpack/internal/pengutunnel"
	"github.com/backpack/backpack/internal/tunnel/l3"
	"github.com/backpack/backpack/internal/udp2rawcore"
	"github.com/backpack/backpack/internal/wattunnelcore"
)

// supportsPeerMove reports whether Move On Iran (--move-peer) can retarget
// an existing Kharej tunnel matching this Iran-generated Setup link.
func supportsPeerMove(link ShareLink) bool {
	if link.From != "iran" || link.Tr == "" {
		return false
	}
	if importedLink(link.Tr) {
		return link.Tok != ""
	}
	switch link.Kind {
	case "reverse":
		return link.Tok != ""
	case "direct":
		switch link.Tr {
		case l3.CarrierL2TPv3:
			return link.L2TPTunnelID != 0 && link.L2TPPeerTunnelID != 0 &&
				link.L2TPSessionID != 0 && link.L2TPPeerSessionID != 0
		case l3.CarrierGRE, l3.CarrierIP6GRE, l3.CarrierGRETAP:
			return link.GREKey != 0
		case l3.CarrierWaterWall:
			return link.LocalIP != "" && link.PeerIP != ""
		case l3.CarrierEasyTier:
			return link.EasyTierNetwork != "" && link.Tok != ""
		case l3.CarrierXdi, l3.CarrierPck, l3.CarrierSNI, l3.CarrierSpoof:
			return link.Tok != "" && link.Port != ""
		default:
			return false
		}
	default:
		return false
	}
}

// The regular link may include a dial address inherited with a backup. Use the
// destination explicitly selected in the panel or detected on this server.
func reverseMoveHost(requested string) string {
	if requested != "" {
		return requested
	}
	return linkHost()
}

// reverseMoveHostFor detects this Iran server's reachable address in the same
// IP family as existing (IPv6 when existing is an IPv6 literal, else IPv4).
func reverseMoveHostFor(requested, existing string) string {
	if requested != "" {
		return requested
	}
	if ip := net.ParseIP(strings.Trim(strings.TrimSpace(existing), "[]")); ip != nil && ip.To4() == nil {
		if v6 := PublicIPv6(); v6 != "" {
			return v6
		}
	}
	return linkHost()
}

func movePeerCommand(raw, linkHost, target string) string {
	command := "sudo backpack link apply --move-peer "
	address, err := newPeerAddress(target, "")
	if err != nil {
		command += "--host " + greHostPlaceholder + " "
	} else if !sameGREEndpoint(linkHost, address.String()) {
		command += "--host " + address.String() + " "
	}
	return command + "'" + raw + "'"
}

func newPeerAddress(host, override string) (netip.Addr, error) {
	host = strings.Trim(strings.TrimSpace(orDefault(override, host)), "[]")
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" || !addr.IsGlobalUnicast() {
		return netip.Addr{}, errors.New("--move-peer needs the new Iran server's unicast IP address; set it with --host")
	}
	return addr.Unmap(), nil
}

func rejectReverseAddressChange(link ShareLink, o LinkApplyOptions, name string) error {
	s, err := LoadSpec(name)
	if err != nil || s.Role != "client" {
		return err
	}
	old, _, err := net.SplitHostPort(managedEndpoint(s))
	if err != nil {
		return err
	}
	host := strings.Trim(strings.TrimSpace(orDefault(o.Host, link.Host)), "[]")
	if host != "" && !sameGREEndpoint(old, host) {
		return fmt.Errorf("tunnel %q is configured for another Iran address; rerun link apply with --move-peer to transfer it", name)
	}
	return nil
}

func moveReversePeer(link ShareLink, options LinkApplyOptions) (LinkApplied, error) {
	address, err := newPeerAddress(link.Host, options.Host)
	if err != nil {
		return LinkApplied{}, err
	}
	if options.Name != "" && !validName(options.Name) {
		return LinkApplied{}, fmt.Errorf("invalid Kharej tunnel name %q", options.Name)
	}

	lock, err := os.OpenFile(filepath.Join(app.ConfigDir, ".reverse-peer.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return LinkApplied{}, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return LinkApplied{}, err
	}

	var name string
	var original, rendered string
	for _, t := range List() {
		if options.Name != "" && t.Name != options.Name {
			continue
		}
		body, err := os.ReadFile(app.ConfigPath(t.Name))
		if err != nil {
			continue
		}
		update, matched, err := configureReversePeerMove(string(body), link, address.String())
		if err != nil {
			return LinkApplied{}, err
		}
		if !matched {
			continue
		}
		if name != "" {
			return LinkApplied{}, errors.New("several Kharej tunnels match this link; use --name to select the existing tunnel")
		}
		name, original, rendered = t.Name, string(body), update
	}
	if name == "" {
		return LinkApplied{}, errors.New("no existing Kharej client matches this transport, tunnel port and token")
	}

	destination := net.JoinHostPort(address.String(), link.Port)
	unchanged := rendered == original
	path := app.ConfigPath(name)
	current, err := os.ReadFile(path)
	if err != nil || string(current) != original {
		return LinkApplied{}, errors.New("the existing tunnel changed during transfer; retry with a fresh Setup link")
	}

	check := func() error { return verifyReversePeerMove(name, link.Tr, address) }
	if unchanged && IsActive(app.ServiceName(name)) {
		err = check()
	} else {
		err = tunnelspec.ApplyBodyChecked(name, rendered, "moved Iran peer", check)
	}
	if err != nil {
		return LinkApplied{}, err
	}
	return LinkApplied{Name: name, Service: app.ServiceName(name), Kind: "reverse",
		Transport: link.Tr, Dials: destination, Active: true, Updated: !unchanged, Moved: true}, nil
}

// moveHelperPeer handles Move On Iran (--move-peer) for all external helper cores
// (Backhaul, DaggerConnect, PenguTunnel, Pahlavi, Paqet, C-Tunnel, WatTunnel,
// EZTunnel, and udp2raw).
func moveHelperPeer(link ShareLink, options LinkApplyOptions) (LinkApplied, error) {
	linkHost := link.Host
	if link.Tr == "dagger-dc6" && link.IranIPv6 != "" {
		linkHost = link.IranIPv6
	}
	address, err := newPeerAddress(linkHost, options.Host)
	if err != nil {
		return LinkApplied{}, err
	}
	if options.Name != "" && !validName(options.Name) {
		return LinkApplied{}, fmt.Errorf("invalid Kharej tunnel name %q", options.Name)
	}

	lock, err := os.OpenFile(filepath.Join(app.ConfigDir, ".reverse-peer.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return LinkApplied{}, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return LinkApplied{}, err
	}

	var name string
	var original, rendered string
	for _, t := range List() {
		if options.Name != "" && t.Name != options.Name {
			continue
		}
		body, err := os.ReadFile(app.ConfigPath(t.Name))
		if err != nil {
			continue
		}
		update, matched, err := configureHelperPeerMove(string(body), link, address)
		if err != nil {
			return LinkApplied{}, err
		}
		if !matched {
			continue
		}
		if name != "" {
			return LinkApplied{}, errors.New("several Kharej tunnels match this link; use --name to select the existing tunnel")
		}
		name, original, rendered = t.Name, string(body), update
	}
	if name == "" {
		return LinkApplied{}, errors.New("no existing Kharej tunnel matches this transport, port and token")
	}

	unchanged := rendered == original
	path := app.ConfigPath(name)
	current, err := os.ReadFile(path)
	if err != nil || string(current) != original {
		return LinkApplied{}, errors.New("the existing tunnel changed during transfer; retry with a fresh Setup link")
	}

	service := app.ServiceName(name)
	check := func() error {
		if strings.HasPrefix(link.Tr, "native-") {
			return verifyReversePeerMove(name, link.Tr, address)
		}
		return verifyHelperPeerMove(name)
	}
	if unchanged && IsActive(service) {
		if err := RestartService(service); err != nil {
			return LinkApplied{}, err
		}
		err = check()
	} else {
		err = tunnelspec.ApplyBodyChecked(name, rendered, "moved Iran peer", check)
	}
	if err != nil {
		return LinkApplied{}, err
	}
	out := LinkApplied{
		Name: name, Service: service, Kind: link.Kind, Transport: link.Tr,
		Peer: address.String(), Active: true, External: !strings.HasPrefix(link.Tr, "native-"),
		Updated: !unchanged, Moved: true,
	}
	if link.Port != "" && link.Kind == "reverse" {
		out.Dials = net.JoinHostPort(address.String(), link.Port)
	}
	return out, nil
}

// moveDirectL3Peer handles Move On Iran (--move-peer) for non-GRE direct L3
// carriers (WaterWall, EasyTier, Spoof, xDi, PCK, SNI).
func moveDirectL3Peer(link ShareLink, options LinkApplyOptions) (LinkApplied, error) {
	address, err := newPeerAddress(link.Host, options.Host)
	if err != nil {
		return LinkApplied{}, err
	}
	if options.Name != "" && !validName(options.Name) {
		return LinkApplied{}, fmt.Errorf("invalid Kharej tunnel name %q", options.Name)
	}

	lock, err := os.OpenFile(filepath.Join(app.ConfigDir, ".reverse-peer.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return LinkApplied{}, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return LinkApplied{}, err
	}

	var name string
	var original, rendered string
	for _, t := range List() {
		if options.Name != "" && t.Name != options.Name {
			continue
		}
		body, err := os.ReadFile(app.ConfigPath(t.Name))
		if err != nil {
			continue
		}
		update, matched, err := configureDirectL3PeerMove(string(body), link, address)
		if err != nil {
			return LinkApplied{}, err
		}
		if !matched {
			continue
		}
		if name != "" {
			return LinkApplied{}, errors.New("several Kharej tunnels match this link; use --name to select the existing tunnel")
		}
		name, original, rendered = t.Name, string(body), update
	}
	if name == "" {
		return LinkApplied{}, errors.New("no existing Kharej direct tunnel matches this carrier and credentials")
	}

	unchanged := rendered == original
	path := app.ConfigPath(name)
	current, err := os.ReadFile(path)
	if err != nil || string(current) != original {
		return LinkApplied{}, errors.New("the existing tunnel changed during transfer; retry with a fresh Setup link")
	}

	service := app.ServiceName(name)
	check := func() error { return verifyHelperPeerMove(name) }
	if unchanged && IsActive(service) {
		// Listening carriers (xDi, PCK, SNI, direct EasyTier) accept the new
		// Iran server on their existing port; restarting clears any stale
		// session held by the previous Iran server.
		if err := RestartService(service); err != nil {
			return LinkApplied{}, err
		}
		err = check()
	} else {
		err = tunnelspec.ApplyBodyChecked(name, rendered, "moved Iran peer", check)
	}
	if err != nil {
		return LinkApplied{}, err
	}
	kind := "direct"
	if link.EasyTierReverse {
		kind = "reverse"
	}
	return LinkApplied{
		Name: name, Service: service, Kind: kind, Transport: link.Tr,
		Peer: address.String(), Active: true, Updated: !unchanged, Moved: true,
	}, nil
}

func configureReversePeerMove(body string, link ShareLink, newHost string) (string, bool, error) {
	var cfg config.Config
	if _, err := toml.Decode(body, &cfg); err != nil {
		return "", false, nil
	}
	if cfg.Backhaul.Present() {
		addr, err := netip.ParseAddr(strings.Trim(newHost, "[]"))
		if err != nil {
			return "", false, err
		}
		return configureHelperPeerMove(body, link, addr.Unmap())
	}
	var document map[string]any
	if _, err := toml.Decode(body, &document); err != nil {
		return "", false, err
	}
	c := cfg.Client
	if c.Token != link.Tok || c.RemoteAddr == "" || cfg.Server.BindAddr != "" {
		return "", false, nil
	}
	transport, endpoint, helper := string(c.Transport), c.RemoteAddr, ""
	switch {
	case c.Gost.Enabled():
		transport, endpoint, helper = "gost", c.Gost.Server, "gost"
	case c.Naive.Enabled():
		transport, endpoint, helper = orDefault(c.Naive.Mode, "naive"), c.Naive.Server, "naive"
	case c.Xray.Enabled():
		transport, endpoint, helper = c.Xray.Mode, c.Xray.Server, "xray"
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || transport != link.Tr || port != link.Port {
		return "", false, nil
	}
	if sameGREEndpoint(host, newHost) && len(c.FallbackAddrs) == 0 && c.EdgeIP == "" && c.Proxy == "" {
		return body, true, nil
	}
	client := document["client"].(map[string]any)
	address := net.JoinHostPort(newHost, port)
	if helper != "" {
		client[helper].(map[string]any)["server"] = address
	} else {
		client["remote_addr"] = address
	}
	for _, key := range []string{"fallback_addrs", "edge_ip", "proxy", "load_balance", "health_failover"} {
		delete(client, key)
	}
	return encodePeerMoveDoc(body, document)
}

func configureHelperPeerMove(body string, link ShareLink, address netip.Addr) (string, bool, error) {
	var cfg config.Config
	if _, err := toml.Decode(body, &cfg); err != nil {
		return "", false, nil
	}
	var document map[string]any
	if _, err := toml.Decode(body, &document); err != nil {
		return "", false, err
	}
	newHost := address.Unmap().String()

	switch {
	case cfg.Backhaul.Present():
		c := cfg.Backhaul
		prefix := "backhaul-"
		if c.Native {
			prefix = "native-"
		}
		if c.Role != "client" || prefix+c.Mode != link.Tr || c.Token != link.Tok || c.IranHost == "" {
			return "", false, nil
		}
		if c.Mode == "tun-ipx" {
			if !address.Is4() {
				return "", false, errors.New("Backhaul IPX requires an Iran IPv4 address")
			}
			if link.LocalIP != "" && hostOnly(c.IranTunnel) != hostOnly(link.LocalIP) ||
				link.PeerIP != "" && hostOnly(c.KharejTunnel) != hostOnly(link.PeerIP) {
				return "", false, nil
			}
		} else if linkPort(c.Port) != link.Port {
			return "", false, nil
		}
		if sameGREEndpoint(c.IranHost, newHost) && (c.Mux == nil || len(c.Mux.Backups) == 0) {
			return body, true, nil
		}
		table := document["backhaul"].(map[string]any)
		table["iran_host"] = newHost
		if mux, ok := table["mux"].(map[string]any); ok {
			delete(mux, "backups")
		}

	case cfg.Dagger.Present():
		c := cfg.Dagger
		if c.Role != "client" || "dagger-"+c.Flavor != link.Tr || c.License != link.Tok {
			return "", false, nil
		}
		if c.Flavor == "tun" {
			if uint32(c.TUNPort) != link.TUNPort {
				return "", false, nil
			}
		} else if linkPort(c.Port) != link.Port {
			return "", false, nil
		}
		table := document["dagger"].(map[string]any)
		if c.Flavor == "dc6" {
			if !address.Is6() {
				return "", false, errors.New("DaggerConnect IPv6 (dc6) requires an Iran IPv6 address")
			}
			if sameGREEndpoint(c.IranIPv6, newHost) {
				return body, true, nil
			}
			table["iran_ipv6"] = newHost
		} else {
			if !address.Is4() {
				return "", false, errors.New("this DaggerConnect tunnel requires an Iran IPv4 address")
			}
			if sameGREEndpoint(c.IranIP, newHost) {
				return body, true, nil
			}
			table["iran_ip"] = newHost
		}

	case cfg.Pahlavi.Present():
		c := cfg.Pahlavi
		if c.Role != "client" || link.Tr != pahlavi.Transport || c.Token != link.Tok || linkPort(c.Port) != link.Port {
			return "", false, nil
		}
		if !address.Is4() {
			return "", false, errors.New("Pahlavi requires an Iran IPv4 address")
		}
		if sameGREEndpoint(c.IranHost, newHost) {
			return body, true, nil
		}
		document["pahlavi"].(map[string]any)["iran_host"] = newHost

	case cfg.Paqet.Present():
		c := cfg.Paqet
		if c.Side != "kharej" || link.Tr != "paqet-kcp" || c.Key != link.Tok || linkPort(c.Port) != link.Port {
			return "", false, nil
		}
		if sameGREEndpoint(c.IranHost, newHost) {
			return body, true, nil
		}
		document["paqet"].(map[string]any)["iran_host"] = newHost

	case cfg.Pengu.Present():
		c := cfg.Pengu
		if c.Side != "kharej" || pengutunnel.Prefix+c.Mode != link.Tr || c.Key != link.Tok || linkPort(c.Port) != link.Port {
			return "", false, nil
		}
		if sameGREEndpoint(c.IranHost, newHost) {
			return body, true, nil
		}
		document["pengu"].(map[string]any)["iran_host"] = newHost

	case cfg.UDP2Raw.Present():
		c := cfg.UDP2Raw
		if c.Side != "kharej" || udp2rawcore.Prefix+c.Method != link.Tr || c.Token != link.Tok || linkPort(c.TunnelPort) != link.Port {
			return "", false, nil
		}
		if sameGREEndpoint(c.IranHost, newHost) {
			return body, true, nil
		}
		document["udp2raw"].(map[string]any)["iran_host"] = newHost

	case cfg.CPTunnel.Present():
		c := cfg.CPTunnel
		if c.Side != "kharej" || cptunnelcore.Prefix+c.Method != link.Tr || link.Kind != "direct" ||
			c.Token != link.Tok || linkPort(c.Port) != link.Port {
			return "", false, nil
		}
		if sameGREEndpoint(c.IranHost, newHost) {
			return body, true, nil
		}
		document["cptunnel"].(map[string]any)["iran_host"] = newHost

	case cfg.CTunnel.Present():
		c := cfg.CTunnel
		if c.Side != "kharej" || ctunnelcore.Prefix+c.Method != link.Tr || c.Direction != link.Kind ||
			c.Token != link.Tok || linkPort(c.Port) != link.Port {
			return "", false, nil
		}
		if sameGREEndpoint(c.IranHost, newHost) {
			return body, true, nil
		}
		document["ctunnel"].(map[string]any)["iran_host"] = newHost

	case cfg.WatTunnel.Present():
		c := cfg.WatTunnel
		if c.Side != "kharej" || wattunnelcore.Prefix+c.Method != link.Tr || c.Direction != link.Kind ||
			c.Token != link.Tok || linkPort(c.Port) != link.Port {
			return "", false, nil
		}
		if sameGREEndpoint(c.IranHost, newHost) {
			return body, true, nil
		}
		document["wattunnel"].(map[string]any)["iran_host"] = newHost

	case cfg.EZTunnel.Present():
		c := cfg.EZTunnel
		if c.Side != "kharej" || eztunnelcore.IDFor(c.Method) != link.Tr || c.Direction != link.Kind ||
			c.Token != link.Tok || linkPort(c.Port) != link.Port {
			return "", false, nil
		}
		if sameGREEndpoint(c.IranHost, newHost) {
			return body, true, nil
		}
		document["eztunnel"].(map[string]any)["iran_host"] = newHost

	default:
		return "", false, nil
	}

	return encodePeerMoveDoc(body, document)
}

func configureDirectL3PeerMove(body string, link ShareLink, address netip.Addr) (string, bool, error) {
	var cfg config.Config
	if _, err := toml.Decode(body, &cfg); err != nil || !cfg.L3.Enabled() {
		return "", false, nil
	}
	c := cfg.L3
	if c.Carrier != link.Tr {
		return "", false, nil
	}
	var document map[string]any
	if _, err := toml.Decode(body, &document); err != nil {
		return "", false, err
	}
	newHost := address.Unmap().String()
	table, ok := document["l3"].(map[string]any)
	if !ok {
		return "", false, nil
	}

	switch c.Carrier {
	case l3.CarrierWaterWall:
		if c.Mode != "listen" {
			return "", false, nil
		}
		// On Kharej, LocalIP is Iran's PeerIP and PeerIP is Iran's LocalIP.
		if hostOnly(c.LocalIP) != hostOnly(link.PeerIP) || hostOnly(c.PeerIP) != hostOnly(link.LocalIP) {
			return "", false, nil
		}
		if !address.Is4() {
			return "", false, errors.New("WaterWall requires an Iran IPv4 address")
		}
		if sameGREEndpoint(c.Addr, newHost) {
			return body, true, nil
		}
		table["addr"] = newHost

	case l3.CarrierEasyTier:
		if c.EasyTierNetwork != link.EasyTierNetwork || c.Token != link.Tok {
			return "", false, nil
		}
		if c.EasyTierReverse {
			if c.Mode != "dial" {
				return "", false, nil
			}
			host, port, err := net.SplitHostPort(c.Addr)
			if err != nil || (link.Port != "" && port != link.Port) {
				return "", false, nil
			}
			if sameGREEndpoint(host, newHost) {
				return body, true, nil
			}
			table["addr"] = net.JoinHostPort(newHost, port)
		} else {
			if c.Mode != "listen" {
				return "", false, nil
			}
			return body, true, nil
		}

	case l3.CarrierSpoof:
		if c.Mode != "listen" || c.Token != link.Tok || addrPort(c.Addr) != link.Port {
			return "", false, nil
		}
		if !address.Is4() {
			return "", false, errors.New("the spoof carrier requires an Iran IPv4 address")
		}
		if sameGREEndpoint(c.SpoofPeerIP, newHost) {
			return body, true, nil
		}
		table["spoof_peer_ip"] = newHost

	case l3.CarrierXdi, l3.CarrierPck, l3.CarrierSNI:
		if c.Mode != "listen" || c.Token != link.Tok || addrPort(c.Addr) != link.Port {
			return "", false, nil
		}
		return body, true, nil

	default:
		return "", false, nil
	}

	return encodePeerMoveDoc(body, document)
}

func encodePeerMoveDoc(body string, document map[string]any) (string, bool, error) {
	var output bytes.Buffer
	if err := toml.NewEncoder(&output).Encode(document); err != nil {
		return "", false, err
	}
	rendered := output.String()
	if merged, ok := preserveComments(body, rendered); ok {
		rendered = merged
	}
	return rendered, true, nil
}

func verifyHelperPeerMove(name string) error {
	service := app.ServiceName(name)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !IsActive(service) {
			return fmt.Errorf("service %s stopped after switching to the new Iran server", service)
		}
		time.Sleep(300 * time.Millisecond)
	}
	if !IsActive(service) {
		return fmt.Errorf("service %s is not active after switching to the new Iran server", service)
	}
	return nil
}

func verifyReversePeerMove(name, transport string, address netip.Addr) error {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for ctx.Err() == nil {
		var status enginectl.Status
		query, stop := context.WithTimeout(ctx, 500*time.Millisecond)
		err := enginectl.AskContext(query, name, enginectl.OpStatus, &status)
		stop()
		if err == nil && status.Name == name && status.Role == "client" && status.Connected {
			// These carriers terminate their outer socket in a local helper.
			// The configuration above pins the helper to the new address.
			if managedTransport(transport) || transport == "udp-padder" {
				return nil
			}
			peer, _, splitErr := net.SplitHostPort(status.Peer)
			if splitErr != nil {
				peer = status.Peer
			}
			if connected, err := netip.ParseAddr(peer); err == nil && connected.Unmap() == address {
				return nil
			}
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
	return fmt.Errorf("did not connect to %s within 25s; rolled back to the previous Iran server", address)
}
