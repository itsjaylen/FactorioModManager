package factorio

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ModListEntry matches an entry in Factorio's mod-list.json.
type ModListEntry struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Version string `json:"version,omitempty"`
}

// ModList represents Factorio's mod-list.json file.
type ModList struct {
	Mods []ModListEntry `json:"mods"`
}

// ReadModList reads a Factorio mod-list.json file. Returns an empty ModList if the file does not exist.
func ReadModList(path string) (*ModList, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &ModList{}, nil
		}
		return nil, err
	}
	var ml ModList
	if err := json.Unmarshal(raw, &ml); err != nil {
		return nil, err
	}
	return &ml, nil
}

// WriteModList atomically writes a ModList to mod-list.json, placing built-in mods first
// followed by other mods in alphabetical order.
func WriteModList(path string, ml *ModList) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	sorted := ModList{Mods: make([]ModListEntry, len(ml.Mods))}
	copy(sorted.Mods, ml.Mods)

	builtinOrder := map[string]int{
		"base":           0,
		"elevated-rails": 1,
		"quality":        2,
		"recycler":       3,
		"space-age":      4,
	}
	sort.Slice(sorted.Mods, func(i, j int) bool {
		oi, okI := builtinOrder[sorted.Mods[i].Name]
		oj, okJ := builtinOrder[sorted.Mods[j].Name]
		if okI && okJ {
			return oi < oj
		}
		if okI != okJ {
			return okI
		}
		bi := IsBuiltinMod(sorted.Mods[i].Name)
		bj := IsBuiltinMod(sorted.Mods[j].Name)
		if bi != bj {
			return bi
		}
		return strings.ToLower(sorted.Mods[i].Name) < strings.ToLower(sorted.Mods[j].Name)
	})

	data, err := json.MarshalIndent(sorted, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// EnabledMap converts a ModList into a quick map[name]enabled lookup.
func (ml *ModList) EnabledMap() map[string]bool {
	out := make(map[string]bool, len(ml.Mods))
	for _, m := range ml.Mods {
		out[m.Name] = m.Enabled
	}
	return out
}
