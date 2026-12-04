package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
)

// ModDiffEntry describes a single mod difference between two manifests/snapshots.
type ModDiffEntry struct {
	Name         string
	Kind         string // "added", "removed", "version", "state", "version+state", "pin"
	LeftVersion  string
	RightVersion string
	LeftEnabled  bool
	RightEnabled bool
	LeftPinned   bool
	RightPinned  bool
	LeftSource   ModSource
	RightSource  ModSource
}

// SettingDiffEntry describes a single mod-settings.dat difference.
type SettingDiffEntry struct {
	Scope      string
	Name       string
	Kind       string // "added", "removed", "changed"
	LeftValue  string
	RightValue string
	TypeName   string
}

// DiffReport holds all mod and mod-settings.dat differences between two packs or snapshots.
type DiffReport struct {
	LeftLabel    string
	RightLabel   string
	ModDiffs     []ModDiffEntry
	SettingDiffs []SettingDiffEntry
}

// IsEmpty reports whether there are zero mod or setting differences.
func (r *DiffReport) IsEmpty() bool {
	return len(r.ModDiffs) == 0 && len(r.SettingDiffs) == 0
}

// DiffPacks compares two modpacks (both mods and mod-settings.dat).
func (m *Manager) DiffPacks(leftPackID, rightPackID string) (*DiffReport, error) {
	leftMF, _, err := m.LoadAndReconcile(leftPackID)
	if err != nil {
		return nil, fmt.Errorf("load left pack %q: %w", leftPackID, err)
	}
	rightMF, _, err := m.LoadAndReconcile(rightPackID)
	if err != nil {
		return nil, fmt.Errorf("load right pack %q: %w", rightPackID, err)
	}

	leftMS, _, _ := m.LoadModSettings(leftMF.ID)
	rightMS, _, _ := m.LoadModSettings(rightMF.ID)

	return buildDiffReport(
		fmt.Sprintf("pack:%s", leftMF.ID),
		fmt.Sprintf("pack:%s", rightMF.ID),
		leftMF, rightMF, leftMS, rightMS,
	), nil
}

// DiffSnapshot compares snapID1 against either snapID2 (if non-empty) or the pack's current live state.
func (m *Manager) DiffSnapshot(packID, snapID1, snapID2 string) (*DiffReport, error) {
	id := SanitizeID(packID)
	snap1, err := m.LoadSnapshot(id, snapID1)
	if err != nil {
		return nil, fmt.Errorf("load snapshot %q: %w", snapID1, err)
	}
	leftMS := loadModSettingsFromPath(filepath.Join(m.SnapshotDir(id, snap1.ID), "mod-settings.dat"))
	leftLabel := fmt.Sprintf("snapshot:%s", snap1.ID)
	if snap1.Label != "" {
		leftLabel += " (" + snap1.Label + ")"
	}

	if strings.TrimSpace(snapID2) != "" {
		snap2, err := m.LoadSnapshot(id, snapID2)
		if err != nil {
			return nil, fmt.Errorf("load snapshot %q: %w", snapID2, err)
		}
		rightMS := loadModSettingsFromPath(filepath.Join(m.SnapshotDir(id, snap2.ID), "mod-settings.dat"))
		rightLabel := fmt.Sprintf("snapshot:%s", snap2.ID)
		if snap2.Label != "" {
			rightLabel += " (" + snap2.Label + ")"
		}
		return buildDiffReport(leftLabel, rightLabel, &snap1.Manifest, &snap2.Manifest, leftMS, rightMS), nil
	}

	curMF, _, err := m.LoadAndReconcile(id)
	if err != nil {
		return nil, err
	}
	rightMS, _, _ := m.LoadModSettings(id)
	return buildDiffReport(leftLabel, fmt.Sprintf("current:%s", curMF.ID), &snap1.Manifest, curMF, leftMS, rightMS), nil
}

func loadModSettingsFromPath(path string) *factorio.ModSettingsFile {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	ms, err := factorio.ReadModSettings(path)
	if err != nil {
		return nil
	}
	return ms
}

func buildDiffReport(leftLabel, rightLabel string, leftMF, rightMF *Manifest, leftMS, rightMS *factorio.ModSettingsFile) *DiffReport {
	rep := &DiffReport{
		LeftLabel:  leftLabel,
		RightLabel: rightLabel,
	}

	namesSet := make(map[string]bool)
	if leftMF != nil {
		for k := range leftMF.Mods {
			namesSet[k] = true
		}
	}
	if rightMF != nil {
		for k := range rightMF.Mods {
			namesSet[k] = true
		}
	}
	names := make([]string, 0, len(namesSet))
	for k := range namesSet {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		return strings.ToLower(names[i]) < strings.ToLower(names[j])
	})

	for _, name := range names {
		l, hasL := leftMF.Mods[name]
		r, hasR := rightMF.Mods[name]
		switch {
		case !hasL && hasR:
			rep.ModDiffs = append(rep.ModDiffs, ModDiffEntry{
				Name:         name,
				Kind:         "added",
				RightVersion: r.Version,
				RightEnabled: r.Enabled,
				RightPinned:  r.Pinned,
				RightSource:  r.Source,
			})
		case hasL && !hasR:
			rep.ModDiffs = append(rep.ModDiffs, ModDiffEntry{
				Name:        name,
				Kind:        "removed",
				LeftVersion: l.Version,
				LeftEnabled: l.Enabled,
				LeftPinned:  l.Pinned,
				LeftSource:  l.Source,
			})
		default:
			verChanged := l.Version != r.Version
			stateChanged := l.Enabled != r.Enabled
			pinChanged := l.Pinned != r.Pinned
			if !verChanged && !stateChanged && !pinChanged {
				continue
			}
			kind := "pin"
			if verChanged && stateChanged {
				kind = "version+state"
			} else if verChanged {
				kind = "version"
			} else if stateChanged {
				kind = "state"
			}
			rep.ModDiffs = append(rep.ModDiffs, ModDiffEntry{
				Name:         name,
				Kind:         kind,
				LeftVersion:  l.Version,
				RightVersion: r.Version,
				LeftEnabled:  l.Enabled,
				RightEnabled: r.Enabled,
				LeftPinned:   l.Pinned,
				RightPinned:  r.Pinned,
				LeftSource:   l.Source,
				RightSource:  r.Source,
			})
		}
	}

	// Compare decoded mod-settings.dat entries.
	type skey struct{ scope, name string }
	leftMap := make(map[skey]factorio.SettingEntry)
	rightMap := make(map[skey]factorio.SettingEntry)
	allSKeys := make(map[skey]bool)

	if leftMS != nil {
		for _, e := range leftMS.ListSettings("") {
			k := skey{e.Scope, e.Name}
			leftMap[k] = e
			allSKeys[k] = true
		}
	}
	if rightMS != nil {
		for _, e := range rightMS.ListSettings("") {
			k := skey{e.Scope, e.Name}
			rightMap[k] = e
			allSKeys[k] = true
		}
	}

	skeys := make([]skey, 0, len(allSKeys))
	for k := range allSKeys {
		skeys = append(skeys, k)
	}
	sort.Slice(skeys, func(i, j int) bool {
		if skeys[i].scope != skeys[j].scope {
			return skeys[i].scope < skeys[j].scope
		}
		return skeys[i].name < skeys[j].name
	})

	for _, k := range skeys {
		l, hasL := leftMap[k]
		r, hasR := rightMap[k]
		switch {
		case !hasL && hasR:
			rep.SettingDiffs = append(rep.SettingDiffs, SettingDiffEntry{
				Scope:      k.scope,
				Name:       k.name,
				Kind:       "added",
				RightValue: r.Value,
				TypeName:   r.TypeName,
			})
		case hasL && !hasR:
			rep.SettingDiffs = append(rep.SettingDiffs, SettingDiffEntry{
				Scope:     k.scope,
				Name:      k.name,
				Kind:      "removed",
				LeftValue: l.Value,
				TypeName:  l.TypeName,
			})
		case l.Value != r.Value || l.TypeName != r.TypeName:
			rep.SettingDiffs = append(rep.SettingDiffs, SettingDiffEntry{
				Scope:      k.scope,
				Name:       k.name,
				Kind:       "changed",
				LeftValue:  l.Value,
				RightValue: r.Value,
				TypeName:   r.TypeName,
			})
		}
	}

	return rep
}
