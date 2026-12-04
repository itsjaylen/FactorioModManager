package pack

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/fsutil"
	"github.com/jaylen/factorio-modpackmanager/internal/pool"
)

// SnapshotsDir returns the directory storing snapshots for a modpack.
func (m *Manager) SnapshotsDir(packID string) string {
	return filepath.Join(m.PackDir(packID), "snapshots")
}

// SnapshotDir returns the directory for a specific snapshot ID.
func (m *Manager) SnapshotDir(packID, snapshotID string) string {
	return filepath.Join(m.SnapshotsDir(packID), snapshotID)
}

// LoadSnapshot reads a snapshot's metadata and manifest from disk.
func (m *Manager) LoadSnapshot(packID, snapshotID string) (*Snapshot, error) {
	id := SanitizeID(packID)
	raw, err := os.ReadFile(filepath.Join(m.SnapshotDir(id, snapshotID), "snapshot.json"))
	if err != nil {
		return nil, fmt.Errorf("snapshot %q not found in pack %q", snapshotID, id)
	}
	var snap Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("parse snapshot %q: %w", snapshotID, err)
	}
	return &snap, nil
}

// CreateSnapshot creates a deduplicated point-in-time snapshot of a modpack.
func (m *Manager) CreateSnapshot(packID, label string) (*Snapshot, error) {
	return m.CreateSnapshotWithProgress(packID, label, nil)
}

// CreateSnapshotWithProgress creates a deduplicated point-in-time snapshot of a modpack concurrently
// while streaming item-level progress to onProgress:
//   - All .zip mods are deduplicated in the shared Mod Cache Pool (O(1) stat if already pooled, 0 re-hashing!).
//   - mod-settings.dat and unpacked local mod folders are cloned using kernel CoW reflinks
//     (FICLONE on Linux Btrfs/XFS/bcachefs, APFS clonefile on macOS, falling back to regular copy).
func (m *Manager) CreateSnapshotWithProgress(packID, label string, onProgress ItemProgressFunc) (*Snapshot, error) {
	report := func(done, total int, item string) {
		if onProgress != nil {
			onProgress(done, total, item)
		}
	}

	report(0, 1, "scanning pack")
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	snapID := now.Format("20060102-150405.000")
	if slug := SanitizeID(label); label != "" && slug != "pack" {
		snapID = fmt.Sprintf("%s-%s", now.Format("20060102-150405"), slug)
	}
	snapDir := filepath.Join(m.SnapshotsDir(mf.ID), snapID)
	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		return nil, err
	}

	modsDir := m.PackModsDir(mf.ID)
	retainDays := m.Config.Retention.EffectiveDays()
	retainUntil := now.Add(time.Duration(retainDays) * 24 * time.Hour)

	// Collect non-builtin mod entries to process concurrently.
	var workMods []ModEntry
	totalMods, enabledMods := 0, 0
	for _, entry := range mf.Mods {
		if entry.Source == SourceBuiltin {
			continue
		}
		totalMods++
		if entry.Enabled {
			enabledMods++
		}
		if !entry.MissingFile && entry.FileName != "" {
			workMods = append(workMods, entry)
		}
	}

	totalSteps := len(workMods) + 2 // +1 for mod-settings.dat, +1 for writing snapshot.json
	var completed atomic.Int32
	var cowCount atomic.Int32
	var regCount atomic.Int32

	// 1. Snapshot mod-settings.dat via CoW reflink if present.
	hasSettings := false
	settingsSrc := m.ModSettingsPath(mf.ID)
	if _, err := os.Stat(settingsSrc); err == nil {
		report(int(completed.Load()), totalSteps, "mod-settings.dat")
		usedCoW, err := fsutil.CopyFileCoW(settingsSrc, filepath.Join(snapDir, "mod-settings.dat"))
		if err != nil {
			_ = os.RemoveAll(snapDir)
			return nil, fmt.Errorf("snapshot mod-settings.dat: %w", err)
		}
		hasSettings = true
		if usedCoW {
			cowCount.Add(1)
		} else {
			regCount.Add(1)
		}
	}
	completed.Add(1)
	report(int(completed.Load()), totalSteps, "mod-settings.dat")

	// 2. Concurrently ensure .zip mods are pooled (O(1) stat fast-path!) and CoW-clone unpacked dirs.
	var (
		mu              sync.Mutex
		firstErr        error
		retentionBatch  []pool.RetentionRecord
		updatedHashes   = make(map[string]string)
	)

	if len(workMods) > 0 {
		workers := m.Config.WorkerCount()
		if workers > len(workMods) {
			workers = len(workMods)
		}
		jobs := make(chan ModEntry, len(workMods))
		for _, entry := range workMods {
			jobs <- entry
		}
		close(jobs)

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for entry := range jobs {
					srcPath := filepath.Join(modsDir, entry.FileName)
					if entry.IsDir {
						c, r, cpErr := fsutil.CopyDirCoW(srcPath, filepath.Join(snapDir, "unpacked", entry.FileName))
						if cpErr != nil {
							mu.Lock()
							if firstErr == nil {
								firstErr = fmt.Errorf("snapshot unpacked mod %s: %w", entry.Name, cpErr)
							}
							mu.Unlock()
						} else {
							cowCount.Add(int32(c))
							regCount.Add(int32(r))
						}
					} else {
						// Fast O(1) check: skip SHA1 re-hashing if the archive is already in the pool!
						if _, ok := m.Pool.Lookup(entry.FileName, entry.Name, entry.Version, ""); !ok {
							if _, hash, _, putErr := m.Pool.PutFile(srcPath, entry.FileName, entry.SHA1); putErr == nil && entry.SHA1 == "" && hash != "" {
								mu.Lock()
								updatedHashes[entry.Name] = hash
								mu.Unlock()
							}
						}
						if m.Config.Retention.IsEnabled() {
							mu.Lock()
							retentionBatch = append(retentionBatch, pool.RetentionRecord{
								FileName:    filepath.Base(entry.FileName),
								ModName:     entry.Name,
								Version:     entry.Version,
								ReplacedBy:  "snapshot:" + snapID,
								ReplacedAt:  now,
								RetainUntil: retainUntil,
							})
							mu.Unlock()
						}
					}
					done := int(completed.Add(1))
					report(done, totalSteps, entry.Name)
				}
			}()
		}
		wg.Wait()
	}

	if firstErr != nil {
		_ = os.RemoveAll(snapDir)
		return nil, firstErr
	}

	for name, hash := range updatedHashes {
		e := mf.Mods[name]
		e.SHA1 = hash
		mf.Mods[name] = e
	}

	// Single atomic write to pool/retention.json for the whole snapshot!
	if len(retentionBatch) > 0 {
		_ = m.Pool.MarkRetainedBatch(retentionBatch)
	}

	// Deep copy manifest for snapshot.
	snapMF := *mf
	snapMF.Mods = make(map[string]ModEntry, len(mf.Mods))
	for k, v := range mf.Mods {
		snapMF.Mods[k] = v
	}

	snap := &Snapshot{
		ID:              snapID,
		PackID:          mf.ID,
		Label:           label,
		CreatedAt:       now,
		RetainUntil:     retainUntil,
		FactorioVersion: mf.FactorioVersion,
		ModCount:        totalMods,
		EnabledCount:    enabledMods,
		HasSettings:     hasSettings,
		CoWFiles:        int(cowCount.Load()),
		RegularFiles:    int(regCount.Load()),
		Manifest:        snapMF,
	}

	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		_ = os.RemoveAll(snapDir)
		return nil, err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(filepath.Join(snapDir, "snapshot.json"), raw, 0o644); err != nil {
		_ = os.RemoveAll(snapDir)
		return nil, err
	}

	m.trimSnapshots(mf.ID)
	report(totalSteps, totalSteps, "done")
	return snap, nil
}

// ListSnapshots returns all snapshots for a modpack sorted newest-first.
func (m *Manager) ListSnapshots(packID string) ([]Snapshot, error) {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(m.SnapshotsDir(mf.ID))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Snapshot
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(m.SnapshotsDir(mf.ID), e.Name(), "snapshot.json"))
		if err != nil {
			continue
		}
		var snap Snapshot
		if err := json.Unmarshal(raw, &snap); err == nil {
			out = append(out, snap)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// RestoreSnapshot restores a modpack's mods, versions, mod-list.json, and mod-settings.dat from a snapshot.
func (m *Manager) RestoreSnapshot(packID, snapshotID string) (*Manifest, []string, error) {
	return m.RestoreSnapshotWithProgress(packID, snapshotID, nil)
}

// RestoreSnapshotWithProgress concurrently restores a modpack from a snapshot while reporting live progress.
func (m *Manager) RestoreSnapshotWithProgress(packID, snapshotID string, onProgress ItemProgressFunc) (*Manifest, []string, error) {
	report := func(done, total int, item string) {
		if onProgress != nil {
			onProgress(done, total, item)
		}
	}

	mf, err := m.LoadManifest(packID)
	if err != nil {
		return nil, nil, err
	}
	snapDir := filepath.Join(m.SnapshotsDir(mf.ID), snapshotID)
	raw, err := os.ReadFile(filepath.Join(snapDir, "snapshot.json"))
	if err != nil {
		return nil, nil, fmt.Errorf("snapshot %q not found in pack %q", snapshotID, mf.ID)
	}
	var snap Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, nil, fmt.Errorf("parse snapshot %q: %w", snapshotID, err)
	}

	modsDir := m.PackModsDir(mf.ID)
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		return nil, nil, err
	}

	// Collect entries to restore.
	var workMods []ModEntry
	for _, entry := range snap.Manifest.Mods {
		if entry.Source != SourceBuiltin && entry.FileName != "" {
			workMods = append(workMods, entry)
		}
	}
	totalSteps := len(workMods) + 2
	var completed atomic.Int32
	report(0, totalSteps, "clearing current mods")

	if entries, err := os.ReadDir(modsDir); err == nil {
		for _, e := range entries {
			_ = os.RemoveAll(filepath.Join(modsDir, e.Name()))
		}
	}

	var warnings []string
	restoredMF := snap.Manifest
	restoredMF.ID = mf.ID
	if restoredMF.History == nil {
		restoredMF.History = mf.History
	}

	// Restore mod-settings.dat via CoW if present in snapshot.
	snapSettings := filepath.Join(snapDir, "mod-settings.dat")
	if _, err := os.Stat(snapSettings); err == nil {
		if _, err := fsutil.CopyFileCoW(snapSettings, filepath.Join(modsDir, "mod-settings.dat")); err != nil {
			warnings = append(warnings, fmt.Sprintf("restore mod-settings.dat: %v", err))
		}
	}
	completed.Add(1)
	report(int(completed.Load()), totalSteps, "mod-settings.dat")

	// Concurrently relink pooled .zip archives & CoW-clone unpacked dirs.
	var mu sync.Mutex
	if len(workMods) > 0 {
		workers := m.Config.WorkerCount()
		if workers > len(workMods) {
			workers = len(workMods)
		}
		jobs := make(chan ModEntry, len(workMods))
		for _, entry := range workMods {
			jobs <- entry
		}
		close(jobs)

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for entry := range jobs {
					dstPath := filepath.Join(modsDir, entry.FileName)
					if entry.IsDir {
						srcDir := filepath.Join(snapDir, "unpacked", entry.FileName)
						if _, _, cpErr := fsutil.CopyDirCoW(srcDir, dstPath); cpErr != nil {
							mu.Lock()
							entry.MissingFile = true
							restoredMF.Mods[entry.Name] = entry
							warnings = append(warnings, fmt.Sprintf("unpacked mod %s missing in snapshot: %v", entry.Name, cpErr))
							mu.Unlock()
						}
					} else {
						// O(1) fast lookup in pool first!
						pooledPath, hit := m.Pool.Lookup(entry.FileName, entry.Name, entry.Version, "")
						if !hit {
							mu.Lock()
							entry.MissingFile = true
							restoredMF.Mods[entry.Name] = entry
							warnings = append(warnings, fmt.Sprintf("zip %s (%s %s) no longer in pool", entry.FileName, entry.Name, entry.Version))
							mu.Unlock()
						} else if linkErr := pool.LinkTo(pooledPath, dstPath, m.Config.LinkMode); linkErr != nil {
							mu.Lock()
							warnings = append(warnings, fmt.Sprintf("link %s: %v", entry.FileName, linkErr))
							mu.Unlock()
						} else {
							mu.Lock()
							entry.MissingFile = false
							restoredMF.Mods[entry.Name] = entry
							mu.Unlock()
						}
					}
					done := int(completed.Add(1))
					report(done, totalSteps, entry.Name)
				}
			}()
		}
		wg.Wait()
	}

	if err := m.saveManifest(&restoredMF); err != nil {
		return nil, warnings, err
	}
	report(totalSteps, totalSteps, "done")
	return &restoredMF, warnings, nil
}

// DeleteSnapshot deletes a single snapshot directory from a pack.
func (m *Manager) DeleteSnapshot(packID, snapshotID string) error {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return err
	}
	snapDir := filepath.Join(m.SnapshotsDir(mf.ID), snapshotID)
	if _, err := os.Stat(filepath.Join(snapDir, "snapshot.json")); err != nil {
		return fmt.Errorf("snapshot %q not found in pack %q", snapshotID, mf.ID)
	}
	return os.RemoveAll(snapDir)
}

func (m *Manager) trimSnapshots(packID string) {
	maxSnaps := m.Config.Retention.EffectiveMaxSnapshots()
	snaps, err := m.ListSnapshots(packID)
	if err != nil || len(snaps) <= maxSnaps {
		return
	}
	for _, old := range snaps[maxSnaps:] {
		_ = os.RemoveAll(filepath.Join(m.SnapshotsDir(packID), old.ID))
	}
}

// recordModHistory records a superseded mod version in manifest history and marks its zip retained in the pool.
func (m *Manager) recordModHistory(mf *Manifest, prev ModEntry, newVersion string) {
	if !m.Config.Retention.IsEnabled() {
		return
	}
	if prev.Source == SourceBuiltin || prev.IsDir || prev.FileName == "" || prev.Version == "" || prev.Version == newVersion {
		return
	}
	if mf.History == nil {
		mf.History = make(map[string][]ModHistoryEntry)
	}
	now := time.Now().UTC()
	entry := ModHistoryEntry{
		Version:    prev.Version,
		FileName:   prev.FileName,
		SHA1:       prev.SHA1,
		Source:     prev.Source,
		ReplacedAt: now,
		ReplacedBy: newVersion,
	}

	// Prepend newest history entry, deduplicating identical version.
	hist := []ModHistoryEntry{entry}
	for _, old := range mf.History[prev.Name] {
		if old.Version != prev.Version {
			hist = append(hist, old)
		}
	}
	maxKeep := m.Config.Retention.EffectiveMaxVersions()
	if len(hist) > maxKeep {
		hist = hist[:maxKeep]
	}
	mf.History[prev.Name] = hist

	_ = m.Pool.MarkRetained(prev.FileName, prev.Name, prev.Version, newVersion, m.Config.Retention.EffectiveDays())
}

// ModRollbackCandidates returns all available previous versions of modName still in the Mod Cache Pool.
func (m *Manager) ModRollbackCandidates(packID, modName string) ([]RollbackCandidate, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	currentVer := ""
	if cur, ok := mf.Mods[modName]; ok {
		currentVer = cur.Version
	}
	retained := m.Pool.RetainedRecords()
	seen := make(map[string]bool)
	var out []RollbackCandidate

	// 1. Check recorded pack history first (ordered most-recently-replaced first!).
	for _, h := range mf.History[modName] {
		if h.Version == currentVer || seen[h.Version] {
			continue
		}
		pooledPath, hit := m.Pool.Lookup(h.FileName, modName, h.Version, "")
		if !hit {
			continue
		}
		seen[h.Version] = true
		var retainUntil time.Time
		if rec, ok := retained[filepath.Base(pooledPath)]; ok {
			retainUntil = rec.RetainUntil
		}
		out = append(out, RollbackCandidate{
			ModName:     modName,
			Version:     h.Version,
			FileName:    filepath.Base(pooledPath),
			PooledPath:  pooledPath,
			ReplacedAt:  h.ReplacedAt,
			RetainUntil: retainUntil,
			FromHistory: true,
		})
	}

	// 2. Also discover any other older versions of this mod sitting in the Mod Cache Pool.
	if poolVers, err := m.Pool.FindVersionsForMod(modName); err == nil {
		for _, pv := range poolVers {
			if pv.Version == currentVer || seen[pv.Version] {
				continue
			}
			seen[pv.Version] = true
			var retainUntil time.Time
			if rec, ok := retained[pv.FileName]; ok {
				retainUntil = rec.RetainUntil
			}
			out = append(out, RollbackCandidate{
				ModName:     modName,
				Version:     pv.Version,
				FileName:    pv.FileName,
				PooledPath:  pv.Path,
				RetainUntil: retainUntil,
				FromHistory: false,
			})
		}
	}

	return out, nil
}

// RollbackMod rolls a mod back to targetVersion (or the most recent previous version if targetVersion == "")
// directly from the Mod Cache Pool without needing any network download!
func (m *Manager) RollbackMod(packID, modName, targetVersion string) (fromVersion, toVersion string, err error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return "", "", err
	}
	cur, exists := mf.Mods[modName]
	if !exists {
		return "", "", fmt.Errorf("mod %q is not in pack %q", modName, mf.ID)
	}
	if cur.Source == SourceBuiltin {
		return "", "", fmt.Errorf("cannot roll back built-in mod %q", modName)
	}

	candidates, err := m.ModRollbackCandidates(mf.ID, modName)
	if err != nil {
		return "", "", err
	}
	if len(candidates) == 0 {
		return "", "", fmt.Errorf("no retained previous versions of %q found in Mod Cache Pool", modName)
	}

	var chosen *RollbackCandidate
	if strings.TrimSpace(targetVersion) == "" {
		chosen = &candidates[0]
	} else {
		for i := range candidates {
			if candidates[i].Version == targetVersion {
				chosen = &candidates[i]
				break
			}
		}
		if chosen == nil {
			var avail []string
			for _, c := range candidates {
				avail = append(avail, c.Version)
			}
			return "", "", fmt.Errorf("version %q not in pool for %q (available: %s)", targetVersion, modName, strings.Join(avail, ", "))
		}
	}

	// Record current version in history too so the user can even roll forward again!
	m.recordModHistory(mf, cur, chosen.Version)

	modsDir := m.PackModsDir(mf.ID)
	if cur.FileName != "" && cur.FileName != chosen.FileName {
		_ = os.RemoveAll(filepath.Join(modsDir, cur.FileName))
	}
	dstPath := filepath.Join(modsDir, chosen.FileName)
	if err := pool.LinkTo(chosen.PooledPath, dstPath, m.Config.LinkMode); err != nil {
		return "", "", fmt.Errorf("link rolled-back version: %w", err)
	}

	updated := cur
	updated.Version = chosen.Version
	updated.FileName = chosen.FileName
	updated.IsDir = false
	updated.MissingFile = false
	if info, err := factorio.ReadModInfo(dstPath); err == nil {
		updated.Title = info.Title
		updated.Author = info.Author
		updated.Version = info.Version
		updated.FactorioVersion = info.FactorioVersion
		updated.Dependencies = []string(info.Dependencies)
	}
	mf.Mods[modName] = updated

	if err := m.saveManifest(mf); err != nil {
		return "", "", err
	}
	return cur.Version, updated.Version, nil
}
