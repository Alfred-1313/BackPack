package manage

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"os"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/matrix"
)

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
