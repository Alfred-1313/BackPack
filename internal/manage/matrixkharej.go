package manage

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"os"
	"reflect"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/matrix"
)

func sameMatrixKharejIdentity(old, next config.MatrixConfig) bool {
	kharej := next.Direction == matrix.Direct && next.Local.Name == matrix.Main ||
		next.Direction == matrix.Reverse && next.Local.Name != matrix.Main
	return kharej && old.Present() && old.Direction == next.Direction && old.Subnet == next.Subnet &&
		old.Local.Name == next.Local.Name && old.Local.Address == next.Local.Address &&
		old.Local.IP == next.Local.IP && old.Local.Port == next.Local.Port &&
		len(old.Ports) == 0 && !old.AcceptUDP && len(next.Peers) == 1 && reflect.DeepEqual(old.Peers, next.Peers)
}

// Reopening authenticated Setup rotates this node's key. Only the matching
// Kharej identity may be replaced; an unrelated same-name network is preserved.
func installMatrixKharejSetup(ctx context.Context, name string, next config.MatrixConfig) (string, bool, error) {
	if !validName(name) {
		return "", false, errors.New("invalid Matrix tunnel name")
	}
	if err := matrix.Validate(next); err != nil {
		return "", false, err
	}
	matrixMu.Lock()
	var previous config.Config
	raw, err := os.ReadFile(app.ConfigPath(name))
	if errors.Is(err, os.ErrNotExist) {
		matrixMu.Unlock()
		return installMatrix(ctx, name, next)
	}
	defer matrixMu.Unlock()
	if err != nil {
		return "", false, err
	}
	if _, err := toml.Decode(string(raw), &previous); err != nil { return "", false, err }
	if !sameMatrixKharejIdentity(previous.Matrix, next) {
		return "", false, errors.New("a different Matrix network already uses this name on Kharej")
	}
	var body bytes.Buffer
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil { return "", false, err }
	table, ok := doc["matrix"].(map[string]any)
	if !ok { return "", false, errors.New("Matrix configuration is missing") }
	table["local"], table["peers"], table["private_key"] = next.Local, next.Peers, next.PrivateKey
	table["mtu"], table["txqueuelen"] = next.MTU, next.TxQueueLen
	if err := toml.NewEncoder(&body).Encode(doc); err != nil {
		return "", false, err
	}
	rendered := body.String()
	if merged, ok := preserveComments(string(raw), rendered); ok { rendered = merged }
	if err := app.WriteFileAtomic(app.ConfigPath(name), []byte(rendered), app.TunnelConfigMode); err != nil {
		return "", false, err
	}
	service := app.ServiceName(name)
	if err := RestartService(service); err != nil {
		return service, false, errors.Join(err, StopService(service))
	}
	return service, IsActive(service), nil
}

func PrepareMatrixKharej(ctx context.Context, name, node string) (SetupLinkInfo, error) {
	if !validName(name) {
		return SetupLinkInfo{}, errors.New("invalid tunnel name")
	}
	raw, err := os.ReadFile(app.ConfigPath(name))
	if err != nil {
		return SetupLinkInfo{}, err
	}
	var cfg config.Config
	if _, err := toml.Decode(string(raw), &cfg); err != nil || !cfg.Matrix.Present() {
		return SetupLinkInfo{}, errors.New("Matrix network not found")
	}
	c := cfg.Matrix
	iran := c.Direction == matrix.Direct && c.Local.Name != matrix.Main ||
		c.Direction == matrix.Reverse && c.Local.Name == matrix.Main
	if !iran {
		return SetupLinkInfo{}, errors.New("open Setup on the Iran end of the Matrix tunnel")
	}
	old, idx, err := findMatrixKharej(c.Peers, node)
	if err != nil {
		return SetupLinkInfo{}, err
	}
	host, err := netip.ParseAddr(c.Local.Address)
	if err != nil || !host.IsGlobalUnicast() {
		return SetupLinkInfo{}, errors.New("could not determine Iran's reachable address for this Matrix network")
	}
	ctx = context.WithValue(ctx, existingPeerSetupKey{}, true)
	stage, err := beginPeerJoinProtocol(ctx, host.String(), name, c.Direction, true, func(_ context.Context, _, addr, key string) (peerJoinResult, error) {
		peerIP, err := netip.ParseAddr(addr)
		if err != nil || peerIP.BitLen() != host.BitLen() || !peerIP.IsGlobalUnicast() || peerIP == host {
			return peerJoinResult{}, errors.New("run Setup from a different Kharej address in the tunnel's IP family")
		}
		peer := old
		peer.Address, peer.Key = addr, key
		next := c
		next.Peers = append([]config.MatrixHost(nil), c.Peers...)
		next.Peers[idx] = peer
		if err := matrix.Validate(next); err != nil {
			return peerJoinResult{}, err
		}
		var doc map[string]any
		if _, err := toml.Decode(string(raw), &doc); err != nil {
			return peerJoinResult{}, err
		}
		table, ok := doc["matrix"].(map[string]any)
		if !ok {
			return peerJoinResult{}, errors.New("Matrix configuration is missing")
		}
		table["peers"] = next.Peers
		doc["kharej_setup_peer"] = addr
		doc["kharej_setup_node"] = peer.Name
		var out bytes.Buffer
		if err := toml.NewEncoder(&out).Encode(doc); err != nil {
			return peerJoinResult{}, err
		}
		updatedConfig := out.String()
		if merged, ok := preserveComments(string(raw), updatedConfig); ok {
			updatedConfig = merged
		}
		confirm, err := beginPeerJoinAt(ctx, host.String(), name, c.Direction, func(joinCtx context.Context, _, from string) (peerJoinResult, error) {
			if from != addr {
				return peerJoinResult{}, errors.New("confirm Setup from the same Kharej address")
			}
			updated := cfg
			updated.Matrix, updated.KharejSetupPeer, updated.KharejSetupNode = next, addr, peer.Name
			return switchKharej(joinCtx, name, raw, updatedConfig, updated, addr)
		})
		if err != nil {
			return peerJoinResult{}, err
		}
		far := config.MatrixConfig{Direction: c.Direction, Subnet: c.Subnet, Local: peer,
			Peers: []config.MatrixHost{c.Local}, MTU: c.MTU, TxQueueLen: c.TxQueueLen}
		return peerJoinResult{Driver: matrix.ID, Name: name, Mode: matrix.ID, Matrix: &far,
			Confirmation: FindSetupLink(confirm.Apply)}, nil
	})
	if err != nil {
		return SetupLinkInfo{}, err
	}
	stage.Link = FindSetupLink(stage.Apply)
	stage.Host, stage.SetupMayMoveKharej = host.String(), true
	return stage, nil
}

func findMatrixKharej(peers []config.MatrixHost, name string) (config.MatrixHost, int, error) {
	if name == "" && len(peers) == 1 {
		return peers[0], 0, nil
	}
	for i, peer := range peers {
		if name != "" && name == peer.Name {
			return peer, i, nil
		}
	}
	return config.MatrixHost{}, 0, errors.New("select the existing Matrix node to replace")
}
