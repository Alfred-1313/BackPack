package gostdirect

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var instanceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)

// ErrListenerOnly means that the local port forwarder has no permanent peer
// session to observe. Probing its own TLS listener cannot establish peer health.
var ErrListenerOnly = errors.New("GOST relay is listening locally; the forwarding peer is not verified")

type StatusConfig struct {
	Endpoint, ServerName                 string
	ListenerPort, Peer, Role, Generation string
	Certificate                          []byte
	peerKey                              [32]byte
}

// ReadStatus supports configurations created before panel telemetry existed.
func ReadStatus(root, name string) (StatusConfig, error) {
	var out StatusConfig
	if !instanceName.MatchString(name) {
		return out, fmt.Errorf("invalid GOST instance name")
	}
	dir := filepath.Join(root, name)
	body, err := os.ReadFile(filepath.Join(dir, "gost.json"))
	if err != nil {
		return out, err
	}
	var cfg struct {
		ServeNodes, ChainNodes []string
		Services               []struct {
			Addr    string
			Handler struct{ Auth struct{ Password string } }
		}
		Chains []struct {
			Hops []struct {
				Nodes []struct {
					Addr      string
					Connector struct{ Auth struct{ Password string } }
				}
			}
		}
	}
	if err = json.Unmarshal(body, &cfg); err != nil {
		return out, err
	}
	var listen, password string
	if len(cfg.ServeNodes) > 0 {
		u, err := url.Parse(cfg.ServeNodes[0])
		if err != nil {
			return out, err
		}
		listen = u.Host
		password, _ = u.User.Password()
		if len(cfg.ChainNodes) > 0 {
			u, err = url.Parse(cfg.ChainNodes[0])
			if err != nil {
				return out, err
			}
			out.Endpoint = u.Host
			password, _ = u.User.Password()
		}
	} else if len(cfg.Services) > 0 {
		service := cfg.Services[0]
		listen = service.Addr
		password = service.Handler.Auth.Password
		if len(cfg.Chains) > 0 && len(cfg.Chains[0].Hops) > 0 && len(cfg.Chains[0].Hops[0].Nodes) > 0 {
			node := cfg.Chains[0].Hops[0].Nodes[0]
			out.Endpoint = node.Addr
			password = node.Connector.Auth.Password
		}
	}
	_, out.ListenerPort, err = net.SplitHostPort(listen)
	if err != nil {
		return out, fmt.Errorf("invalid GOST listener")
	}
	out.Role = "iran"
	if out.Endpoint == "" {
		out.Role = "kharej"
	}
	if _, _, err := net.SplitHostPort(out.Endpoint); out.Role == "iran" && err != nil {
		return out, fmt.Errorf("invalid GOST relay endpoint")
	}
	out.ServerName, _, _ = net.SplitHostPort(out.Endpoint)
	out.Certificate, err = os.ReadFile(filepath.Join(dir, "cert.pem"))
	if err != nil {
		return out, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(out.Certificate) {
		return out, fmt.Errorf("invalid GOST relay certificate")
	}
	var metadata struct{ Peer string }
	data, metaErr := os.ReadFile(filepath.Join(dir, "panel-peer.json"))
	if metaErr != nil && !errors.Is(metaErr, os.ErrNotExist) {
		return out, metaErr
	}
	if len(data) != 0 {
		if err := json.Unmarshal(data, &metadata); err != nil {
			return out, fmt.Errorf("invalid GOST peer metadata: %w", err)
		}
	}
	out.Peer = metadata.Peer
	if out.Role == "iran" {
		out.Peer = out.ServerName
	}
	out.Generation = fmt.Sprintf("%x", sha256.Sum256(append(body, out.Certificate...)))[:16]
	if len(password) >= 32 {
		out.peerKey = heartbeatKey(password, out.Certificate)
	}
	return out, nil
}

// Probe verifies the configured relay's certificate without sending data to
// the user's forwarded application. The latency is the TLS handshake time.
func Probe(ctx context.Context, c StatusConfig) (int, error) {
	if c.Role != "iran" || c.Endpoint == "" {
		return -1, ErrListenerOnly
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(c.Certificate) {
		return -1, fmt.Errorf("invalid GOST certificate")
	}
	dialer := tls.Dialer{Config: &tls.Config{RootCAs: pool, ServerName: c.ServerName, MinVersion: tls.VersionTLS12}}
	start := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", c.Endpoint)
	if err != nil {
		return -1, err
	}
	defer conn.Close()
	return int(time.Since(start).Milliseconds()), nil
}

func Await(name string, within time.Duration) (bool, string) {
	deadline := time.Now().Add(within)
	for {
		cfg, err := ReadStatus("/etc/backpack/gost-direct", name)
		if err == nil {
			_, err = Probe(context.Background(), cfg)
		}
		if errors.Is(err, ErrListenerOnly) {
			return false, err.Error()
		}
		if err == nil {
			return true, "GOST TLS relay certificate verified"
		}
		if time.Now().After(deadline) {
			return false, "GOST TLS relay did not answer or its certificate could not be verified"
		}
		time.Sleep(time.Second)
	}
}
