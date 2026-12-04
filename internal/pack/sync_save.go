package pack

import (
	"context"
	"fmt"
	"sort"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
)

// SyncSaveOptions controls how SyncPackToSave synchronizes an existing modpack with a Factorio save .zip.
type SyncSaveOptions struct {
	ExactVersions   bool // Match exact mod versions from the save (default: true)
	DownloadMissing bool // Download missing portal mods not yet in the pack (default: true)
	PinMatched      bool // Pin synced mods to the save's exact versions (optional)
}

// SyncSaveResult summarizes the changes made when syncing a pack to a save file.
type SyncSaveResult struct {
	SaveModCount   int
	Enabled        []string
	Disabled       []string
	Installed      []string
	VersionChanged []string
	Unresolved     []string
	Warnings       []string
}

// SyncPackToSave updates an existing modpack so its enabled mods (and optionally exact versions)
// match a Factorio save .zip file. Auto-snapshots the pack first when retention auto-snapshot is enabled.
func (m *Manager) SyncPackToSave(
	ctx context.Context,
	packID, savePath string,
	opts SyncSaveOptions,
	onProgress func(modName string, downloaded, total int64),
) (*SyncSaveResult, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	saveMeta, err := factorio.ParseSaveMods(savePath)
	if err != nil {
		return nil, fmt.Errorf("read mods from save %s: %w", savePath, err)
	}
	saveMods := saveMeta.Mods
	if len(saveMods) == 0 {
		return nil, fmt.Errorf("no mods found in save %s", savePath)
	}

	// Auto-snapshot before mutating the pack so sync-save is always reversible!
	if m.Config.Retention.IsEnabled() && m.Config.Retention.IsAutoSnapshotOnUpdate() {
		_, _ = m.CreateSnapshot(mf.ID, "pre-sync-save")
	}

	res := &SyncSaveResult{SaveModCount: len(saveMods)}
	wantMap := make(map[string]string, len(saveMods))
	for _, sm := range saveMods {
		wantMap[sm.Name] = sm.Version
	}

	var toInstall []string
	pinnedVersions := make(map[string]string)

	// 1. Toggle existing mods in the pack & identify version mismatches.
	existingNames := make([]string, 0, len(mf.Mods))
	for name := range mf.Mods {
		existingNames = append(existingNames, name)
	}
	sort.Strings(existingNames)

	for _, name := range existingNames {
		entry := mf.Mods[name]
		wantVer, needed := wantMap[name]
		if !needed {
			if entry.Enabled && name != "base" {
				entry.Enabled = false
				mf.Mods[name] = entry
				res.Disabled = append(res.Disabled, name)
			}
			continue
		}
		if !entry.Enabled {
			entry.Enabled = true
			mf.Mods[name] = entry
			res.Enabled = append(res.Enabled, name)
		}
		if entry.Source != SourceBuiltin && opts.ExactVersions && wantVer != "" && entry.Version != wantVer {
			if entry.Source == SourceLocal {
				res.Warnings = append(res.Warnings, fmt.Sprintf("local mod %s is v%s (save used v%s)", name, entry.Version, wantVer))
			} else if opts.DownloadMissing {
				toInstall = append(toInstall, name)
				pinnedVersions[name] = wantVer
				res.VersionChanged = append(res.VersionChanged, fmt.Sprintf("%s (%s -> %s)", name, entry.Version, wantVer))
			} else {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s is v%s (save used v%s; pass download enabled to switch)", name, entry.Version, wantVer))
			}
		} else if opts.PinMatched && entry.Source != SourceBuiltin {
			entry.Pinned = true
			mf.Mods[name] = entry
		}
	}

	// 2. Identify mods present in the save that are missing from the pack.
	for _, sm := range saveMods {
		if _, exists := mf.Mods[sm.Name]; exists {
			continue
		}
		if factorio.IsBuiltinMod(sm.Name) {
			mf.Mods[sm.Name] = ModEntry{
				Name:    sm.Name,
				Title:   sm.Name,
				Version: sm.Version,
				Enabled: true,
				Source:  SourceBuiltin,
			}
			res.Enabled = append(res.Enabled, sm.Name)
			continue
		}
		if opts.DownloadMissing {
			toInstall = append(toInstall, sm.Name)
			if opts.ExactVersions && sm.Version != "" {
				pinnedVersions[sm.Name] = sm.Version
			}
		} else {
			res.Unresolved = append(res.Unresolved, fmt.Sprintf("%s %s (not installed; --no-download set)", sm.Name, sm.Version))
		}
	}

	if err := m.saveManifest(mf); err != nil {
		return res, err
	}

	// 3. Install/switch missing or mismatched portal mods from pool or Mod Portal.
	if len(toInstall) > 0 {
		sort.Strings(toInstall)
		instRes, err := m.InstallMods(ctx, mf.ID, toInstall, pinnedVersions, false, onProgress)
		if instRes != nil {
			res.Installed = append(res.Installed, instRes.Installed...)
			res.Unresolved = append(res.Unresolved, instRes.Unresolved...)
			res.Warnings = append(res.Warnings, instRes.Warnings...)
		}
		if err != nil {
			return res, err
		}
		if opts.PinMatched {
			if mf2, lerr := m.LoadManifest(mf.ID); lerr == nil {
				for _, name := range toInstall {
					if e, ok := mf2.Mods[name]; ok && e.Source != SourceBuiltin {
						e.Pinned = true
						mf2.Mods[name] = e
					}
				}
				_ = m.saveManifest(mf2)
			}
		}
	}

	return res, nil
}
