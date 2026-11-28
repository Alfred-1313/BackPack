package manage

import (
	"fmt"
	"slices"
)

type ConnTestTransport struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ConnTestDirectOptions uses the same carrier IDs as the actual test cases.
func ConnTestDirectOptions() []ConnTestTransport {
	options := make([]ConnTestTransport, 0, len(connTestDirect))
	add := func(id string) {
		if !slices.ContainsFunc(options, func(o ConnTestTransport) bool { return o.ID == id }) {
			options = append(options, ConnTestTransport{ID: id, Name: ctName(id)})
		}
	}
	for _, id := range connTestDirect {
		add(id)
	}
	for _, c := range append(ctExtraCases(), ctDaggerCases()...) {
		if c.kind == "direct" {
			add(c.tr)
		}
	}
	return options
}

// ConnTestSelection translates the operator's choices into engine options.
// Empty scope and measurement preserve the full test for existing callers.
func ConnTestSelection(scope, measurement string, direct []string, root bool) (ConnTestOptions, error) {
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
	default:
		return o, fmt.Errorf("choose ping only or ping and bandwidth")
	}
	if o.scope == "spoof" {
		o.LatencyOnly = true
	}
	if root && (o.scope == "all" || o.scope == "spoof") {
		o.SpoofSrc = ConnTestSpoofSource
	}
	if len(direct) == 0 {
		return o, nil
	}
	if !o.Direct {
		return o, fmt.Errorf("direct transports can only be selected when Direct is included")
	}
	options := ConnTestDirectOptions()
	if len(direct) > len(options) {
		return o, fmt.Errorf("too many direct transports")
	}
	for _, id := range direct {
		if !slices.ContainsFunc(options, func(o ConnTestTransport) bool { return o.ID == id }) {
			return o, fmt.Errorf("unknown direct transport %q", id)
		}
		if !slices.Contains(o.directTransports, id) {
			o.directTransports = append(o.directTransports, id)
		}
	}
	return o, nil
}

func (o ConnTestOptions) selected(kind, id string) bool {
	switch kind {
	case "reverse":
		return o.scope == "" || o.scope == "all" || o.scope == "reverse"
	case "direct":
		return (o.scope == "" || o.Direct) &&
			(len(o.directTransports) == 0 || slices.Contains(o.directTransports, id))
	default:
		return o.scope == "" || o.scope == "all" || o.scope == "spoof"
	}
}
