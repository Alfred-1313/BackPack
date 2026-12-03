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
	"github.com/backpack/backpack/internal/enginectl"
	"github.com/backpack/backpack/internal/manage/tunnelspec"
	"github.com/backpack/backpack/internal/tunnel/l3"
)

// Move only a peer whose configuration selects one Iran destination and whose
// live connection we can verify. A listener that still accepts a copied key
// needs a separate rekey protocol on both ends.
func supportsPeerMove(link ShareLink) bool {
	if link.From != "iran" {
		return false
	}
	switch link.Kind {
	case "reverse":
		return link.Tok != "" && (!importedLink(link.Tr) || strings.HasPrefix(link.Tr, "native-"))
	case "direct":
		if link.Tr == l3.CarrierL2TPv3 {
			return link.L2TPTunnelID != 0 && link.L2TPPeerTunnelID != 0 &&
				link.L2TPSessionID != 0 && link.L2TPPeerSessionID != 0
		}
		return l3.KernelCarrier(link.Tr) && link.GREKey != 0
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

func configureReversePeerMove(body string, link ShareLink, newHost string) (string, bool, error) {
	var cfg config.Config
	if _, err := toml.Decode(body, &cfg); err != nil {
		return "", false, nil
	}
	var document map[string]any
	if _, err := toml.Decode(body, &document); err != nil {
		return "", false, err
	}
	if cfg.Backhaul.Present() {
		c := cfg.Backhaul
		if !c.Native || c.Role != "client" || "native-"+c.Mode != link.Tr || c.Token != link.Tok ||
			linkPort(c.Port) != link.Port || c.IranHost == "" {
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
	} else {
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
	}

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
	return fmt.Errorf("no live connection to the new Iran server at %s", address)
}
