package pack

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// BisectState persists an active `git bisect`-style mod crash search inside <packDir>/bisect.json.
type BisectState struct {
	PackID          string    `json:"pack_id"`
	SnapshotID      string    `json:"snapshot_id,omitempty"`
	StartedAt       time.Time `json:"started_at"`
	Step            int       `json:"step"`
	OriginalEnabled []string  `json:"original_enabled"`
	KeepMods        []string  `json:"keep_mods,omitempty"`
	Suspects        []string  `json:"suspects"`
	CurrentTesting  []string  `json:"current_testing"` // The half currently enabled for testing
	FoundCulprit    string    `json:"found_culprit,omitempty"`
}

// EstimatedStepsRemaining returns ceil(log2(len(Suspects))).
func (b *BisectState) EstimatedStepsRemaining() int {
	if b == nil || len(b.Suspects) <= 1 {
		return 0
	}
	return int(math.Ceil(math.Log2(float64(len(b.Suspects)))))
}

func (m *Manager) bisectPath(packID string) string {
	return filepath.Join(m.PackDir(packID), "bisect.json")
}

// BisectStatus loads the active bisect session for a pack (returns nil, nil if none active).
func (m *Manager) BisectStatus(packID string) (*BisectState, error) {
	raw, err := os.ReadFile(m.bisectPath(packID))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var st BisectState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (m *Manager) saveBisectState(st *BisectState) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := m.bisectPath(st.PackID) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, m.bisectPath(st.PackID))
}

// BisectStart begins a binary search across enabled non-builtin mods in packID.
// Automatically creates a `pre-bisect` CoW snapshot first, then enables the first half
// of suspect mods (plus their required transitive dependencies) for testing.
func (m *Manager) BisectStart(packID string, keepMods []string) (*BisectState, error) {
	if existing, _ := m.BisectStatus(packID); existing != nil {
		return nil, fmt.Errorf("bisect already in progress for pack %q (step %d, %d suspects left) — run `fmm pack bisect reset %s` first",
			existing.PackID, existing.Step, len(existing.Suspects), existing.PackID)
	}
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}

	keepSet := make(map[string]bool, len(keepMods))
	for _, k := range keepMods {
		k = strings.TrimSpace(k)
		if k != "" {
			keepSet[k] = true
		}
	}

	var origEnabled, suspects []string
	for name, entry := range mf.Mods {
		if !entry.Enabled || entry.Source == SourceBuiltin {
			continue
		}
		origEnabled = append(origEnabled, name)
		if !keepSet[name] {
			suspects = append(suspects, name)
		}
	}
	sort.Strings(origEnabled)
	sort.Strings(suspects)

	if len(suspects) < 2 {
		return nil, fmt.Errorf("need at least 2 enabled non-builtin suspect mods to bisect (found %d)", len(suspects))
	}

	// Auto-snapshot so resetting is always 100% lossless!
	snapID := ""
	if snap, serr := m.CreateSnapshot(mf.ID, "pre-bisect"); serr == nil && snap != nil {
		snapID = snap.ID
	}

	st := &BisectState{
		PackID:          mf.ID,
		SnapshotID:      snapID,
		StartedAt:       time.Now().UTC(),
		Step:            1,
		OriginalEnabled: origEnabled,
		KeepMods:        keepMods,
		Suspects:        suspects,
	}

	if err := m.applyBisectHalf(mf, st); err != nil {
		return nil, err
	}
	if err := m.saveBisectState(st); err != nil {
		return nil, err
	}
	return st, nil
}

// BisectStep advances the bisect session after testing Factorio ("good" = no crash, "bad" = crashed).
func (m *Manager) BisectStep(packID, verdict string) (*BisectState, error) {
	st, err := m.BisectStatus(packID)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, fmt.Errorf("no active bisect session for pack %q (start one with `fmm pack bisect start %s`)", packID, packID)
	}
	mf, _, err := m.LoadAndReconcile(st.PackID)
	if err != nil {
		return nil, err
	}

	testingSet := make(map[string]bool, len(st.CurrentTesting))
	for _, n := range st.CurrentTesting {
		testingSet[n] = true
	}

	switch strings.ToLower(strings.TrimSpace(verdict)) {
	case "bad":
		// Crash happened with CurrentTesting enabled -> culprit is in CurrentTesting.
		st.Suspects = append([]string(nil), st.CurrentTesting...)
	case "good":
		// Factorio loaded cleanly with CurrentTesting enabled -> culprit is in the OTHER half.
		var other []string
		for _, s := range st.Suspects {
			if !testingSet[s] {
				other = append(other, s)
			}
		}
		st.Suspects = other
	default:
		return nil, fmt.Errorf("invalid bisect verdict %q (expected 'good' or 'bad')", verdict)
	}

	st.Step++
	if len(st.Suspects) == 0 {
		return st, fmt.Errorf("no suspects remaining — the crash may require a combination of two mods or be in a kept/built-in mod")
	}
	if len(st.Suspects) == 1 {
		st.FoundCulprit = st.Suspects[0]
		st.CurrentTesting = append([]string(nil), st.Suspects...)
		if err := m.saveBisectState(st); err != nil {
			return nil, err
		}
		return st, nil
	}

	if err := m.applyBisectHalf(mf, st); err != nil {
		return nil, err
	}
	if err := m.saveBisectState(st); err != nil {
		return nil, err
	}
	return st, nil
}

// BisectReset restores the pack's original enabled mods and clears bisect.json.
func (m *Manager) BisectReset(packID string) (*Manifest, error) {
	st, err := m.BisectStatus(packID)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, fmt.Errorf("no active bisect session for pack %q", packID)
	}
	mf, _, err := m.LoadAndReconcile(st.PackID)
	if err != nil {
		return nil, err
	}
	origSet := make(map[string]bool, len(st.OriginalEnabled))
	for _, n := range st.OriginalEnabled {
		origSet[n] = true
	}
	for name, entry := range mf.Mods {
		if entry.Source == SourceBuiltin {
			continue
		}
		entry.Enabled = origSet[name]
		mf.Mods[name] = entry
	}
	if err := m.saveManifest(mf); err != nil {
		return nil, err
	}
	_ = os.Remove(m.bisectPath(st.PackID))
	return mf, nil
}

// applyBisectHalf enables the first half of st.Suspects (plus KeepMods and their transitive
// required dependencies so Factorio doesn't fail on missing-dependency errors) and disables the rest.
func (m *Manager) applyBisectHalf(mf *Manifest, st *BisectState) error {
	mid := len(st.Suspects) / 2
	if mid < 1 {
		mid = 1
	}
	st.CurrentTesting = append([]string(nil), st.Suspects[:mid]...)

	// Build a temporary all-enabled dep map from mf.Mods so we can pull in required deps cleanly.
	allMF := *mf
	allMF.Mods = make(map[string]ModEntry, len(mf.Mods))
	for k, v := range mf.Mods {
		v.Enabled = true
		allMF.Mods[k] = v
	}
	depTree := BuildDepTreeFromManifest(&allMF)

	enableSet := make(map[string]bool)
	var addWithDeps func(name string)
	addWithDeps = func(name string) {
		if enableSet[name] {
			return
		}
		entry, ok := mf.Mods[name]
		if !ok {
			return
		}
		enableSet[name] = true
		if entry.Source == SourceBuiltin {
			return
		}
		for _, dep := range depTree.NonBuiltinDeps(name, false) {
			addWithDeps(dep.Target)
		}
	}

	for _, n := range st.CurrentTesting {
		addWithDeps(n)
	}
	for _, n := range st.KeepMods {
		addWithDeps(n)
	}

	for name, entry := range mf.Mods {
		if entry.Source == SourceBuiltin {
			continue
		}
		entry.Enabled = enableSet[name]
		mf.Mods[name] = entry
	}
	return m.saveManifest(mf)
}
