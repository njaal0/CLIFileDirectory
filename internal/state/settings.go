package state

import "path/filepath"

// Settings are preferences kept between runs.
type Settings struct {
	ShowHidden   bool   `json:"show_hidden"`
	Sort         string `json:"sort"`
	SortReversed bool   `json:"sort_reversed"`
	// SetupDeclined means not to offer to add the shell function.
	SetupDeclined bool `json:"setup_declined"`
}

func (s *Store) settingsPath() string {
	if s.path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.path), "settings.json")
}

func (s *Store) LoadSettings() (Settings, error) {
	return load[Settings](s.settingsPath(), "settings")
}

// UpdateSettings saves a change, leaving other settings as they are on disk.
func (s *Store) UpdateSettings(change func(*Settings)) error {
	_, err := update(s.settingsPath(), "settings", change)
	return err
}
