package manage

import (
	"fmt"
	"slices"
	"testing"
)

func reverseMenuInput(t *testing.T, extended bool, id string) string {
	t.Helper()
	for i, group := range reverseWizardFamilies(extended) {
		for j, entry := range group.entries {
			if entry.value == id {
				return fmt.Sprintf("%d\n%d\n", i+1, j+1)
			}
		}
	}
	t.Fatalf("transport %q missing from CLI", id)
	return ""
}

func TestTransportMenuPreservesReferenceOrder(t *testing.T) {
	families := TransportMenuFamilies("reverse")
	labels := []string{"TCP", "UDP", "WebSocket", "HTTPS", "ICMP", "Experimental"}
	members := [][]string{
		{"tcp", "tcpmux", "stealth", "pck"},
		{"udp", "kcp", "quic"},
		{"ws", "wsmux", "wss", "wssmux"},
		{"naive", "xhttp", "reality"},
		{"xdi"},
		{"sudoku", "ledger", "tide", "chameleon"},
	}
	for i, label := range labels {
		if families[i].Label != label || !slices.Equal(families[i].Members[:len(members[i])], members[i]) {
			t.Fatalf("family %d: %+v", i, families[i])
		}
	}
}

func TestTransportMenuCoversSetupAndTestChoices(t *testing.T) {
	for _, direction := range []string{"reverse", "direct"} {
		t.Run(direction, func(t *testing.T) {
			families := TransportMenuFamilies(direction)
			ids := map[string]string{}
			for _, family := range families {
				for _, id := range family.Members {
					if old := ids[id]; old != "" {
						t.Errorf("%s is in both %s and %s", id, old, family.Label)
					}
					ids[id] = family.Label
				}
			}
			check := func(id string) {
				if ids[menuTransportID(direction, id)] == "" {
					t.Errorf("missing menu family for %s", id)
				}
			}
			if direction == "reverse" {
				for _, entry := range reverseTransportChoices(true) {
					check(entry.value)
				}
			} else {
				for _, carrier := range PanelDirectCarriers() {
					check(carrier["value"])
				}
			}
			options := ConnTestTransportOptions(direction)
			previousFamily, previousRank := -1, -1
			for _, option := range options {
				check(option.ID)
				family, rank, label := transportMenuPosition(direction, option.ID)
				if family < previousFamily || family == previousFamily && rank < previousRank || option.Family != label {
					t.Errorf("unexpected test ordering for %+v", option)
				}
				previousFamily, previousRank = family, rank
			}
		})
	}
}
