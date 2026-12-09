package manage

import (
	"fmt"
	"strings"

	"github.com/backpack/backpack/internal/backhaulpremium"
	"github.com/backpack/backpack/internal/easytier"
	"github.com/backpack/backpack/internal/matrix"
	"github.com/backpack/backpack/internal/nativebackhaul"
	"github.com/backpack/backpack/internal/omni"
	"github.com/backpack/backpack/internal/pahlavi"
	"github.com/backpack/backpack/internal/paqetcore"
	"github.com/backpack/backpack/internal/pengutunnel"
)

// SetupTuning is shared by the imported transports' setup forms. The preset
// supplies the default and a manual value overrides only the advertised setting.
type SetupTuning struct {
	Preset         string `json:"preset"`
	Value          *int   `json:"value"`
	RestartSeconds *int   `json:"restartSeconds"`
	MTU            *int   `json:"mtu"`
}

type SetupPerformance struct {
	Label         string         `json:"label"`
	Values        map[string]int `json:"values"`
	OverrideLabel string         `json:"overrideLabel"`
	Min           int            `json:"min"`
	Max           int            `json:"max"`
	Restart       bool           `json:"restart,omitempty"`
	MTU           bool           `json:"mtu,omitempty"`
	MTUMax        int            `json:"mtuMax,omitempty"`
	DefaultMTU    int            `json:"defaultMtu,omitempty"`
}

func performance(label string, balance, turbo, aggressive, minValue, maxValue int) SetupPerformance {
	return SetupPerformance{Label: label, OverrideLabel: label, Min: minValue, Max: maxValue,
		Values: map[string]int{PresetBalance: balance, PresetTurbo: turbo, PresetAggressive: aggressive}}
}

var setupPerformance = buildSetupPerformance()

func buildSetupPerformance() map[string]SetupPerformance {
	m := map[string]SetupPerformance{}
	m[paqetcore.Transport] = performance("Parallel connections", 1, 3, 6, 1, 64)
	p := m[paqetcore.Transport]
	p.MTU, p.MTUMax = true, 1500
	m[paqetcore.Transport] = p
	m[pahlavi.Transport] = performance("Parallel connections", 64, 128, 256, 1, 2000)
	for _, mode := range pengutunnel.Options() {
		p := performance("Parallel connections", 1, 2, 4, 1, 32)
		if mode.TUN {
			p = performance("Parallel connections", 2, 8, 16, 1, 32)
			p.MTU = true
		}
		if mode.OneLane || mode.IPX {
			p = performance("TUN MTU (bytes)", 1280, 1380, 1400, 576, 1500)
		}
		m[pengutunnel.Prefix+mode.ID] = p
	}
	for _, mode := range nativebackhaul.Options() {
		p := performance("Parallel connections", 2, 4, 8, 1, 16)
		if mode.Value == "tun-tcp" {
			p = performance("Packet buffer (packets)", 32, 64, 256, 1, 1024)
			p.MTU = true
		}
		m["native-"+mode.Value] = p
	}
	for _, mode := range backhaulpremium.Options() {
		p := performance("Parallel connections", 2, 4, 8, 1, 16)
		switch mode.Value {
		case "tun-tcp":
			p = m["native-tun-tcp"]
		case "tun-ipx":
			p = performance("TUN MTU (bytes)", 1280, 1320, 1400, 576, 1500)
		}
		m[backhaulpremium.Prefix+mode.Value] = p
	}
	for _, mode := range DaggerOptions() {
		p := performance("Parallel connections", 2, 6, 12, 1, 64)
		if mode.Value == "tun" {
			p = performance("Heartbeat interval (seconds)", 20, 10, 5, 1, 60)
		}
		m["dagger-"+mode.Value] = p
	}
	for _, mode := range omni.Options() {
		p := performance("Interface transmit queue (packets)", 256, 1000, 4096, 32, 16384)
		p.Restart = mode["value"] != "gre" && mode["value"] != "fou" && mode["value"] != "vxlan"
		switch mode["value"] {
		case "gre":
			p.MTU, p.MTUMax, p.DefaultMTU = true, omni.GREMaxMTU, omni.GREDefaultMTU
		case "mux", "ws":
			p = performance("Parallel connections", 8, 16, 32, 1, 64)
			p.Restart = true
		case "stripe":
			p = performance("Stripe window slots", 512, 768, 1024, 512, 2048)
			p.Restart = true
		case "hysteria":
			p = performance("Bandwidth target (Mbit/s)", 100, 200, 400, 1, 10000)
			p.Restart = true
		}
		m["omni-"+mode["value"]] = p
	}
	gost := performance("CPU scheduling weight", 50, 100, 200, 1, 10000)
	gost.Restart = true
	m["gost-direct"] = gost
	m["gost-direct-v2"] = gost
	tinc := performance("Interface transmit queue (packets)", 256, 1000, 4096, 32, 16384)
	tinc.MTU = true
	m[matrix.ID], m[matrix.DirectID], m[matrix.ReverseID] = tinc, tinc, tinc
	gre := performance("Starting MTU (bytes)", 1280, 0, 1450, 576, 9000)
	gre.OverrideLabel = "MTU (bytes)"
	m["gre"], m["ip6gre"] = gre, gre
	tap := performance("Interface transmit queue (packets)",
		findL3Preset(PresetBalance).TxQueueLen, findL3Preset(PresetTurbo).TxQueueLen, findL3Preset(PresetAggressive).TxQueueLen, 576, 9000)
	tap.OverrideLabel = "MTU (bytes)"
	m["gretap"] = tap
	for _, carrier := range []string{"l2tpv3", "easytier"} {
		p := performance("Interface transmit queue (packets)", 1024, 4096, 16384, 576, 1450)
		p.OverrideLabel = "MTU (bytes)"
		if carrier == "easytier" {
			p.OverrideLabel = "MTU before EasyTier encryption (bytes)"
			p.Min += easytier.EncryptedMTUOverhead
		}
		m[carrier] = p
	}
	m["easytier-reverse"] = m["easytier"]
	packet := performance("MTU (bytes)", 1300, 1400, 1500, 576, 1500)
	packet.OverrideLabel = "MTU (bytes)"
	m["waterwall-packet"] = packet
	return m
}

// savedSetupTuning restores a named preset and only displays an override when
// the stored value differs from what that preset sets.
func savedSetupTuning(id, preset string, value, mtu int) *SetupTuning {
	option, ok := setupPerformance[id]
	if !ok {
		return nil
	}
	if _, ok := option.Values[preset]; !ok {
		preset = PresetTurbo
		if option.Label == option.OverrideLabel {
			for _, candidate := range []string{PresetTurbo, PresetBalance, PresetAggressive} {
				if option.Values[candidate] == value {
					preset = candidate
					break
				}
			}
		}
	}
	out := &SetupTuning{Preset: preset}
	if value > 0 && value >= option.Min && value <= option.Max &&
		(option.Label != option.OverrideLabel || value != option.Values[preset]) {
		out.Value = &value
	}
	if mtu > 0 && option.MTU {
		out.MTU = &mtu
	}
	return out
}

func SetupPerformanceOptions() map[string]SetupPerformance { return setupPerformance }

func setupTuningValue(id string, t SetupTuning) (int, error) {
	preset := strings.ToLower(strings.TrimSpace(t.Preset))
	options, ok := setupPerformance[id]
	if !ok {
		return 0, fmt.Errorf("unknown transport for performance tuning")
	}
	value, validPreset := options.Values[preset]
	if preset != "" && !validPreset {
		return 0, fmt.Errorf("choose Balance, Turbo or Aggressive")
	}
	if t.Value != nil {
		if *t.Value < options.Min || *t.Value > options.Max {
			return 0, fmt.Errorf("%s must be between %d and %d", options.OverrideLabel, options.Min, options.Max)
		}
		value = *t.Value
	}
	if t.RestartSeconds != nil && (!options.Restart || *t.RestartSeconds < 1 || *t.RestartSeconds > 60) {
		return 0, fmt.Errorf("restart delay must be supported by the transport and between 1 and 60 seconds")
	}
	maxMTU := options.MTUMax
	if maxMTU == 0 {
		maxMTU = 1400
	}
	if t.MTU != nil && (!options.MTU || *t.MTU < 576 || *t.MTU > maxMTU) {
		return 0, fmt.Errorf("MTU must be supported by the transport and between 576 and %d bytes", maxMTU)
	}
	return value, nil
}
