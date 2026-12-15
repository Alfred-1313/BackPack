package manage

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage/core"
)

const helperEditScheme = "backpack-edit://1."

type helperPeerEdit struct {
	Old     removalLink                `json:"old"`
	Next    string                     `json:"next"`
	Changes map[string]json.RawMessage `json:"changes"`
	Resume  string                     `json:"resume,omitempty"`
}

type HelperEditResult struct {
	PeerToken string
	Setup     *SetupLinkInfo
}

var helperEditMu sync.Mutex

func EditHelperTunnel(name string, edit HelperEdit) (HelperEditResult, error) {
	if err := core.CheckName(name); err != nil {
		return HelperEditResult{}, err
	}
	helperEditMu.Lock()
	defer helperEditMu.Unlock()
	raw, err := os.ReadFile(app.ConfigPath(name))
	if err != nil {
		return HelperEditResult{}, err
	}
	if edit.Revision != helperEditRevision(string(raw)) {
		return HelperEditResult{}, errors.New("the tunnel changed while it was open; reopen Edit and try again")
	}
	body, before, after, shared, err := prepareHelperEdit(name, string(raw), edit.Changes, false)
	if err != nil {
		return HelperEditResult{}, err
	}

	var result HelperEditResult
	resumeStop := func() {}
	keepResume := false
	defer func() {
		if !keepResume {
			resumeStop()
		}
	}()
	if len(shared) > 0 {
		old, side := peerRemovalIdentity(Tunnel{Name: name}, before)
		if side == "iran" && old != "" {
			next, _ := peerRemovalIdentity(Tunnel{Name: name}, after)
			if next == "" {
				return HelperEditResult{}, errors.New("the new settings cannot identify this tunnel on Kharej")
			}
			paired := helperPeerEdit{Old: removalLink{Name: name, ID: old}, Next: next, Changes: shared}
			// A direct KCP client can establish sessions with the old server
			// while its peer is being edited. Restart the client after Kharej
			// has applied the new settings, rather than waiting for stale SMUX
			// sessions to expire. The existing pinned Setup channel acknowledges it.
			if after.Paqet.Present() {
				resume, stop, err := paqetEditResume(name, body, after.Paqet.IranHost, after.Paqet.KharejHost)
				if err != nil {
					return HelperEditResult{}, err
				}
				resumeStop = stop
				paired.Resume = resume
			}
			data, err := json.Marshal(paired)
			if err != nil {
				return HelperEditResult{}, err
			}
			result.PeerToken = helperEditScheme + base64.RawURLEncoding.EncodeToString(data)
			kind := "reverse"
			if before.CPTunnel.Present() || before.CTunnel.Direction == "direct" || before.WatTunnel.Direction == "direct" || before.EZTunnel.Direction == "direct" ||
				before.Matrix.Direction == "direct" || before.Paqet.Present() || before.Pengu.Direction == "direct" ||
				before.Backhaul.Mode == "tun-ipx" || before.Dagger.Flavor == "tun" {
				kind = "direct"
			}
			result.Setup = &SetupLinkInfo{Name: name, Kind: kind, For: "kharej",
				Apply: "sudo backpack link update '" + result.PeerToken + "'"}
		}
	}
	if err := checkHelperEditPorts(before, after); err != nil {
		return HelperEditResult{}, err
	}
	err = writeHelperEdit(name, string(raw), body)
	keepResume = err == nil
	return result, err
}

func ApplyHelperPeerEdit(raw, name string) (string, error) {
	token, ok := strings.CutPrefix(strings.TrimSpace(raw), helperEditScheme)
	if !ok || len(token) > 16384 {
		return "", errors.New("expected an edit link from the Iran panel")
	}
	data, err := base64.RawURLEncoding.DecodeString(token)
	var edit helperPeerEdit
	if err != nil || json.Unmarshal(data, &edit) != nil || core.CheckName(edit.Old.Name) != nil ||
		!validHelperEditID(edit.Old.ID) || !validHelperEditID(edit.Next) {
		return "", errors.New("invalid tunnel edit link")
	}
	if name != "" {
		if err := core.CheckName(name); err != nil {
			return "", err
		}
	}

	helperEditMu.Lock()
	defer helperEditMu.Unlock()
	match, err := findLinkedPeer(edit.Old, edit.Next, name, core.List(), core.LoadTunnelConfig)
	if err != nil {
		return "", err
	}
	beforeBody, err := os.ReadFile(app.ConfigPath(match.Name))
	if err != nil {
		return "", err
	}
	body, before, after, _, err := prepareHelperEdit(match.Name, string(beforeBody), edit.Changes, true)
	if err != nil {
		return "", err
	}
	id, side := peerRemovalIdentity(match, before)
	next, _ := peerRemovalIdentity(match, after)
	if side != "kharej" || (id != edit.Old.ID && id != edit.Next) || next != edit.Next {
		return "", fmt.Errorf("the edit does not match the settings of %q", match.Name)
	}
	if err := checkHelperEditPorts(before, after); err != nil {
		return "", err
	}
	if edit.Resume != "" {
		link, err := decodePeerJoin(edit.Resume)
		host, _, _ := net.SplitHostPort(link.Addr)
		if err != nil || !after.Paqet.Present() || link.Matrix || host != after.Paqet.IranHost {
			return "", errors.New("invalid Paqet edit acknowledgement")
		}
	}
	if err := writeHelperEdit(match.Name, string(beforeBody), body); err != nil {
		return "", err
	}
	if edit.Resume != "" {
		if _, err := fetchPeerJoin(edit.Resume); err != nil {
			return "", fmt.Errorf("settings saved on Kharej; could not restart the Paqet client on Iran: %w", err)
		}
	}
	return match.Name, nil
}

func paqetEditResume(name, body, host, peer string) (string, context.CancelFunc, error) {
	lifetime, stop := context.WithCancel(context.Background())
	info, err := beginPeerJoinAt(lifetime, host, name, "direct", func(_ context.Context, _, remote string) (peerJoinResult, error) {
		if remote != peer {
			return peerJoinResult{}, errors.New("this edit belongs to another Kharej")
		}
		current, err := os.ReadFile(app.ConfigPath(name))
		if err != nil || helperEditRevision(string(current)) != helperEditRevision(body) {
			return peerJoinResult{}, errors.New("Paqet changed after this edit was issued; reopen Edit")
		}
		return peerJoinResult{}, core.RestartService(app.ServiceName(name))
	})
	if err != nil {
		stop()
		return "", nil, err
	}
	// Apply has fixed command words followed by one single-quoted Setup token.
	_, token, ok := strings.Cut(info.Apply, "'")
	if !ok {
		stop()
		return "", nil, errors.New("missing Paqet edit acknowledgement")
	}
	return strings.TrimSuffix(token, "'"), stop, nil
}

func validHelperEditID(s string) bool {
	_, err := hex.DecodeString(s)
	return len(s) == 64 && err == nil
}
