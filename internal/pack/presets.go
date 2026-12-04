package pack

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ModPreset stores a lightweight named toggle set inside a pack's pack.json
// (zero mod file duplication — ideal for 400+ mod packs!).
type ModPreset struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	UpdatedAt   time.Time       `json:"updated_at"`
	Enabled     map[string]bool `json:"enabled"`
}

// SavePreset saves the pack's current enabled/disabled mod toggles as a named preset.
func (m *Manager) SavePreset(packID, presetName, desc string) (*ModPreset, error) {
	key := SanitizeID(presetName)
	if strings.TrimSpace(presetName) == "" {
		return nil, fmt.Errorf("preset name cannot be empty")
	}
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	if mf.Presets == nil {
		mf.Presets = make(map[string]ModPreset)
	}
	en := make(map[string]bool, len(mf.Mods))
	for name, entry := range mf.Mods {
		en[name] = entry.Enabled
	}
	preset := ModPreset{
		Name:        strings.TrimSpace(presetName),
		Description: strings.TrimSpace(desc),
		UpdatedAt:   time.Now().UTC(),
		Enabled:     en,
	}
	mf.Presets[key] = preset
	if err := m.saveManifest(mf); err != nil {
		return nil, err
	}
	return &preset, nil
}

// ListPresets returns all saved toggle presets in a modpack sorted alphabetically.
func (m *Manager) ListPresets(packID string) ([]ModPreset, error) {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return nil, err
	}
	out := make([]ModPreset, 0, len(mf.Presets))
	for _, p := range mf.Presets {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// ApplyPreset switches a pack's enabled/disabled mod toggles to match a saved preset
// and syncs mod-list.json instantaneously.
func (m *Manager) ApplyPreset(packID, presetName string) (enabledMods, disabledMods []string, err error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, nil, err
	}
	key := SanitizeID(presetName)
	preset, ok := mf.Presets[key]
	if !ok {
		return nil, nil, fmt.Errorf("preset %q not found in pack %q", presetName, mf.ID)
	}
	for name, entry := range mf.Mods {
		want, recorded := preset.Enabled[name]
		if !recorded {
			continue // leave newly added mods untouched
		}
		if entry.Enabled != want {
			entry.Enabled = want
			mf.Mods[name] = entry
			if want {
				enabledMods = append(enabledMods, name)
			} else {
				disabledMods = append(disabledMods, name)
			}
		}
	}
	sort.Strings(enabledMods)
	sort.Strings(disabledMods)
	if err := m.saveManifest(mf); err != nil {
		return enabledMods, disabledMods, err
	}
	return enabledMods, disabledMods, nil
}

// DeletePreset removes a saved toggle preset from a modpack.
func (m *Manager) DeletePreset(packID, presetName string) error {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return err
	}
	key := SanitizeID(presetName)
	if _, ok := mf.Presets[key]; !ok {
		return fmt.Errorf("preset %q not found in pack %q", presetName, mf.ID)
	}
	delete(mf.Presets, key)
	return m.saveManifest(mf)
}
