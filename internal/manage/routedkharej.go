package manage

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/gostdirect"
	"github.com/backpack/backpack/internal/omni"
)

type existingPeerSetupKey struct{}

func PrepareRoutedKharejSetup(ctx context.Context, name, driver, mode string) (SetupLinkInfo, error) {
	info, err := RoutedSetupLinkFor(name, driver, mode)
	if err != nil {
		return info, err
	}
	original, err := decodeRoutedLink(info.Link)
	if err != nil {
		return info, err
	}
	host := info.Host
	if !validRoutedIPv4(host) {
		host, err = setupPublicAddress("ipv4")
		if err != nil {
			return info, err
		}
	}
	ctx = context.WithValue(ctx, existingPeerSetupKey{}, true)
	stage, err := beginPeerJoinAt(ctx, host, name, info.Kind, func(_ context.Context, _, peer string) (peerJoinResult, error) {
		if !validRoutedIPv4(peer) || sameGREEndpoint(host, peer) {
			return peerJoinResult{}, errors.New("run this command on a different Kharej IPv4 address")
		}
		if driver == "gost" {
			current, err := gostdirect.ReadStatus(filepath.Join(app.ConfigDir, "gost-direct"), name)
			if err == nil && current.Role == "iran" && sameGREEndpoint(current.Peer, peer) {
				return original, nil
			}
		} else if driver == "omni" {
			_, current, err := readOmniInstance(name)
			if err == nil && sameGREEndpoint(current["PEER_IP"], peer) {
				return original, nil
			}
		}
		var setup peerJoinResult
		var commit func(context.Context) error
		switch driver {
		case "gost":
			switchPlan, err := gostdirect.PreparePeerSwitch(filepath.Join(app.ConfigDir, "gost-direct"), name, gostdirect.ModeVersion(mode), netip.MustParseAddr(peer))
			if err != nil {
				return peerJoinResult{}, err
			}
			if !switchPlan.MatchesToken(original.Token) {
				return peerJoinResult{}, errors.New("the GOST tunnel changed. Reopen Setup link in the Iran panel")
			}
			setup, commit = original, func(context.Context) error {
				return commitGostKharej(name, switchPlan)
			}
			setup.Token = switchPlan.SetupToken
		case "omni":
			var err error
			setup, commit, err = stageOmniKharej(original, peer)
			if err != nil {
				return peerJoinResult{}, err
			}
		default:
			return peerJoinResult{}, errors.New("unknown routed tunnel engine")
		}
		body, err := json.Marshal(setup)
		if err != nil {
			return peerJoinResult{}, err
		}
		raw := routedLinkScheme + base64.RawURLEncoding.EncodeToString(body)
		confirm, err := beginPeerJoinAt(ctx, host, name, info.Kind, func(joinCtx context.Context, _, from string) (peerJoinResult, error) {
			if !sameGREEndpoint(from, peer) {
				return peerJoinResult{}, errors.New("confirm Setup from the same Kharej address")
			}
			if err := commit(joinCtx); err != nil {
				return peerJoinResult{}, err
			}
			return waitForKharej(joinCtx, name, func(probe context.Context) bool {
				return RoutedKharejConnected(probe, driver, mode, name)
			}), nil
		})
		if err != nil {
			return peerJoinResult{}, err
		}
		return peerJoinResult{Driver: kharejPeerDriver, Token: raw, Confirmation: FindSetupLink(confirm.Apply)}, nil
	})
	if err != nil {
		return SetupLinkInfo{}, err
	}
	stage.Link = FindSetupLink(stage.Apply)
	stage.Host, stage.GRE, stage.SetupMayMoveKharej = host, info.GRE, true
	if driver == "gost" {
		stage.Install = app.SourceInstallGostCommand(stage.Link, gostdirect.ModeVersion(mode))
	}
	return stage, nil
}

func commitGostKharej(name string, plan gostdirect.PeerSwitch) error {
	unlock, err := lockRoutedRemoval("gost")
	if err != nil {
		return err
	}
	defer unlock()
	if err := plan.CheckUnchanged(); err != nil {
		return err
	}
	unit := "bp-gost-direct-" + name + ".service"
	active := IsActive(unit)
	if active {
		if err := StopService(unit); err != nil {
			return err
		}
	}
	if err := plan.Save(); err != nil {
		if active {
			err = errors.Join(err, RestartService(unit))
		}
		return err
	}
	if err := app.WriteFileAtomic(filepath.Join(app.ConfigDir, "gost-direct", name, "kharej-setup"), nil, 0600); err != nil {
		return fmt.Errorf("new Kharej saved; could not save its status marker: %w", err)
	}
	if err := RestartService(unit); err != nil {
		return fmt.Errorf("new Kharej saved; Iran could not start %s: %w", unit, err)
	}
	return nil
}

func rotatedOmniMuxAuth(body []byte, oldKey, newKey string) ([]byte, error) {
	var users map[string][]string
	if len(body) > 65536 || json.Unmarshal(body, &users) != nil || len(users) != 1 || len(users["backpack:"+oldKey]) == 0 {
		return nil, errors.New("the OmniTunnel Reverse Mux authentication changed. Reopen Setup link")
	}
	return json.Marshal(map[string][]string{"backpack:" + newKey: users["backpack:"+oldKey]})
}

func newHysteriaIdentity(peer string) ([]byte, []byte, error) {
	ip := net.ParseIP(peer)
	if ip == nil || ip.To4() == nil || !ip.IsGlobalUnicast() {
		return nil, nil, errors.New("invalid Hysteria Kharej address")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: peer},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.Add(365 * 24 * time.Hour),
		IPAddresses: []net.IP{ip}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), nil
}

func stageOmniKharej(original peerJoinResult, peer string) (peerJoinResult, func(context.Context) error, error) {
	name, mode := original.Name, original.Mode
	path := filepath.Join(omniGREDirectory(name), "instance.conf")
	raw, fields, err := readOmniInstance(name)
	if err != nil {
		return original, nil, err
	}
	if fields["ROLE"] != "client" || fields["TYPE"] != mode || !validRoutedIPv4(fields["LOCAL_IP"]) ||
		!validRoutedIPv4(fields["PEER_IP"]) || !validRoutedIPv4(fields["TUN_ADDR"]) || !validRoutedIPv4(fields["PEER_ADDR"]) {
		return original, nil, errors.New("the Iran OmniTunnel instance does not match Setup")
	}
	token, err := ctOmniTokenFields(original.Token)
	if err != nil || len(token) < 11 || token[0] != name || token[1] != mode || token[2] != fields["PEER_IP"] ||
		token[3] != fields["LOCAL_IP"] || token[4] != fields["PORT"] || token[5] != fields["KEY"] ||
		token[6] != fields["PEER_ADDR"] || token[7] != fields["TUN_ADDR"] {
		return original, nil, errors.New("the OmniTunnel instance changed. Reopen Setup link in the Iran panel")
	}
	key := fields["KEY"]
	switch mode {
	case "udp", "tcp", "mux", "ws", "stripe", "ackless", "hysteria", "reverse-mux":
		key, err = ctunnelSecret()
		if err != nil {
			return original, nil, err
		}
	}
	token[2], token[5] = peer, key
	next := original
	body := replaceOmniValues(raw, map[string]string{"PEER_IP": peer, "KEY": key})
	files := []omniGREFile{{path: path, data: []byte(body)}}
	previous := map[string][]byte{path: []byte(raw)}
	if mode == "hysteria" {
		if len(token) != 14 {
			return original, nil, errors.New("invalid Hysteria TLS Setup material")
		}
		certPath := filepath.Join(omniGREDirectory(name), "hy.crt")
		oldCert, err := os.ReadFile(certPath)
		if err != nil {
			return original, nil, err
		}
		savedCert, err := base64.StdEncoding.DecodeString(token[12])
		if err != nil || !bytes.Equal(bytes.TrimSpace(oldCert), bytes.TrimSpace(savedCert)) {
			return original, nil, errors.New("the Hysteria TLS identity changed. Reopen Setup link")
		}
		cert, private, err := newHysteriaIdentity(peer)
		if err != nil {
			return original, nil, err
		}
		token[12], token[13] = base64.StdEncoding.EncodeToString(cert), base64.StdEncoding.EncodeToString(private)
		files = append(files, omniGREFile{path: certPath, data: cert})
		previous[certPath] = oldCert
	}
	next.Token = base64.StdEncoding.EncodeToString([]byte(strings.Join(token, "|")))
	var previousToken, nextToken []byte
	tokenPath := filepath.Join(omniGREDirectory(name), "setup-token")
	if mode == "reverse-mux" || mode == "hysteria" {
		previousToken, err = os.ReadFile(tokenPath)
		if err != nil {
			return original, nil, err
		}
		var check peerJoinResult
		if json.Unmarshal(previousToken, &check) != nil || check.Token != original.Token || check.MuxToken != original.MuxToken {
			return original, nil, errors.New("the saved OmniTunnel Setup changed")
		}
		nextToken, err = json.Marshal(next)
		if err != nil {
			return original, nil, err
		}
		files = append(files, omniGREFile{path: tokenPath, data: nextToken})
		previous[tokenPath] = previousToken
	}
	if mode == "reverse-mux" {
		authPath := filepath.Join(omniGREDirectory(name), "mux-auth.json")
		oldAuth, err := os.ReadFile(authPath)
		if err != nil {
			return original, nil, err
		}
		nextAuth, err := rotatedOmniMuxAuth(oldAuth, fields["KEY"], key)
		if err != nil {
			return original, nil, err
		}
		files = append(files, omniGREFile{path: authPath, data: nextAuth})
		previous[authPath] = oldAuth
	}
	commit := func(ctx context.Context) error {
		unlock, err := lockOmniInstances()
		if err != nil {
			return err
		}
		defer unlock()
		for path, before := range previous {
			current, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(current, before) {
				return errors.New("the OmniTunnel changed. Reopen Setup link in the Iran panel")
			}
		}
		unit := omni.ServiceName(name)
		active := IsActive(unit)
		if active {
			if err := StopService(unit); err != nil {
				return err
			}
		}
		for i, file := range files {
			if err = app.WriteFileAtomic(file.path, file.data, 0600); err != nil {
				for _, written := range files[:i] {
					err = errors.Join(err, app.WriteFileAtomic(written.path, previous[written.path], 0600))
				}
				break
			}
		}
		if err != nil {
			if active {
				err = errors.Join(err, RestartService(unit))
			}
			return err
		}
		if err := app.WriteFileAtomic(filepath.Join(omniGREDirectory(name), "kharej-setup"), nil, 0600); err != nil {
			return fmt.Errorf("new Kharej saved; could not save its status marker: %w", err)
		}
		_, err = ctOmniRun(ctx, "", "start", name)
		if err != nil || !IsActive(unit) {
			return errors.Join(fmt.Errorf("new Kharej saved; Iran could not start %s", unit), err)
		}
		return nil
	}
	return next, commit, nil
}

func RoutedKharejConnected(ctx context.Context, driver, mode, name string) bool {
	if driver == "gost" {
		if !IsActive("bp-gost-direct-" + name + ".service") {
			return false
		}
		c, err := gostdirect.ReadStatus(filepath.Join(app.ConfigDir, "gost-direct"), name)
		if err != nil {
			return false
		}
		_, err = gostdirect.Probe(ctx, c)
		return err == nil
	}
	if driver != "omni" || !IsActive(omni.ServiceName(name)) {
		return false
	}
	if mode == "hysteria" {
		return omni.HysteriaPeerOnline(ctx, name)
	}
	_, fields, err := readOmniInstance(name)
	if err != nil || fields["TYPE"] != mode || fields["ROLE"] != "client" {
		return false
	}
	return switchedPeerPing(ctx, fields["TUN_ADDR"], fields["PEER_ADDR"])
}

func switchedRoutedPeer(ctx context.Context, name, local, peer string) bool {
	return IsActive(app.ServiceName(name)) && switchedPeerPing(ctx, local, peer)
}

func switchedPeerPing(parent context.Context, local, peer string) bool {
	local, peer = hostOnly(local), hostOnly(peer)
	l, lerr := netip.ParseAddr(local)
	p, perr := netip.ParseAddr(peer)
	if lerr != nil || perr != nil || l.BitLen() != p.BitLen() || l == p {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 1200*time.Millisecond)
	defer cancel()
	return exec.CommandContext(ctx, "ping", "-n", "-I", local, "-c", "1", "-W", "1", peer).Run() == nil
}

func applyRoutedKharej(raw, host string) (LinkApplied, string, error) {
	result, err := decodeRoutedLink(raw)
	if err != nil {
		return LinkApplied{}, "", err
	}
	result.setupHost = host
	if result.Driver == "omni" {
		fields, _ := ctOmniTokenFields(result.Token)
		if len(fields) < 11 || net.ParseIP(fields[3]) == nil {
			return LinkApplied{}, "", errors.New("invalid OmniTunnel Iran endpoint")
		}
		// The manager's generic join can replace an unrelated, same-name
		// listener. A transfer may only reuse a matching peer.
		_, old, err := readOmniInstance(result.Name)
		if err == nil {
			if old["ROLE"] != "server" || old["TYPE"] != result.Mode || old["LOCAL_IP"] != fields[2] ||
				old["PEER_IP"] != fields[3] || old["PORT"] != fields[4] || old["KEY"] != fields[5] ||
				old["TUN_ADDR"] != fields[6] || old["PEER_ADDR"] != fields[7] {
				return LinkApplied{}, "", errors.New("this Kharej already has a different OmniTunnel with that name")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return LinkApplied{}, "", err
		}
	}
	done, err := applyPeerJoinResult(result, LinkApplyOptions{})
	return done, result.Name, err
}
