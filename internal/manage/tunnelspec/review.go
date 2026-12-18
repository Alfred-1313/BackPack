package tunnelspec

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Change is one setting, before and after. Credentials are never in it.
type Change struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// Changes lists the settings that differ between two config files. Comments
// and layout are not settings.
func Changes(before, after []byte) ([]Change, error) {
	flat := func(body []byte) (map[string]any, error) {
		var doc map[string]any
		if _, err := toml.Decode(string(body), &doc); err != nil {
			return nil, fmt.Errorf("config does not parse: %w", err)
		}
		out := map[string]any{}
		var walk func(string, map[string]any)
		walk = func(prefix string, table map[string]any) {
			for key, value := range table {
				if nested, ok := value.(map[string]any); ok {
					walk(prefix+key+".", nested)
				} else {
					out[prefix+key] = value
				}
			}
		}
		walk("", doc)
		return out, nil
	}
	old, err := flat(before)
	if err != nil {
		return nil, err
	}
	next, err := flat(after)
	if err != nil {
		return nil, err
	}
	var fields []string
	for field := range old {
		fields = append(fields, field)
	}
	for field := range next {
		if _, ok := old[field]; !ok {
			fields = append(fields, field)
		}
	}
	slices.Sort(fields)
	var changes []Change
	for _, field := range fields {
		a, had := old[field]
		b, has := next[field]
		if had && has && reflect.DeepEqual(a, b) {
			continue
		}
		changes = append(changes, Change{Field: field, Before: shown(field, a, had), After: shown(field, b, has)})
	}
	return changes, nil
}

// secretWords mark settings whose value is a credential.
var secretWords = []string{"token", "password", "secret", "key", "uuid", "psk", "proxy", "short_id", "credential", "authorization", "cookie", "auth", "cert", "email"}

func shown(field string, value any, present bool) string {
	if !present {
		return "(not set)"
	}
	name := strings.ToLower(field)
	table, _, _ := strings.Cut(name, ".")
	if table != "server" && table != "client" && table != "l3" {
		return "(hidden)"
	}
	for _, word := range secretWords {
		if strings.Contains(name, word) {
			return "(hidden)"
		}
	}
	return fmt.Sprint(value)
}
