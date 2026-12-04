package pack

import (
	"fmt"
	"sort"
)

// CascadeDisableResult describes what was disabled by DisableModsCascade.
type CascadeDisableResult struct {
	Requested         []string
	CascadeDependents []string
	OrphanedLibs      []string
}

// DisableModsCascade disables modNames along with every enabled mod that transitively
// requires them. When alsoDisableOrphans is true, also disables library/graphics mods
// that became unreferenced orphans as a result.
func (m *Manager) DisableModsCascade(packID string, modNames []string, alsoDisableOrphans bool) (*CascadeDisableResult, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	treeBefore := BuildDepTreeFromManifest(mf)

	reqSet := make(map[string]bool, len(modNames))
	for _, n := range modNames {
		if _, ok := mf.Mods[n]; !ok {
			return nil, fmt.Errorf("mod %q is not installed in pack %q", n, mf.ID)
		}
		reqSet[n] = true
	}

	// BFS along reverse RequiredBy edges to find all enabled transitive dependents.
	toDisable := make(map[string]bool)
	queue := append([]string(nil), modNames...)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if toDisable[cur] {
			continue
		}
		toDisable[cur] = true
		for _, parent := range treeBefore.RequiredBy[cur] {
			if !toDisable[parent] {
				queue = append(queue, parent)
			}
		}
	}

	res := &CascadeDisableResult{}
	for name := range toDisable {
		entry := mf.Mods[name]
		if !entry.Enabled {
			continue
		}
		entry.Enabled = false
		mf.Mods[name] = entry
		if reqSet[name] {
			res.Requested = append(res.Requested, name)
		} else {
			res.CascadeDependents = append(res.CascadeDependents, name)
		}
	}

	if alsoDisableOrphans {
		beforeOrphans := make(map[string]bool, len(treeBefore.UnusedLibraries))
		for _, o := range treeBefore.UnusedLibraries {
			beforeOrphans[o] = true
		}
		// Iteratively disable newly orphaned libraries (handles libA -> libB chains).
		for round := 0; round < 5; round++ {
			treeAfter := BuildDepTreeFromManifest(mf)
			newlyDisabled := 0
			for _, lib := range treeAfter.UnusedLibraries {
				if beforeOrphans[lib] {
					continue
				}
				entry := mf.Mods[lib]
				if entry.Enabled && entry.Source != SourceBuiltin {
					entry.Enabled = false
					mf.Mods[lib] = entry
					res.OrphanedLibs = append(res.OrphanedLibs, lib)
					newlyDisabled++
				}
			}
			if newlyDisabled == 0 {
				break
			}
		}
	}

	sort.Strings(res.Requested)
	sort.Strings(res.CascadeDependents)
	sort.Strings(res.OrphanedLibs)

	if err := m.saveManifest(mf); err != nil {
		return res, err
	}
	return res, nil
}

// PruneOrphanMods disables (or removes when removeFiles is true) all suspected stray/unused
// library & graphics mods in packID that no other enabled mod depends on.
func (m *Manager) PruneOrphanMods(packID string, removeFiles, dryRun bool) ([]string, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	tree := BuildDepTreeFromManifest(mf)
	if len(tree.UnusedLibraries) == 0 {
		return nil, nil
	}
	orphans := append([]string(nil), tree.UnusedLibraries...)
	if dryRun {
		return orphans, nil
	}
	if removeFiles {
		for _, name := range orphans {
			if err := m.RemoveMod(mf.ID, name); err != nil {
				return orphans, err
			}
		}
		return orphans, nil
	}
	if _, err := m.SetModsEnabled(mf.ID, orphans, false); err != nil {
		return nil, err
	}
	return orphans, nil
}
