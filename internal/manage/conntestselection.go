package manage

import (
	"cmp"
	"fmt"
	"slices"
)

type ConnTestTransport struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Family string `json:"family"`
}

// ConnTestTransportOptions uses the same carrier IDs as the actual test cases.
func ConnTestTransportOptions(kind string) []ConnTestTransport {
	var native []string
	switch kind {
	case "reverse":
		native = connTestReverse
	case "direct":
		native = connTestDirect
	default:
		return nil
	}
	options := make([]ConnTestTransport, 0, len(native))
	add := func(id string) {
		if !slices.ContainsFunc(options, func(o ConnTestTransport) bool { return o.ID == id }) {
			_, _, family := transportMenuPosition(kind, id)
			options = append(options, ConnTestTransport{ID: id, Name: ctNameOf(kind, id), Family: family})
		}
	}
	for _, id := range native {
		add(id)
	}
	for _, c := range append(ctExtraCases(), ctDaggerCases()...) {
		if c.kind == kind {
			add(c.tr)
		}
	}
	slices.SortStableFunc(options, func(a, b ConnTestTransport) int {
		af, ar, _ := transportMenuPosition(kind, a.ID)
		bf, br, _ := transportMenuPosition(kind, b.ID)
		if af != bf {
			return cmp.Compare(af, bf)
		}
		return cmp.Compare(ar, br)
	})
	return options
}

// ConnTestProtocols limits each included direction. An empty list tests it in full.
type ConnTestProtocols struct {
	Reverse []string
	Direct  []string
}

// ConnTestSelection translates the operator's choices into engine options.
// Empty scope and measurement preserve the full test for existing callers.
func ConnTestSelection(scope, measurement string, protocols ConnTestProtocols, root bool) (ConnTestOptions, error) {
	o := ConnTestOptions{scope: scope, ExtraTransports: true}
	switch scope {
	case "", "all":
		o.scope, o.Direct = "all", root
	case "reverse":
	case "direct", "spoof":
		if !root {
			return o, fmt.Errorf("%s tests require root", scope)
		}
		o.Direct, o.ExtraTransports = scope == "direct", scope == "direct"
	default:
		return o, fmt.Errorf("choose all, reverse, direct, or spoof")
	}
	switch measurement {
	case "", "bandwidth":
	case "latency":
		o.LatencyOnly = true
	case "gaming":
		o.LatencyOnly, o.Gaming = true, true
	default:
		return o, fmt.Errorf("choose ping only, gaming or ping and bandwidth")
	}
	if o.scope == "spoof" {
		o.LatencyOnly, o.Gaming = true, false
	}
	if root && (o.scope == "all" || o.scope == "spoof") {
		o.SpoofSrc = ConnTestSpoofSource
	}
	var err error
	o.protocols.Reverse, err = ctSelectedProtocols("reverse", protocols.Reverse, o.selected("reverse", ""))
	if err != nil {
		return o, err
	}
	o.protocols.Direct, err = ctSelectedProtocols("direct", protocols.Direct, o.Direct)
	return o, err
}

func ctSelectedProtocols(kind string, ids []string, included bool) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if !included {
		return nil, fmt.Errorf("%s transports can only be selected when that direction is included", kind)
	}
	options := ConnTestTransportOptions(kind)
	if len(ids) > len(options) {
		return nil, fmt.Errorf("too many %s transports", kind)
	}
	selected := make([]string, 0, len(ids))
	for _, id := range ids {
		if !slices.ContainsFunc(options, func(o ConnTestTransport) bool { return o.ID == id }) {
			return nil, fmt.Errorf("unknown %s transport %q", kind, id)
		}
		if !slices.Contains(selected, id) {
			selected = append(selected, id)
		}
	}
	return selected, nil
}

func (o ConnTestOptions) selected(kind, id string) bool {
	if o.batchCases != nil && !o.batchCases[kind+"/"+id] {
		return false
	}
	switch kind {
	case "reverse":
		return (o.scope == "" || o.scope == "all" || o.scope == "reverse") &&
			(len(o.protocols.Reverse) == 0 || slices.Contains(o.protocols.Reverse, id))
	case "direct":
		return (o.scope == "" || o.Direct) &&
			(len(o.protocols.Direct) == 0 || slices.Contains(o.protocols.Direct, id))
	default:
		return o.scope == "" || o.scope == "all" || o.scope == "spoof"
	}
}
