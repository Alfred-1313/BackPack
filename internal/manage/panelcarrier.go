package manage

import (
	"errors"
	"net"
	"regexp"
	"slices"
	"strings"

	"github.com/backpack/backpack/internal/snispoof"
	"github.com/backpack/backpack/internal/tunnel/l3"
)

// PairedCarrier identifies carriers requiring the web wizard's peer handshake.
func PairedCarrier(carrier string) bool {
	switch strings.ToLower(strings.TrimSpace(carrier)) {
	case l3.CarrierSpoof, l3.CarrierSNI:
		return true
	}
	return false
}

// PanelSourceIPv4s deliberately excludes loopback, multicast and inactive NICs.
func PanelSourceIPv4s() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			if n, ok := addr.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
				out = append(out, n.IP.String())
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func validateLocalProfile(t *SpoofTune) error {
	if t == nil {
		return nil
	}
	if t.PeerIP != "" || t.PeerSrcIP != "" {
		return errors.New("Setup discovers the peer automatically")
	}
	if t.SrcIPs != "" && !slices.Contains(PanelSourceIPv4s(), t.SrcIPs) {
		return errors.New("select an IPv4 address assigned to this server or use Automatic")
	}
	// Deliberately keep advanced CLI-only knobs out of paired requests.
	if *t != (SpoofTune{Profile: t.Profile, SrcIPs: t.SrcIPs}) {
		return errors.New("only a packet profile and a local address are supported in the paired wizard")
	}
	_, err := spoofProfile("packet profile", t.Profile)
	return err
}

var sniLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func validatePanelSNI(domain string) error {
	if domain == "" {
		return nil
	}
	if len(domain) > snispoof.MaxNameLength || !strings.Contains(domain, ".") || net.ParseIP(domain) != nil {
		return errors.New("enter a valid DNS hostname within the TLS hello limit")
	}
	for _, label := range strings.Split(domain, ".") {
		if !sniLabel.MatchString(label) {
			return errors.New("enter a DNS hostname without a scheme, port or path")
		}
	}
	return nil
}

func preparePanelCarrier(n *NewDirectTunnel) error {
	if n.SetupFamily != "" && n.SetupFamily != "ipv4" {
		return errors.New("this carrier requires an IPv4 path")
	}
	n.SetupFamily, n.PeerAddr = "ipv4", ""
	if n.SpoofPeerIP != "" || n.Stealth {
		return errors.New("use the paired carrier settings")
	}
	if n.Carrier == l3.CarrierSNI {
		n.Spoof = nil
		n.SNIDomain = strings.ToLower(strings.TrimSpace(n.SNIDomain))
		return validatePanelSNI(n.SNIDomain)
	}
	n.SNIDomain = ""
	return validateLocalProfile(n.Spoof)
}

// SetPairedTestOptions uses the same validation as the setup wizard.
func (o *ConnTestOptions) SetPairedTestOptions(domain, profile, source string) error {
	if o.Direct && o.selected("direct", l3.CarrierSNI) {
		o.SNIDomain = strings.ToLower(strings.TrimSpace(domain))
		if err := validatePanelSNI(o.SNIDomain); err != nil {
			return err
		}
	}
	if o.Direct && o.selected("direct", l3.CarrierSpoof) {
		if err := validateLocalProfile(&SpoofTune{Profile: profile, SrcIPs: source}); err != nil {
			return err
		}
		o.DirectProfile, o.DirectSource = profile, source
	}
	return nil
}
