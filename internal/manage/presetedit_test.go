package manage

import (
	"encoding/json"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/backpack/backpack/config"
)

func postedTune(t *testing.T, js string) *FineTune {
	t.Helper()
	var f FineTune
	if err := json.Unmarshal([]byte(js), &f); err != nil {
		t.Fatal(err)
	}
	return &f
}

// The Edit form posts every Fine Tune field, filled with the tunnel's current
// values. Changing the preset on that form must give the new preset's numbers
// and name — it used to put the old preset's numbers back over it and clear
// the name, so a tunnel moved to Turbo stayed on Balance's settings.
func TestAPresetChangedOnTheEditFormTakes(t *testing.T) {
	var s TunnelSpec
	s.Transport = "kcp"
	ApplyPreset(&s, PresetBalance)
	shown := tuneOf(s)
	form, _ := json.Marshal(shown) // everything the form displays, posted back

	posted := postedTune(t, string(form)).changedFrom(shown)
	ApplyPreset(&s, PresetTurbo)
	if len(posted.sent) > 0 {
		posted.apply(&s)
	}

	var want TunnelSpec
	want.Transport = "kcp"
	ApplyPreset(&want, PresetTurbo)
	if s.Preset != PresetTurbo {
		t.Fatalf("preset is %q after choosing Turbo", s.Preset)
	}
	if s.ConnectionPool != want.ConnectionPool || s.KCPInterval != want.KCPInterval ||
		s.KeepAlive != want.KeepAlive || s.Heartbeat != want.Heartbeat {
		t.Fatalf("Balance's numbers came back over Turbo: %+v", tuneOf(s))
	}
}

// A number changed on the same form still wins over the preset, and makes the
// tunnel custom — the one case where the preset's name should go.
func TestAKnobChangedOnTheEditFormWinsAndMakesItCustom(t *testing.T) {
	var s TunnelSpec
	s.Transport = "kcp"
	ApplyPreset(&s, PresetTurbo)
	shown := tuneOf(s)
	edited := shown
	edited.ConnectionPool = shown.ConnectionPool + 5
	form, _ := json.Marshal(edited)
	posted := postedTune(t, string(form)).changedFrom(shown)
	posted.apply(&s)
	if s.ConnectionPool != shown.ConnectionPool+5 || s.Preset != "" {
		t.Fatalf("pool %d preset %q", s.ConnectionPool, s.Preset)
	}
}

// Saving the form with only the UDP switch changed keeps the preset.
func TestAnUnrelatedSwitchKeepsThePreset(t *testing.T) {
	var s TunnelSpec
	s.Transport = "tcpmux"
	ApplyPreset(&s, PresetTurbo)
	shown := tuneOf(s)
	edited := shown
	edited.AcceptUDP = !shown.AcceptUDP
	form, _ := json.Marshal(edited)
	posted := postedTune(t, string(form)).changedFrom(shown)
	posted.apply(&s)
	if s.Preset != PresetTurbo || s.AcceptUDP == shown.AcceptUDP {
		t.Fatalf("preset %q acceptUDP %v", s.Preset, s.AcceptUDP)
	}
}

// The Add form posts only the boxes that were filled. One switch touched must
// not read every other knob as zero — heartbeat off, Nagle on, FEC off — nor
// clear the preset.
func TestAPartlyFilledAddFormLeavesThePresetAlone(t *testing.T) {
	var s TunnelSpec
	s.Transport = "kcp"
	ApplyPreset(&s, PresetTurbo)
	before := s
	postedTune(t, `{"acceptUDP": true}`).apply(&s)
	if s.Heartbeat != before.Heartbeat || s.Nodelay != before.Nodelay ||
		s.KCPDataShards != before.KCPDataShards || s.Preset != PresetTurbo {
		t.Fatalf("a missing key was read as zero: heartbeat %d nodelay %v shards %d preset %q",
			s.Heartbeat, s.Nodelay, s.KCPDataShards, s.Preset)
	}
	if !s.AcceptUDP {
		t.Fatal("the one switch that was sent was not applied")
	}
}

// Rebuild uses the creation path. Forwarding, encryption and speed are
// independent controls even when the editor posts them with a preset.
func TestPanelPresetTCPRebuild(t *testing.T) {
	for _, proto := range []string{"tcp", "both", "udp"} {
		t.Run(proto, func(t *testing.T) {
			form := NewTunnel{Role: "server", Transport: "tcp", Name: "TR", TunnelPort: "7221",
				Token: "fixture", Ports: "443=443", Preset: PresetAggressive,
				Tune: postedTune(t, `{"portProtocol":"`+proto+`","encryption":"none","speed":"none","logLevel":"info","mss":0,"logJSON":false,"zeroCopy":false}`)}
			spec, err := specFromNew(form)
			if err != nil {
				t.Fatal(err)
			}
			var cfg config.Config
			if _, err := toml.Decode(spec.Render(), &cfg); err != nil {
				t.Fatal(err)
			}
			got := cfg.Server
			if got.Preset != PresetAggressive || got.Heartbeat != 20 || got.Keepalive != 75 || got.ChannelSize != 4096 || !got.Nodelay || spec.PortProtocol() != proto {
				t.Fatalf("saved %q, heartbeat %d, keepalive %d, channel %d, no-delay %t, forwarding %s", got.Preset, got.Heartbeat, got.Keepalive, got.ChannelSize, got.Nodelay, spec.PortProtocol())
			}
		})
	}
}

func TestPanelPresetFullEdit(t *testing.T) {
	for _, family := range TransportFamilies() {
		for _, entry := range family.Entries {
			transport := entry.Value
			if managedTransport(transport) {
				transport = "tcp"
			}
			if base, _, ok := experimentalBase(transport); ok {
				transport = base
			}
			if !validTransport(transport) {
				continue
			}
			t.Run(entry.Value, func(t *testing.T) {
				for _, role := range []string{"server", "client"} {
					for _, p := range Presets() {
						if !presetSuitsTransport(p.Value, transport) {
							continue
						}
						s := TunnelSpec{Role: role, Transport: transport}
						start := PresetBalance
						if start == p.Value {
							start = PresetAggressive
						}
						ApplyPreset(&s, start)
						shown := tuneOf(s)
						want := s
						ApplyPreset(&want, p.Value)
						posted := shown
						posted.LogJSON = true
						posted.MSS = 1234
						posted.Heartbeat = want.Heartbeat
						data, err := json.Marshal(posted)
						if err != nil {
							t.Fatal(err)
						}
						edit := TunnelEdit{Preset: p.Value, Tune: postedTune(t, string(data))}
						if _, err := edit.editTuning(&s, shown); err != nil {
							t.Fatal(err)
						}
						want.LogFormat = "json"
						want.MSS = 1234
						if s.Preset != want.Preset || s.Render() != want.Render() {
							t.Fatalf("%s %s became %q or inherited old tuning", role, p.Value, s.Preset)
						}
					}
				}
			})
		}
	}
}

func TestPanelPresetOnlyEffectiveOverridesAreCustom(t *testing.T) {
	for _, tc := range []struct {
		transport, body string
		custom          bool
	}{
		{"tcp", `{"speed":"stripe","stripeConns":3,"encryption":"stealth","shadowSni":"example.org"}`, false},
		{"tcp", `{"heartbeat":20,"keepAlive":0,"channelSize":4096,"nodelay":true}`, false},
		{"tcp", `{"muxCon":19,"kcpMTU":1300,"connectionPool":6}`, false},
		{"tcp", `{"heartbeat":0}`, true},
		{"tcp", `{"nodelay":false}`, true},
		{"tcpmux", `{"muxCon":19}`, true},
		{"kcp", `{"kcpMTU":1200,"kcpDataShards":0}`, true},
	} {
		s := TunnelSpec{Role: "server", Transport: tc.transport}
		ApplyPreset(&s, PresetAggressive)
		postedTune(t, tc.body).apply(&s)
		if (s.Preset == "") != tc.custom {
			t.Errorf("%s %s -> %q", tc.transport, tc.body, s.Preset)
		}
	}
}

func TestPanelPresetLegacyConfig(t *testing.T) {
	for _, transport := range []string{"tcp", "tcpmux", "ws", "wss", "wsmux", "wssmux", "kcp", "xdi", "udp", "udp-padder", "pck", "stealth", "quic"} {
		for _, role := range []string{"server", "client"} {
			for _, p := range Presets() {
				if !presetSuitsTransport(p.Value, transport) {
					continue
				}
				s := TunnelSpec{Role: role, Transport: transport}
				ApplyPreset(&s, p.Value)
				s.Preset = ""
				s.AcceptUDP = true
				s.MSS = 1290
				var cfg config.Config
				if _, err := toml.Decode(s.Render(), &cfg); err != nil {
					t.Fatal(err)
				}
				got := ConfigPreset(&cfg, role)
				want := s.PerformancePreset()
				if got != want || (got != "" && got != p.Value) || transport == "tcp" && got != p.Value {
					t.Errorf("%s %s %s: recovered %q, want %q", role, transport, p.Value, got, want)
				}
				cfg.Server.Keepalive++
				cfg.Client.Keepalive++
				if ConfigPreset(&cfg, role) != "" || cfg.Server.Preset != "" || cfg.Client.Preset != "" {
					t.Fatal("manual tuning relabeled or config mutated")
				}
			}
		}
	}
}

func TestPanelPresetManualChangeAndIndependentOptions(t *testing.T) {
	s := TunnelSpec{Role: "server", Transport: "tcp"}
	ApplyPreset(&s, PresetBalance)
	s.MSS, s.LogLevel = 1270, "debug"
	shown := tuneOf(s)
	form := shown
	form.KeepAlive = 61
	body, err := json.Marshal(form)
	if err != nil {
		t.Fatal(err)
	}
	edit := TunnelEdit{Preset: PresetAggressive, Tune: postedTune(t, string(body))}
	if _, err := edit.editTuning(&s, shown); err != nil {
		t.Fatal(err)
	}
	if s.Preset != "" || s.KeepAlive != 61 || s.ChannelSize != 4096 || s.Heartbeat != 20 || s.MSS != 1270 || s.LogLevel != "debug" {
		t.Errorf("wrong result after mixed edit: %q %+v", s.Preset, tuneOf(s))
	}
}
