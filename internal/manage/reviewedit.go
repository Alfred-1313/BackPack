package manage

import (
	"os"

	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage/tunnelspec"
)

// ReviewTunnelSettings calculates the same native edit as Save, without
// writing the configuration or calling systemd.
func ReviewTunnelSettings(name string, edit TunnelEdit, direct DirectEdit) ([]tunnelspec.Change, error) {
	cfg, err := LoadTunnelConfig(name)
	if err != nil {
		return nil, err
	}
	if cfg.L3.Enabled() {
		raw, err := os.ReadFile(app.ConfigPath(name))
		if err != nil {
			return nil, err
		}
		next, err := editedDirectBody(name, string(raw), direct)
		if err != nil {
			return nil, err
		}
		return tunnelspec.Changes(raw, []byte(next))
	}
	before, err := LoadSpec(name)
	if err != nil {
		return nil, err
	}
	after, err := editedTunnelSpec(name, edit)
	if err != nil {
		return nil, err
	}
	return tunnelspec.Changes([]byte(before.Render()), []byte(after.Render()))
}
