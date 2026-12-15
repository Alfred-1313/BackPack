package manage

import (
	"fmt"
	"strings"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/tunnel/l3"
)

// greHostPlaceholder stands in the kharej's command for the Iran server's
// address when the GRE link could not name it.
const greHostPlaceholder = "IRAN_SERVER_IP"

// The setup link, as the web panel shows it.
//
// The menu prints a tunnel's link with the two lines that build the other end
// (printShareLink); the panel needs the same facts as data. This is that, and
// nothing else: which side the link is for, the link, and the commands.

// SetupLinkInfo is one tunnel's setup link and how to use it.
type SetupLinkInfo struct {
	Name string `json:"name"`
	Link string `json:"link"`
	// For is the side the link builds: "kharej" or "iran".
	For  string `json:"for"`
	Kind string `json:"kind"` // reverse | direct
	// Apply and Install are the two commands for a kharej: with Backpack
	// already on it, and without. Empty when the link is for the Iran side,
	// which is built from its menu.
	Apply   string `json:"apply,omitempty"`
	Install string `json:"install,omitempty"`
	// MovePeerApply is the explicit, root-only command for replacing an existing peer.
	MovePeerApply      string `json:"movePeerApply,omitempty"`
	PrepareMove        bool   `json:"prepareMove,omitempty"`
	CanMoveKharej      bool   `json:"canMoveKharej,omitempty"`
	SetupMayMoveKharej bool   `json:"setupMayMoveKharej,omitempty"`
	// Where is the menu path on the other server that takes the link.
	Where string `json:"where"`
	// Host is the address of this server the link names; empty when none was
	// known, and then NeedsAddress says the other side will ask for it.
	Host         string `json:"host,omitempty"`
	NeedsAddress bool   `json:"needsAddress,omitempty"`
	// GRE is a kernel GRE tunnel's link, which carries a GRE key and no
	// token, so the screen's warning names what it does hold.
	GRE     bool `json:"gre,omitempty"`
	Pending bool `json:"pending,omitempty"`
	Pengu   bool `json:"pengu,omitempty"`
	Matrix  bool `json:"matrix,omitempty"`
	// GRETAP is configured from the other server's Add tunnel form.
	GRETAPPeer      *PeerForm `json:"gretapPeer,omitempty"`
	PanelDirectPeer *PeerForm `json:"panelDirectPeer,omitempty"`
}

// SetupLinkFor builds a tunnel's setup link. host overrides the address the
// link names; empty uses this server's public address, as the menu does.
func SetupLinkFor(name, host string) (SetupLinkInfo, error) {
	requestedHost := strings.Trim(strings.TrimSpace(host), "[]")
	cfg, cfgErr := LoadTunnelConfig(name)
	if cfgErr == nil && cfg.CPTunnel.Present() {
		if cfg.CPTunnel.Side != "iran" {
			return SetupLinkInfo{}, fmt.Errorf("open CP-Tunnel Setup on Iran")
		}
		link := cpTunnelShare(name, cfg.CPTunnel)
		info, err := importedSetupLink(link)
		if err == nil {
			info.Install = app.SourceInstallCPTunnelCommand(info.Link)
		}
		info.CanMoveKharej = err == nil && kharejSwitchTable(cfg) != ""
		if err == nil && supportsPeerMove(link) {
			info.MovePeerApply = movePeerCommand(info.Link, link.Host, reverseMoveHostFor(requestedHost, link.Host))
		}
		return info, err
	}
	if cfgErr == nil && cfg.CTunnel.Present() {
		if cfg.CTunnel.Side != "iran" {
			return SetupLinkInfo{}, fmt.Errorf("open C-Tunnel Setup on Iran")
		}
		link := ctunnelShare(name, cfg.CTunnel)
		info, err := importedSetupLink(link)
		info.CanMoveKharej = err == nil && kharejSwitchTable(cfg) != ""
		if err == nil && supportsPeerMove(link) {
			info.MovePeerApply = movePeerCommand(info.Link, link.Host, reverseMoveHostFor(requestedHost, link.Host))
		}
		return info, err
	}
	if cfgErr == nil && cfg.WatTunnel.Present() {
		if cfg.WatTunnel.Side != "iran" {
			return SetupLinkInfo{}, fmt.Errorf("open WatTunnel Setup on Iran")
		}
		link := wattunnelShare(name, cfg.WatTunnel)
		info, err := importedSetupLink(link)
		info.CanMoveKharej = err == nil && kharejSwitchTable(cfg) != ""
		if err == nil && supportsPeerMove(link) {
			info.MovePeerApply = movePeerCommand(info.Link, link.Host, reverseMoveHostFor(requestedHost, link.Host))
		}
		return info, err
	}
	if cfgErr == nil && cfg.EZTunnel.Present() {
		if cfg.EZTunnel.Side != "iran" {
			return SetupLinkInfo{}, fmt.Errorf("open EZTunnel Setup on Iran")
		}
		link := eztunnelShare(name, cfg.EZTunnel)
		info, err := importedSetupLink(link)
		info.CanMoveKharej = err == nil && kharejSwitchTable(cfg) != ""
		if err == nil && supportsPeerMove(link) {
			info.MovePeerApply = movePeerCommand(info.Link, link.Host, reverseMoveHostFor(requestedHost, link.Host))
		}
		return info, err
	}
	if cfg.UDP2Raw.Present() && cfg.UDP2Raw.Side == "iran" {
		info, err := udp2rawSetupLink(name, cfg.UDP2Raw)
		info.CanMoveKharej = err == nil && kharejSwitchTable(cfg) != ""
		if err == nil {
			info.MovePeerApply = movePeerCommand(info.Link, info.Host, reverseMoveHostFor(requestedHost, info.Host))
		}
		return info, err
	}
	if cfgErr == nil && cfg.Paqet.Present() {
		if cfg.Paqet.Side != "iran" {
			return SetupLinkInfo{}, fmt.Errorf("open Paqet Setup on Iran")
		}
		link := paqetShare(name, cfg.Paqet)
		info, err := importedSetupLink(link)
		info.CanMoveKharej = err == nil && kharejSwitchTable(cfg) != ""
		if err == nil && supportsPeerMove(link) {
			info.MovePeerApply = movePeerCommand(info.Link, link.Host, reverseMoveHostFor(requestedHost, link.Host))
		}
		return info, err
	}
	if cfgErr == nil && cfg.Pahlavi.Present() {
		if cfg.Pahlavi.Role != "server" {
			return SetupLinkInfo{}, fmt.Errorf("open Setup link on Iran for Pahlavi")
		}
		link := pahlaviShare(name, cfg.Pahlavi)
		info, err := importedSetupLink(link)
		info.CanMoveKharej = err == nil && kharejSwitchTable(cfg) != ""
		if err == nil && supportsPeerMove(link) {
			info.MovePeerApply = movePeerCommand(info.Link, link.Host, reverseMoveHostFor(requestedHost, link.Host))
		}
		return info, err
	}
	if cfgErr == nil && cfg.Pengu.Present() {
		if cfg.Pengu.Side != "iran" {
			return SetupLinkInfo{}, fmt.Errorf("open Setup link on Iran for PenguTunnel")
		}
		link := penguShare(name, cfg.Pengu)
		info, err := importedSetupLink(link)
		info.CanMoveKharej = err == nil && kharejSwitchTable(cfg) != ""
		if err == nil && supportsPeerMove(link) {
			info.MovePeerApply = movePeerCommand(info.Link, link.Host, reverseMoveHostFor(requestedHost, link.Host))
		}
		return info, err
	}
	if cfgErr == nil && cfg.Backhaul.Present() {
		if cfg.Backhaul.Role != "server" {
			return SetupLinkInfo{}, fmt.Errorf("open Setup link on Iran to get the Backhaul join command")
		}
		c := cfg.Backhaul
		if requestedHost != "" {
			c.IranHost = requestedHost
		}
		link := backhaulShare(name, c)
		info, err := importedSetupLink(link)
		info.CanMoveKharej = err == nil && kharejSwitchTable(cfg) != ""
		if err == nil && supportsPeerMove(link) {
			info.MovePeerApply = movePeerCommand(info.Link, link.Host, reverseMoveHostFor(requestedHost, link.Host))
		}
		return info, err
	}
	if cfgErr == nil && cfg.Dagger.Present() {
		if cfg.Dagger.Role != "server" {
			return SetupLinkInfo{}, fmt.Errorf("open Setup link on Iran to get the DaggerConnect join command")
		}
		link := daggerShare(name, cfg.Dagger)
		info, err := importedSetupLink(link)
		info.CanMoveKharej = err == nil && kharejSwitchTable(cfg) != ""
		if err == nil && supportsPeerMove(link) {
			curHost := orDefault(link.Host, link.IranIPv6)
			info.MovePeerApply = movePeerCommand(info.Link, curHost, reverseMoveHostFor(requestedHost, curHost))
		}
		return info, err
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if dial := LinkDial(name); dial != "" {
		host = dial
	}
	if host == "" {
		host = linkHost()
	}
	raw, err := shareLinkFor(name, host)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	l, err := DecodeShareLink(raw)
	if err != nil {
		return SetupLinkInfo{}, fmt.Errorf("the link does not read back: %w", err)
	}
	info := SetupLinkInfo{Name: name, Link: raw, For: l.PeerSide(), Kind: l.Kind, Host: host,
		NeedsAddress: host == "" && l.PeerNeedsAddress()}
	if l.Tr == l3.CarrierEasyTier && l.EasyTierReverse {
		info.Kind = "reverse"
	}
	// A GRE link's kharej names this server, so the address the link holds is
	// the one that counts, and without it `link apply` refuses: the line has to
	// carry --host, and the screen has to say which address goes there.
	gre := l3.PortlessLinkCarrier(l.Tr) && l.Kind == "direct"
	if gre {
		info.Host, info.NeedsAddress, info.GRE = l.Host, l.Host == "", true
	}
	if info.For == "iran" && l.Kind == "direct" && l.Tr == l3.CarrierGRETAP {
		peer := MirrorForPeer(l)
		info.GRETAPPeer, info.Where = &peer, "Add a tunnel → Direct → GRETAP"
		return info, nil
	}
	if info.For == "iran" && l.Kind == "direct" && (l.Tr == l3.CarrierL2TPv3 || l.Tr == l3.CarrierEasyTier || l.Tr == l3.CarrierWaterWall) {
		peer := MirrorForPeer(l)
		info.PanelDirectPeer, info.Where = &peer, "Add a tunnel → Direct → "+carrierLabel(l.Tr)
		return info, nil
	}
	if info.For == "kharej" {
		info.CanMoveKharej = cfgErr == nil && kharejSwitchTable(cfg) != ""
		args := "'" + raw + "'"
		if gre && l.Host == "" {
			args = "--host " + greHostPlaceholder + " " + args
		}
		info.Apply = "sudo backpack link apply " + args
		if supportsPeerMove(l) {
			target := l.Host
			if l.Kind == "reverse" {
				target = reverseMoveHost(requestedHost)
			}
			info.MovePeerApply = movePeerCommand(raw, l.Host, target)
		}
		info.Install = InstallCommand(raw)
		if l.Tr == l3.CarrierL2TPv3 {
			info.Install = app.SourceInstallVortexL2Command(raw)
		} else if l.Tr == l3.CarrierGRETAP {
			info.Install = app.SourceInstallGretapCommand(raw)
		}
		info.Where = "sudo backpack → Setup Kharej → Setup Link"
		if managedTransport(l.Tr) {
			info.Where = managedPeerMenu(l.Tr)
		}
	} else {
		info.Where = "sudo backpack → Manage → Set Up From A Link"
	}
	return info, nil
}

func importedSetupLink(l ShareLink) (SetupLinkInfo, error) {
	raw, err := l.Encode()
	if err != nil {
		return SetupLinkInfo{}, err
	}
	info := SetupLinkInfo{Name: l.Name, Link: raw, For: "kharej", Kind: l.Kind, Host: l.Host,
		Pengu: strings.HasPrefix(l.Tr, "pengu-"),
		Apply: "sudo backpack link apply '" + raw + "'", Install: InstallCommand(raw), Where: "sudo backpack link apply"}
	return info, nil
}
