package config

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// KeybindsConfig lets users customize every TUI keybinding in ~/.config/fmm/config.json
// (or declaratively via NixOS Home Manager's programs.fmm.keybinds).
// Each field accepts one or more Bubble Tea key strings (e.g. ["q", "ctrl+c"], [" ", "enter"]).
type KeybindsConfig struct {
	// Global
	Quit         []string `json:"quit,omitempty"`
	Help         []string `json:"help,omitempty"`
	SwitchPane   []string `json:"switch_pane,omitempty"`
	TabPrev      []string `json:"tab_prev,omitempty"`
	TabNext      []string `json:"tab_next,omitempty"`
	TabInstalled []string `json:"tab_installed,omitempty"`
	TabPortal    []string `json:"tab_portal,omitempty"`
	TabHealth    []string `json:"tab_health,omitempty"`
	TabSettings  []string `json:"tab_settings,omitempty"`
	TabDeps      []string `json:"tab_deps,omitempty"`

	// Navigation & Filter
	Up     []string `json:"up,omitempty"`
	Down   []string `json:"down,omitempty"`
	Left   []string `json:"left,omitempty"`
	Right  []string `json:"right,omitempty"`
	Filter []string `json:"filter,omitempty"`

	// Packs pane
	NewPack      []string `json:"new_pack,omitempty"`
	ClonePack    []string `json:"clone_pack,omitempty"`
	Import       []string `json:"import,omitempty"`
	Export       []string `json:"export,omitempty"`
	ActivatePack []string `json:"activate_pack,omitempty"`
	LaunchPack   []string `json:"launch_pack,omitempty"`
	DeletePack   []string `json:"delete_pack,omitempty"`
	SnapshotPack []string `json:"snapshot_pack,omitempty"`
	PoolManager  []string `json:"pool_manager,omitempty"`
	Refresh      []string `json:"refresh,omitempty"`

	// Installed Mods tab
	ToggleMod   []string `json:"toggle_mod,omitempty"`
	AddLocal    []string `json:"add_local,omitempty"`
	UpdateMods  []string `json:"update_mods,omitempty"`
	FixDeps     []string `json:"fix_deps,omitempty"`
	PinMod      []string `json:"pin_mod,omitempty"`
	WhyMod      []string `json:"why_mod,omitempty"`
	RollbackMod []string `json:"rollback_mod,omitempty"`
	RemoveMod   []string `json:"remove_mod,omitempty"`

	// Portal Browser tab
	InstallMod []string `json:"install_mod,omitempty"`
	SyncPortal []string `json:"sync_portal,omitempty"`
	CycleSort  []string `json:"cycle_sort,omitempty"`

	// Settings tab
	EditSetting  []string `json:"edit_setting,omitempty"`
	CycleScope   []string `json:"cycle_scope,omitempty"`
	ResetSetting []string `json:"reset_setting,omitempty"`
}

// DefaultKeybinds returns the complete default TUI keybinding map.
func DefaultKeybinds() KeybindsConfig {
	return KeybindsConfig{
		Quit:         []string{"q", "ctrl+c"},
		Help:         []string{"?"},
		SwitchPane:   []string{"tab"},
		TabPrev:      []string{"["},
		TabNext:      []string{"]"},
		TabInstalled: []string{"1"},
		TabPortal:    []string{"2"},
		TabHealth:    []string{"3"},
		TabSettings:  []string{"4"},
		TabDeps:      []string{"5"},

		Up:     []string{"k", "up"},
		Down:   []string{"j", "down"},
		Left:   []string{"h", "left"},
		Right:  []string{"l", "right"},
		Filter: []string{"/"},

		NewPack:      []string{"n"},
		ClonePack:    []string{"c"},
		Import:       []string{"i"},
		Export:       []string{"e"},
		ActivatePack: []string{"a"},
		LaunchPack:   []string{"L"},
		DeletePack:   []string{"d", "x"},
		SnapshotPack: []string{"s"},
		PoolManager:  []string{"P"},
		Refresh:      []string{"r"},

		ToggleMod:   []string{" ", "enter"},
		AddLocal:    []string{"a"},
		UpdateMods:  []string{"u"},
		FixDeps:     []string{"f"},
		PinMod:      []string{"p"},
		WhyMod:      []string{"w"},
		RollbackMod: []string{"b"},
		RemoveMod:   []string{"d", "x"},

		InstallMod: []string{"enter", "i"},
		SyncPortal: []string{"S"},
		CycleSort:  []string{"s"},

		EditSetting:  []string{" ", "enter"},
		CycleScope:   []string{"s"},
		ResetSetting: []string{"d", "x"},
	}
}

// MergeDefaults fills any unset keybind fields from DefaultKeybinds().
func (k *KeybindsConfig) MergeDefaults() {
	def := DefaultKeybinds()
	fill := func(dst *[]string, fallback []string) {
		if len(*dst) == 0 {
			*dst = append([]string(nil), fallback...)
		}
	}
	fill(&k.Quit, def.Quit)
	fill(&k.Help, def.Help)
	fill(&k.SwitchPane, def.SwitchPane)
	fill(&k.TabPrev, def.TabPrev)
	fill(&k.TabNext, def.TabNext)
	fill(&k.TabInstalled, def.TabInstalled)
	fill(&k.TabPortal, def.TabPortal)
	fill(&k.TabHealth, def.TabHealth)
	fill(&k.TabSettings, def.TabSettings)
	fill(&k.TabDeps, def.TabDeps)

	fill(&k.Up, def.Up)
	fill(&k.Down, def.Down)
	fill(&k.Left, def.Left)
	fill(&k.Right, def.Right)
	fill(&k.Filter, def.Filter)

	fill(&k.NewPack, def.NewPack)
	fill(&k.ClonePack, def.ClonePack)
	fill(&k.Import, def.Import)
	fill(&k.Export, def.Export)
	fill(&k.ActivatePack, def.ActivatePack)
	fill(&k.LaunchPack, def.LaunchPack)
	fill(&k.DeletePack, def.DeletePack)
	fill(&k.SnapshotPack, def.SnapshotPack)
	fill(&k.PoolManager, def.PoolManager)
	fill(&k.Refresh, def.Refresh)

	fill(&k.ToggleMod, def.ToggleMod)
	fill(&k.AddLocal, def.AddLocal)
	fill(&k.UpdateMods, def.UpdateMods)
	fill(&k.FixDeps, def.FixDeps)
	fill(&k.PinMod, def.PinMod)
	fill(&k.WhyMod, def.WhyMod)
	fill(&k.RollbackMod, def.RollbackMod)
	fill(&k.RemoveMod, def.RemoveMod)

	fill(&k.InstallMod, def.InstallMod)
	fill(&k.SyncPortal, def.SyncPortal)
	fill(&k.CycleSort, def.CycleSort)

	fill(&k.EditSetting, def.EditSetting)
	fill(&k.CycleScope, def.CycleScope)
	fill(&k.ResetSetting, def.ResetSetting)
}

// MatchesKey reports whether pressed matches any configured key in bindings.
// Accepts "space" as an alias for " ".
func MatchesKey(pressed string, bindings []string) bool {
	for _, b := range bindings {
		if b == pressed {
			return true
		}
		if strings.EqualFold(b, "space") && pressed == " " {
			return true
		}
	}
	return false
}

// PrimaryKey returns a compact human-readable label for the first binding (for help hints).
func PrimaryKey(bindings []string) string {
	if len(bindings) == 0 {
		return "-"
	}
	if bindings[0] == " " {
		return "Space"
	}
	return bindings[0]
}

// FormatKeys returns a display string like "Space/enter" for a binding list.
func FormatKeys(bindings []string) string {
	parts := make([]string, 0, len(bindings))
	for _, b := range bindings {
		if b == " " {
			parts = append(parts, "Space")
		} else {
			parts = append(parts, b)
		}
	}
	return strings.Join(parts, "/")
}

func (k *KeybindsConfig) fieldMap() map[string]*[]string {
	return map[string]*[]string{
		"quit":          &k.Quit,
		"help":          &k.Help,
		"switch_pane":   &k.SwitchPane,
		"tab_prev":      &k.TabPrev,
		"tab_next":      &k.TabNext,
		"tab_installed": &k.TabInstalled,
		"tab_portal":    &k.TabPortal,
		"tab_health":    &k.TabHealth,
		"tab_settings":  &k.TabSettings,
		"tab_deps":      &k.TabDeps,
		"up":            &k.Up,
		"down":          &k.Down,
		"left":          &k.Left,
		"right":         &k.Right,
		"filter":        &k.Filter,
		"new_pack":      &k.NewPack,
		"clone_pack":    &k.ClonePack,
		"import":        &k.Import,
		"export":        &k.Export,
		"activate_pack": &k.ActivatePack,
		"launch_pack":   &k.LaunchPack,
		"delete_pack":   &k.DeletePack,
		"snapshot_pack": &k.SnapshotPack,
		"pool_manager":  &k.PoolManager,
		"refresh":       &k.Refresh,
		"toggle_mod":    &k.ToggleMod,
		"add_local":     &k.AddLocal,
		"update_mods":   &k.UpdateMods,
		"fix_deps":      &k.FixDeps,
		"pin_mod":       &k.PinMod,
		"why_mod":       &k.WhyMod,
		"rollback_mod":  &k.RollbackMod,
		"remove_mod":    &k.RemoveMod,
		"install_mod":   &k.InstallMod,
		"sync_portal":   &k.SyncPortal,
		"cycle_sort":    &k.CycleSort,
		"edit_setting":  &k.EditSetting,
		"cycle_scope":   &k.CycleScope,
		"reset_setting": &k.ResetSetting,
	}
}

// SetByName updates a keybind action by name (e.g. "launch_pack" -> ["P", "ctrl+l"]).
func (k *KeybindsConfig) SetByName(action string, keys []string) error {
	m := k.fieldMap()
	ptr, ok := m[strings.ToLower(strings.TrimSpace(action))]
	if !ok {
		valid := k.ActionNames()
		return fmt.Errorf("unknown keybind action %q (valid: %s)", action, strings.Join(valid, ", "))
	}
	if len(keys) == 0 {
		return fmt.Errorf("at least one key must be provided")
	}
	cleaned := make([]string, 0, len(keys))
	for _, key := range keys {
		if strings.EqualFold(key, "space") {
			cleaned = append(cleaned, " ")
		} else {
			cleaned = append(cleaned, key)
		}
	}
	*ptr = cleaned
	return nil
}

// All returns a sorted slice of (action, keys) pairs.
func (k *KeybindsConfig) All() [][2]string {
	m := k.fieldMap()
	names := k.ActionNames()
	out := make([][2]string, 0, len(names))
	for _, name := range names {
		out = append(out, [2]string{name, FormatKeys(*m[name])})
	}
	return out
}

// ActionNames returns all configurable keybind action names sorted alphabetically.
func (k *KeybindsConfig) ActionNames() []string {
	m := k.fieldMap()
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return slices.Clip(names)
}
