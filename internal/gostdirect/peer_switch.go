package gostdirect

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/backpack/backpack/internal/app"
)

type switchFile struct {
	name          string
	before, after []byte
}

// PeerSwitch stages a new TLS relay identity and a matching Iran chain. The
// previous relay cannot impersonate the new host with its old cert or password.
type PeerSwitch struct {
	SetupToken string
	dir        string
	files      []switchFile
}

func PreparePeerSwitch(root, name string, version int, peer netip.Addr) (PeerSwitch, error) {
	var plan PeerSwitch
	if !instanceName.MatchString(name) || !peer.Is4() || !peer.IsGlobalUnicast() || version != 2 && version != 3 {
		return plan, errors.New("invalid GOST relay or new Kharej IPv4 address")
	}
	plan.dir = filepath.Join(root, name)
	read := func(file string) ([]byte, error) {
		name := filepath.Join(plan.dir, file)
		st, err := os.Lstat(name)
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() || st.Size() > 64<<10 {
			return nil, fmt.Errorf("invalid GOST %s", file)
		}
		return os.ReadFile(name)
	}
	saved, err := read("setup-token")
	if err != nil {
		return plan, err
	}
	info, err := ReadTokenInfo(string(saved))
	if err != nil || info.Name != name || info.Version != version {
		return plan, errors.New("the saved GOST Setup token does not match the tunnel")
	}
	prefix, encoded, _ := strings.Cut(strings.TrimSpace(string(saved)), ".")
	payload, _ := base64.StdEncoding.DecodeString(encoded)
	var token map[string]any
	if err := json.Unmarshal(payload, &token); err != nil {
		return plan, err
	}
	port, ok := token["port"].(float64)
	old, hostOK := token["peer"].(string)
	oldAddr, oldErr := netip.ParseAddr(old)
	if !ok || port != float64(int(port)) || port < 1 || port > 65535 || !hostOK || oldErr != nil || !oldAddr.Is4() {
		return plan, errors.New("invalid saved GOST relay endpoint")
	}
	cfg, err := read("gost.json")
	if err != nil {
		return plan, err
	}
	cert, err := read("cert.pem")
	if err != nil {
		return plan, err
	}
	if token["certificate"] != string(cert) {
		return plan, errors.New("the GOST certificate differs from its Setup token")
	}
	newCert, newKey, err := relayTLSIdentity(peer)
	if err != nil {
		return plan, err
	}
	var key [36]byte
	if _, err := rand.Read(key[:]); err != nil {
		return plan, err
	}
	password := base64.RawURLEncoding.EncodeToString(key[:])
	servicePort := strconv.Itoa(int(port))
	from, to := net.JoinHostPort(old, servicePort), net.JoinHostPort(peer.String(), servicePort)
	rendered, err := switchRelayChain(cfg, version, from, to, peer.String(), password)
	if err != nil {
		return plan, err
	}
	token["peer"], token["password"], token["certificate"], token["key"] = peer.String(), password, string(newCert), string(newKey)
	encodedToken, err := json.Marshal(token)
	if err != nil {
		return plan, err
	}
	plan.SetupToken = prefix + "." + base64.StdEncoding.EncodeToString(encodedToken)
	plan.files = []switchFile{
		{"cert.pem", cert, newCert},
		{"setup-token", saved, []byte(plan.SetupToken)},
		{"gost.json", cfg, rendered},
	}
	return plan, nil
}

func (p PeerSwitch) MatchesToken(token string) bool {
	for _, f := range p.files {
		if f.name == "setup-token" {
			return strings.TrimSpace(string(f.before)) == token
		}
	}
	return false
}

func (p PeerSwitch) CheckUnchanged() error {
	for _, f := range p.files {
		body, err := os.ReadFile(filepath.Join(p.dir, f.name))
		if err != nil || !bytes.Equal(body, f.before) {
			return errors.New("the GOST tunnel changed. Reopen Setup link in the Iran panel")
		}
	}
	return nil
}

// Save runs after the caller stops the old instance. A write failure restores
// only the files changed by this call. Data-path reachability is checked after
// startup and does not undo a saved destination.
func (p PeerSwitch) Save() error {
	for i, f := range p.files {
		if err := app.WriteFileAtomic(filepath.Join(p.dir, f.name), f.after, 0600); err != nil {
			for j := i - 1; j >= 0; j-- {
				saved := p.files[j]
				err = errors.Join(err, app.WriteFileAtomic(filepath.Join(p.dir, saved.name), saved.before, 0600))
			}
			return err
		}
	}
	return nil
}

func switchRelayChain(body []byte, version int, from, to, host, password string) ([]byte, error) {
	var config map[string]any
	if err := json.Unmarshal(body, &config); err != nil {
		return nil, err
	}
	refuse := errors.New("the configured GOST chain does not match its saved Setup token")
	if version == 2 {
		nodes, ok := config["ChainNodes"].([]any)
		if !ok || len(nodes) != 1 {
			return nil, refuse
		}
		raw, ok := nodes[0].(string)
		if !ok {
			return nil, refuse
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host != from || u.Scheme != "relay+tls" || u.User == nil {
			return nil, refuse
		}
		u.Host, u.User = to, url.UserPassword(u.User.Username(), password)
		nodes[0] = u.String()
	} else {
		chain := onlyObject(config["chains"])
		hop := onlyObject(chain["hops"])
		node := onlyObject(hop["nodes"])
		dialer, _ := node["dialer"].(map[string]any)
		connector, _ := node["connector"].(map[string]any)
		tls, _ := dialer["tls"].(map[string]any)
		auth, _ := connector["auth"].(map[string]any)
		if node["addr"] != from || tls == nil || auth == nil || dialer["type"] != "tls" || connector["type"] != "relay" {
			return nil, refuse
		}
		node["addr"], tls["serverName"], auth["password"] = to, host, password
	}
	return json.MarshalIndent(config, "", "  ")
}

func onlyObject(list any) map[string]any {
	values, _ := list.([]any)
	if len(values) != 1 {
		return nil
	}
	v, _ := values[0].(map[string]any)
	return v
}

func relayTLSIdentity(peer netip.Addr) ([]byte, []byte, error) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	certificate := &x509.Certificate{
		SerialNumber: serial, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0),
		IPAddresses: []net.IP{net.IP(peer.AsSlice())}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	encoded, err := x509.CreateCertificate(rand.Reader, certificate, certificate, private.Public(), private)
	if err != nil {
		return nil, nil, err
	}
	secret, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: encoded}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret}), nil
}
