package pack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/fsutil"
	"github.com/jaylen/factorio-modpackmanager/internal/pool"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
	"github.com/jaylen/factorio-modpackmanager/internal/resolver"
)

type runningProc struct {
	info RunningInstance
	cmd  *exec.Cmd
}

// Manager manages Prism-style isolated Factorio modpacks, a deduplicated Mod Cache Pool, and Factorio integration.
type Manager struct {
	Config *config.Config
	Portal *portal.Service
	Pool   *pool.Pool

	runMu      sync.RWMutex
	running    map[string]*runningProc
	onRunEvent func(packID string, running bool, pid int, exitErr error)
}

// NewManager creates a new modpack manager backed by a shared Mod Cache Pool.
func NewManager(cfg *config.Config, portalSvc *portal.Service) *Manager {
	// Dynamically register every official built-in mod found in Factorio's data/ folder
	// (e.g., base, elevated-rails, quality, recycler, space-age, or any future DLCs).
	if builtins := config.DetectBuiltinMods(cfg.FactorioBinary); len(builtins) > 0 {
		names := make([]string, 0, len(builtins))
		for _, b := range builtins {
			names = append(names, b.Name)
		}
		factorio.RegisterBuiltinMods(names...)
	}
	return &Manager{
		Config:  cfg,
		Portal:  portalSvc,
		Pool:    pool.New(cfg.PoolDir(), cfg.DownloadsDir()),
		running: make(map[string]*runningProc),
	}
}

// SetRunEventHandler registers a callback invoked whenever an FMM-launched Factorio process starts or exits.
func (m *Manager) SetRunEventHandler(fn func(packID string, running bool, pid int, exitErr error)) {
	m.runMu.Lock()
	m.onRunEvent = fn
	m.runMu.Unlock()
}

// RunningInstances returns a snapshot of all currently running FMM-launched Factorio instances.
func (m *Manager) RunningInstances() map[string]RunningInstance {
	m.runMu.RLock()
	defer m.runMu.RUnlock()
	out := make(map[string]RunningInstance, len(m.running))
	for id, rp := range m.running {
		out[id] = rp.info
	}
	return out
}

// IsPackRunning checks if packID has an active Factorio process tracked by FMM.
func (m *Manager) IsPackRunning(packID string) (RunningInstance, bool) {
	id := SanitizeID(packID)
	m.runMu.RLock()
	defer m.runMu.RUnlock()
	if rp, ok := m.running[id]; ok {
		return rp.info, true
	}
	return RunningInstance{}, false
}

// KillPack terminates a running FMM-launched Factorio instance for packID.
func (m *Manager) KillPack(packID string) error {
	id := SanitizeID(packID)
	m.runMu.RLock()
	rp, ok := m.running[id]
	m.runMu.RUnlock()
	if !ok || rp == nil || rp.cmd == nil || rp.cmd.Process == nil {
		return fmt.Errorf("modpack %q is not currently running under FMM", id)
	}
	return terminateProcess(rp.cmd)
}

var nonIDChars = regexp.MustCompile(`[^a-z0-9_-]+`)

// SanitizeID turns a human-friendly pack name into a safe directory identifier.
func SanitizeID(name string) string {
	id := strings.ToLower(strings.TrimSpace(name))
	id = strings.ReplaceAll(id, " ", "-")
	id = nonIDChars.ReplaceAllString(id, "-")
	id = strings.Trim(id, "-_")
	if id == "" {
		id = "pack"
	}
	return id
}

// PackDir returns the root directory for a modpack.
func (m *Manager) PackDir(packID string) string {
	return filepath.Join(m.Config.PacksDir(), SanitizeID(packID))
}

// PackModsDir returns the Factorio-compatible mods directory inside a modpack.
func (m *Manager) PackModsDir(packID string) string {
	return filepath.Join(m.PackDir(packID), "mods")
}

func (m *Manager) manifestPath(packID string) string {
	return filepath.Join(m.PackDir(packID), "pack.json")
}

// CreatePack creates a new isolated modpack folder with initial built-in mods and mod-list.json.
func (m *Manager) CreatePack(name, factorioVersion, description string, enableSpaceAge bool) (*Manifest, error) {
	if err := m.Config.EnsureDirs(); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("pack name cannot be empty")
	}
	id := SanitizeID(name)
	dir := m.PackDir(id)
	if _, err := os.Stat(filepath.Join(dir, "pack.json")); err == nil {
		return nil, fmt.Errorf("modpack %q already exists", id)
	}

	if factorioVersion == "" {
		factorioVersion = m.Config.FactorioVersion
	}
	if v, err := factorio.ParseVersion(factorioVersion); err == nil {
		factorioVersion = v.MajorMinor()
	}
	if err := os.MkdirAll(m.PackModsDir(id), 0o755); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	initialMods := map[string]ModEntry{
		"base": {
			Name:    "base",
			Title:   "Base Mod",
			Version: factorioVersion,
			Enabled: true,
			Source:  SourceBuiltin,
		},
		"elevated-rails": {
			Name:    "elevated-rails",
			Title:   "Elevated Rails",
			Version: factorioVersion,
			Enabled: enableSpaceAge,
			Source:  SourceBuiltin,
		},
		"quality": {
			Name:    "quality",
			Title:   "Quality",
			Version: factorioVersion,
			Enabled: enableSpaceAge,
			Source:  SourceBuiltin,
		},
		"space-age": {
			Name:    "space-age",
			Title:   "Space Age",
			Version: factorioVersion,
			Enabled: enableSpaceAge,
			Source:  SourceBuiltin,
		},
	}
	// Factorio 2.1+ ships built-in recycler (and potentially other official data/ mods).
	if factorio.CompareVersionStrings(factorioVersion, "2.1") >= 0 {
		initialMods["recycler"] = ModEntry{
			Name:    "recycler",
			Title:   "Recycler",
			Version: factorioVersion,
			Enabled: enableSpaceAge,
			Source:  SourceBuiltin,
		}
	}
	for _, b := range config.DetectBuiltinMods(m.Config.FactorioBinary) {
		if b.Name == "core" {
			continue
		}
		if _, exists := initialMods[b.Name]; !exists {
			initialMods[b.Name] = ModEntry{
				Name:    b.Name,
				Title:   b.Title,
				Version: factorioVersion,
				Enabled: b.Name == "base" || enableSpaceAge,
				Source:  SourceBuiltin,
			}
		}
	}

	manifest := &Manifest{
		ID:              id,
		Name:            name,
		Description:     description,
		FactorioVersion: factorioVersion,
		IsolatedSaves:   m.Config.IsDefaultIsolatedSaves(),
		CreatedAt:       now,
		UpdatedAt:       now,
		Mods:            initialMods,
	}

	if manifest.IsolatedSaves {
		if _, err := m.PrepareIsolatedInstance(id); err != nil {
			return nil, err
		}
	}

	if err := m.saveManifest(manifest); err != nil {
		return nil, err
	}
	return manifest, nil
}

// SetPackVersion updates a modpack's target Factorio version (e.g. "2.1") and built-in mod versions.
func (m *Manager) SetPackVersion(packID, version string) (*Manifest, error) {
	v, err := factorio.ParseVersion(version)
	if err != nil {
		return nil, fmt.Errorf("invalid Factorio version %q: %w", version, err)
	}
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	mm := v.MajorMinor()
	mf.FactorioVersion = mm
	for name, entry := range mf.Mods {
		if entry.Source == SourceBuiltin {
			entry.Version = mm
			mf.Mods[name] = entry
		}
	}
	if err := m.saveManifest(mf); err != nil {
		return nil, err
	}
	return mf, nil
}

// ListPacks returns summaries of all isolated modpacks sorted alphabetically.
func (m *Manager) ListPacks() ([]PackSummary, error) {
	if err := m.Config.EnsureDirs(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(m.Config.PacksDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var packs []PackSummary
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		mf, _, err := m.LoadAndReconcile(entry.Name())
		if err != nil {
			continue
		}
		total, enabled, localCount := 0, 0, 0
		for _, mod := range mf.Mods {
			if mod.Source == SourceBuiltin {
				continue
			}
			total++
			if mod.Enabled {
				enabled++
			}
			if mod.Source == SourceLocal {
				localCount++
			}
		}
		hasSettings := false
		var settingsSize int64
		if st, err := os.Stat(m.ModSettingsPath(mf.ID)); err == nil && !st.IsDir() {
			hasSettings = true
			settingsSize = st.Size()
		}
		iconPath, _, iconUpdated := m.PackIconPath(mf.ID)
		runInst, isRun := m.IsPackRunning(mf.ID)
		packs = append(packs, PackSummary{
			ID:              mf.ID,
			Name:            mf.Name,
			Description:     mf.Description,
			Group:           mf.Group,
			FactorioVersion: mf.FactorioVersion,
			Dir:             m.PackDir(mf.ID),
			ModsDir:         m.PackModsDir(mf.ID),
			TotalMods:       total,
			EnabledMods:     enabled,
			LocalMods:       localCount,
			HasSettings:     hasSettings,
			SettingsSize:    settingsSize,
			HasIcon:         iconPath != "",
			IconUpdatedAt:   iconUpdated,
			IsolatedSaves:   mf.IsolatedSaves,
			IsActive:        m.Config.ActivePack == mf.ID,
			FactorioBinary:  mf.FactorioBinary,
			LastPlayed:      mf.LastPlayed,
			PlaytimeSeconds: mf.PlaytimeSeconds,
			Running:         isRun,
			RunningPID:      runInst.PID,
			UpdatedAt:       mf.UpdatedAt,
		})
	}

	sort.Slice(packs, func(i, j int) bool {
		if packs[i].IsActive != packs[j].IsActive {
			return packs[i].IsActive
		}
		return strings.ToLower(packs[i].Name) < strings.ToLower(packs[j].Name)
	})
	return packs, nil
}

// LoadManifest reads pack.json without scanning disk.
func (m *Manager) LoadManifest(packID string) (*Manifest, error) {
	id := SanitizeID(packID)
	raw, err := os.ReadFile(m.manifestPath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("modpack %q not found", packID)
		}
		return nil, err
	}
	var mf Manifest
	if err := json.Unmarshal(raw, &mf); err != nil {
		return nil, fmt.Errorf("parse pack.json for %q: %w", packID, err)
	}
	if mf.ID == "" {
		mf.ID = id
	}
	if mf.Mods == nil {
		mf.Mods = make(map[string]ModEntry)
	}
	return &mf, nil
}

// LoadAndReconcile loads a modpack and reconciles its manifest with actual files in mods/
// (including manually dropped-in local .zip files and unpacked mod folders!).
func (m *Manager) LoadAndReconcile(packID string) (*Manifest, []string, error) {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return nil, nil, err
	}
	modsDir := m.PackModsDir(mf.ID)
	scan, err := factorio.ScanModsDir(modsDir)
	if err != nil {
		return mf, nil, err
	}
	modListPath := filepath.Join(modsDir, "mod-list.json")
	modList, _ := factorio.ReadModList(modListPath)
	modListEnabled := modList.EnabledMap()

	mfStat, mfStatErr := os.Stat(m.manifestPath(mf.ID))
	mlStat, mlStatErr := os.Stat(modListPath)
	// saveManifest writes mod-list.json a few ms after pack.json; >1s newer means Factorio edited it externally.
	modListNewer := mfStatErr == nil && mlStatErr == nil && mlStat.ModTime().After(mfStat.ModTime().Add(time.Second))

	changed := false
	seen := make(map[string]bool)

	// Ensure base mod (and any built-in Factorio 2.1+ mods present in mod-list.json or data/) are properly registered.
	if _, ok := mf.Mods["base"]; !ok {
		mf.Mods["base"] = ModEntry{
			Name:    "base",
			Title:   "Base Mod",
			Version: mf.FactorioVersion,
			Enabled: true,
			Source:  SourceBuiltin,
		}
		changed = true
	}
	for name, enabled := range modListEnabled {
		if name == "core" || !factorio.IsBuiltinMod(name) {
			continue
		}
		if cur, ok := mf.Mods[name]; !ok {
			mf.Mods[name] = ModEntry{
				Name:    name,
				Title:   name,
				Version: mf.FactorioVersion,
				Enabled: enabled,
				Source:  SourceBuiltin,
			}
			changed = true
		} else if cur.Source != SourceBuiltin || cur.MissingFile {
			cur.Source = SourceBuiltin
			cur.MissingFile = false
			mf.Mods[name] = cur
			changed = true
		}
	}
	if factorio.CompareVersionStrings(mf.FactorioVersion, "2.1") >= 0 {
		if _, ok := mf.Mods["recycler"]; !ok {
			saEnabled := mf.Mods["space-age"].Enabled
			if en, inML := modListEnabled["recycler"]; inML {
				saEnabled = en
			}
			mf.Mods["recycler"] = ModEntry{
				Name:    "recycler",
				Title:   "Recycler",
				Version: mf.FactorioVersion,
				Enabled: saEnabled,
				Source:  SourceBuiltin,
			}
			changed = true
		}
	}

	// Reconcile every .zip and unpacked directory discovered on disk.
	for _, dm := range scan.Mods {
		seen[dm.Info.Name] = true
		existing, exists := mf.Mods[dm.Info.Name]

		source := SourceLocal
		enabled := true
		if exists {
			source = existing.Source
			if source == "" || source == SourceBuiltin {
				source = SourceLocal
			}
			enabled = existing.Enabled
		} else if mlEnabled, inML := modListEnabled[dm.Info.Name]; inML {
			enabled = mlEnabled
		}

		updated := ModEntry{
			Name:            dm.Info.Name,
			Title:           dm.Info.Title,
			Author:          dm.Info.Author,
			Version:         dm.Info.Version,
			FactorioVersion: dm.Info.FactorioVersion,
			Enabled:         enabled,
			Source:          source,
			FileName:        dm.FileName,
			IsDir:           dm.IsDir,
			SHA1:            existing.SHA1,
			Dependencies:    []string(dm.Info.Dependencies),
			MissingFile:     false,
			Pinned:          existing.Pinned,
		}

		if !exists || existing.Version != updated.Version || existing.FileName != updated.FileName ||
			existing.IsDir != updated.IsDir || existing.MissingFile || len(existing.Dependencies) != len(updated.Dependencies) {
			mf.Mods[dm.Info.Name] = updated
			changed = true
		}
	}

	// Flag any non-builtin mods whose files disappeared from disk without silently deleting user metadata.
	for name, entry := range mf.Mods {
		if entry.Source == SourceBuiltin || factorio.IsBuiltinMod(name) {
			if entry.Source != SourceBuiltin || entry.MissingFile {
				entry.Source = SourceBuiltin
				entry.MissingFile = false
				mf.Mods[name] = entry
				changed = true
			}
			continue
		}
		if !seen[name] && !entry.MissingFile {
			entry.MissingFile = true
			mf.Mods[name] = entry
			changed = true
		}
	}

	// Keep pack.json and mod-list.json strictly in sync in both directions:
	// - If Factorio edited mod-list.json externally (newer than pack.json), absorb those toggles into pack.json.
	// - Otherwise, if mod-list.json is missing or drifted from pack.json, rewrite mod-list.json immediately.
	modListDrift := mlStatErr != nil
	for name, entry := range mf.Mods {
		mlEnabled, inML := modListEnabled[name]
		if modListNewer {
			if inML && entry.Enabled != mlEnabled {
				entry.Enabled = mlEnabled
				mf.Mods[name] = entry
				changed = true
			}
		} else if !inML || mlEnabled != entry.Enabled {
			modListDrift = true
		}
	}

	if changed {
		_ = m.saveManifest(mf)
	} else if modListDrift {
		_ = factorio.WriteModList(modListPath, mf.ToFactorioModList())
	}
	return mf, scan.Warnings, nil
}

func (m *Manager) saveManifest(mf *Manifest) error {
	mf.UpdatedAt = time.Now().UTC()
	if err := os.MkdirAll(m.PackModsDir(mf.ID), 0o755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(mf, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := m.manifestPath(mf.ID) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.manifestPath(mf.ID)); err != nil {
		return err
	}

	ml := mf.ToFactorioModList()
	// Always keep Factorio's mod-list.json in lockstep with pack.json.
	if err := factorio.WriteModList(filepath.Join(m.PackModsDir(mf.ID), "mod-list.json"), ml); err != nil {
		return err
	}
	// In copy link-mode, also mirror mod-list.json directly into Factorio's live mods/ folder if this pack is active.
	if m.Config.ActivePack == mf.ID && m.Config.LinkMode == "copy" {
		if liveDir := m.Config.FactorioModsDir(); liveDir != "" {
			if isLink, err := fsutil.IsLinkOrJunction(liveDir); err == nil && !isLink {
				if st, serr := os.Stat(liveDir); serr == nil && st.IsDir() {
					_ = factorio.WriteModList(filepath.Join(liveDir, "mod-list.json"), ml)
				}
			}
		}
	}
	return nil
}

// DeletePack deletes a modpack directory permanently (leaving pooled zips intact for other packs).
func (m *Manager) DeletePack(packID string) error {
	id := SanitizeID(packID)
	dir := m.PackDir(id)
	if _, err := os.Stat(filepath.Join(dir, "pack.json")); err != nil {
		return fmt.Errorf("modpack %q not found", packID)
	}
	if m.Config.ActivePack == id {
		_ = m.Config.SaveActivePack("")
	}
	return os.RemoveAll(dir)
}

// ClonePack duplicates an existing modpack (preserving pool symlinks, local mods, and mod-settings.dat).
func (m *Manager) ClonePack(srcID, dstName string) (*Manifest, error) {
	srcMF, _, err := m.LoadAndReconcile(srcID)
	if err != nil {
		return nil, err
	}
	dstID := SanitizeID(dstName)
	if _, err := os.Stat(m.manifestPath(dstID)); err == nil {
		return nil, fmt.Errorf("modpack %q already exists", dstID)
	}

	if err := copyDirPreserveSymlinks(m.PackDir(srcMF.ID), m.PackDir(dstID)); err != nil {
		return nil, err
	}

	dstMF := *srcMF
	dstMF.ID = dstID
	dstMF.Name = strings.TrimSpace(dstName)
	dstMF.CreatedAt = time.Now().UTC()
	dstMF.Mods = make(map[string]ModEntry, len(srcMF.Mods))
	for k, v := range srcMF.Mods {
		dstMF.Mods[k] = v
	}
	if err := m.saveManifest(&dstMF); err != nil {
		return nil, err
	}
	return &dstMF, nil
}

// ImportModsDir creates a new modpack from an existing Factorio mods/ directory (e.g. ~/.factorio/mods).
func (m *Manager) ImportModsDir(packName, srcModsDir, factorioVersion string) (*Manifest, []string, error) {
	return m.ImportModsDirWithProgress(packName, srcModsDir, factorioVersion, nil)
}

// ImportModsDirWithProgress imports an existing Factorio mods/ directory concurrently while streaming progress.
func (m *Manager) ImportModsDirWithProgress(packName, srcModsDir, factorioVersion string, onProgress ItemProgressFunc) (*Manifest, []string, error) {
	report := func(done, total int, item string) {
		if onProgress != nil {
			onProgress(done, total, item)
		}
	}

	st, err := os.Stat(srcModsDir)
	if err != nil || !st.IsDir() {
		return nil, nil, fmt.Errorf("source mods directory %q does not exist", srcModsDir)
	}

	report(0, 1, "scanning mods")
	// Scan source mods & read mod-list.json FIRST so we can accurately infer the Factorio version (e.g. 2.1)!
	ml, _ := factorio.ReadModList(filepath.Join(srcModsDir, "mod-list.json"))
	enabledMap := ml.EnabledMap()

	scan, err := factorio.ScanModsDir(srcModsDir)
	if err != nil {
		return nil, nil, err
	}

	if strings.TrimSpace(factorioVersion) == "" {
		// Priority 1: Dominant factorio_version declared by the imported mods themselves!
		if inferred := factorio.DetectFactorioVersionFromMods(scan.Mods, enabledMap); inferred != "" {
			factorioVersion = inferred
		} else if detected, _ := config.DetectFactorioVersion(m.Config.FactorioBinary, m.Config.FactorioDataDir); detected != "" {
			// Priority 2: Installed Factorio version (data/base/info.json or factorio-current.log).
			factorioVersion = detected
		} else {
			factorioVersion = m.Config.FactorioVersion
		}
	}

	mf, err := m.CreatePack(packName, factorioVersion, fmt.Sprintf("Imported from %s", srcModsDir), false)
	if err != nil {
		return nil, nil, err
	}

	// Copy mod-settings.dat if present.
	settingsSrc := filepath.Join(srcModsDir, "mod-settings.dat")
	if _, err := os.Stat(settingsSrc); err == nil {
		_ = copyFile(settingsSrc, filepath.Join(m.PackModsDir(mf.ID), "mod-settings.dat"))
	}

	for _, entry := range ml.Mods {
		if factorio.IsBuiltinMod(entry.Name) {
			b := mf.Mods[entry.Name]
			b.Name = entry.Name
			b.Source = SourceBuiltin
			b.Version = mf.FactorioVersion
			b.Enabled = entry.Enabled
			mf.Mods[entry.Name] = b
		}
	}

	// Concurrently ingest .zip mods into the deduplicated Mod Cache Pool & link into the pack!
	warnings := append([]string{}, scan.Warnings...)
	packModsDir := m.PackModsDir(mf.ID)
	workers := m.Config.WorkerCount()
	if workers > len(scan.Mods) && len(scan.Mods) > 0 {
		workers = len(scan.Mods)
	}

	type importModResult struct {
		entry ModEntry
		ok    bool
		warn  string
	}
	results := make([]importModResult, len(scan.Mods))

	if len(scan.Mods) > 0 {
		totalMods := len(scan.Mods)
		var completed atomic.Int32
		jobs := make(chan int, totalMods)
		for i := range scan.Mods {
			jobs <- i
		}
		close(jobs)

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					dm := scan.Mods[idx]
					dstPath := filepath.Join(packModsDir, dm.FileName)
					var sha1Hex string

					if dm.IsDir {
						if err := copyDirPreserveSymlinks(dm.Path, dstPath); err != nil {
							results[idx] = importModResult{warn: fmt.Sprintf("copy dir %s: %v", dm.FileName, err)}
							report(int(completed.Add(1)), totalMods, dm.Info.Name)
							continue
						}
					} else {
						pooledPath, hash, _, err := m.Pool.PutFile(dm.Path, dm.FileName, "")
						if err != nil {
							results[idx] = importModResult{warn: fmt.Sprintf("pool %s: %v", dm.FileName, err)}
							report(int(completed.Add(1)), totalMods, dm.Info.Name)
							continue
						}
						sha1Hex = hash
						if err := pool.LinkTo(pooledPath, dstPath, m.Config.LinkMode); err != nil {
							results[idx] = importModResult{warn: fmt.Sprintf("link %s: %v", dm.FileName, err)}
							report(int(completed.Add(1)), totalMods, dm.Info.Name)
							continue
						}
					}

					enabled := true
					if e, ok := enabledMap[dm.Info.Name]; ok {
						enabled = e
					}
					src := SourceLocal
					if m.Portal != nil && m.Portal.Cache.HasCatalogMod(context.Background(), dm.Info.Name) {
						src = SourcePortal
					}
					results[idx] = importModResult{
						ok: true,
						entry: ModEntry{
							Name:            dm.Info.Name,
							Title:           dm.Info.Title,
							Author:          dm.Info.Author,
							Version:         dm.Info.Version,
							FactorioVersion: dm.Info.FactorioVersion,
							Enabled:         enabled,
							Source:          src,
							FileName:        dm.FileName,
							IsDir:           dm.IsDir,
							SHA1:            sha1Hex,
							Dependencies:    []string(dm.Info.Dependencies),
						},
					}
					report(int(completed.Add(1)), totalMods, dm.Info.Name)
				}
			}()
		}
		wg.Wait()
	}

	for _, r := range results {
		if r.warn != "" {
			warnings = append(warnings, r.warn)
		}
		if r.ok {
			mf.Mods[r.entry.Name] = r.entry
		}
	}

	if err := m.saveManifest(mf); err != nil {
		return nil, warnings, err
	}
	return mf, warnings, nil
}

// SetModsEnabled enables or disables one or more mods in a modpack (works for builtin, portal, and local mods).
func (m *Manager) SetModsEnabled(packID string, modNames []string, enabled bool) (*Manifest, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	for _, name := range modNames {
		entry, ok := mf.Mods[name]
		if !ok {
			if factorio.IsBuiltinMod(name) {
				entry = ModEntry{
					Name:    name,
					Title:   name,
					Version: mf.FactorioVersion,
					Source:  SourceBuiltin,
				}
			} else {
				return nil, fmt.Errorf("mod %q is not installed in pack %q", name, mf.ID)
			}
		}
		entry.Enabled = enabled
		mf.Mods[name] = entry
	}
	if err := m.saveManifest(mf); err != nil {
		return nil, err
	}
	return mf, nil
}

// ToggleMod flips a mod's enabled state and returns the new enabled state.
func (m *Manager) ToggleMod(packID, modName string) (bool, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return false, err
	}
	entry, ok := mf.Mods[modName]
	if !ok {
		return false, fmt.Errorf("mod %q is not installed in pack %q", modName, mf.ID)
	}
	entry.Enabled = !entry.Enabled
	mf.Mods[modName] = entry
	if err := m.saveManifest(mf); err != nil {
		return false, err
	}
	return entry.Enabled, nil
}

// AddLocalMod imports a non-uploaded local .zip archive or unpacked mod directory into a modpack.
// Local .zip files (when not symlinked directly to a dev path) are also stored in the Mod Cache Pool.
func (m *Manager) AddLocalMod(packID, srcPath string, useSymlink bool) (*ModEntry, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	absSrc, err := filepath.Abs(srcPath)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(absSrc)
	if err != nil {
		return nil, fmt.Errorf("access local mod %q: %w", srcPath, err)
	}

	info, err := factorio.ReadModInfo(absSrc)
	if err != nil {
		return nil, fmt.Errorf("invalid Factorio mod at %q: %w", srcPath, err)
	}

	// Remove any previous file/link for this mod in the pack.
	if existing, ok := mf.Mods[info.Name]; ok && existing.FileName != "" {
		_ = os.RemoveAll(filepath.Join(m.PackModsDir(mf.ID), existing.FileName))
	}

	baseName := filepath.Base(absSrc)
	if !st.IsDir() && !strings.HasSuffix(strings.ToLower(baseName), ".zip") {
		baseName = fmt.Sprintf("%s_%s.zip", info.Name, info.Version)
	}
	dstPath := filepath.Join(m.PackModsDir(mf.ID), baseName)
	_ = os.RemoveAll(dstPath)

	var sha1Hex string
	if useSymlink {
		if err := os.Symlink(absSrc, dstPath); err != nil {
			return nil, fmt.Errorf("symlink local mod: %w", err)
		}
	} else if st.IsDir() {
		if err := copyDirPreserveSymlinks(absSrc, dstPath); err != nil {
			return nil, fmt.Errorf("copy unpacked mod directory: %w", err)
		}
	} else {
		pooledPath, hash, _, err := m.Pool.PutFile(absSrc, baseName, "")
		if err != nil {
			return nil, fmt.Errorf("pool local mod zip: %w", err)
		}
		sha1Hex = hash
		if err := pool.LinkTo(pooledPath, dstPath, m.Config.LinkMode); err != nil {
			return nil, fmt.Errorf("link local mod zip: %w", err)
		}
	}

	entry := ModEntry{
		Name:            info.Name,
		Title:           info.Title,
		Author:          info.Author,
		Version:         info.Version,
		FactorioVersion: info.FactorioVersion,
		Enabled:         true,
		Source:          SourceLocal,
		FileName:        baseName,
		IsDir:           st.IsDir(),
		SHA1:            sha1Hex,
		Dependencies:    []string(info.Dependencies),
		MissingFile:     false,
	}
	mf.Mods[info.Name] = entry
	if err := m.saveManifest(mf); err != nil {
		return nil, err
	}
	return &entry, nil
}

// RemoveMod removes a mod from a modpack (leaving the shared Mod Cache Pool untouched).
func (m *Manager) RemoveMod(packID, modName string) error {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return err
	}
	entry, ok := mf.Mods[modName]
	if !ok {
		return fmt.Errorf("mod %q is not in pack %q", modName, mf.ID)
	}
	if entry.Source == SourceBuiltin {
		return fmt.Errorf("cannot remove built-in mod %q (disable it instead)", modName)
	}
	if entry.FileName != "" {
		_ = os.RemoveAll(filepath.Join(m.PackModsDir(mf.ID), entry.FileName))
	}
	delete(mf.Mods, modName)
	return m.saveManifest(mf)
}

// InstalledForResolver converts a pack Manifest into the structure expected by the dependency resolver.
func (m *Manager) InstalledForResolver(mf *Manifest) map[string]resolver.InstalledMod {
	out := make(map[string]resolver.InstalledMod, len(mf.Mods))
	for name, entry := range mf.Mods {
		var deps []factorio.Dependency
		for _, raw := range entry.Dependencies {
			if d, err := factorio.ParseDependency(raw); err == nil {
				deps = append(deps, d)
			}
		}
		out[name] = resolver.InstalledMod{
			Name:            entry.Name,
			Version:         entry.Version,
			FactorioVersion: entry.FactorioVersion,
			Enabled:         entry.Enabled,
			Source:          string(entry.Source),
			Dependencies:    deps,
		}
	}
	return out
}

// CheckPack inspects all enabled mods (builtin, portal, and local) for missing deps, disabled deps, and conflicts.
func (m *Manager) CheckPack(packID string) (*resolver.CheckReport, []string, error) {
	mf, warnings, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, nil, err
	}
	report := resolver.Check(m.InstalledForResolver(mf), mf.FactorioVersion)
	return report, warnings, nil
}

// SetModPinned locks or unlocks a mod's version so `pack update` skips pinned mods.
func (m *Manager) SetModPinned(packID, modName string, pinned bool) (*ModEntry, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	entry, ok := mf.Mods[modName]
	if !ok {
		return nil, fmt.Errorf("mod %q not found in pack %q", modName, packID)
	}
	if entry.Source == SourceBuiltin {
		return nil, fmt.Errorf("built-in Factorio mod %q cannot be pinned", modName)
	}
	entry.Pinned = pinned
	mf.Mods[modName] = entry
	if err := m.saveManifest(mf); err != nil {
		return nil, err
	}
	return &entry, nil
}

// ToggleModPin toggles a mod's version-pin state and returns the new state.
func (m *Manager) ToggleModPin(packID, modName string) (bool, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return false, err
	}
	entry, ok := mf.Mods[modName]
	if !ok {
		return false, fmt.Errorf("mod %q not found in pack %q", modName, packID)
	}
	if entry.Source == SourceBuiltin {
		return false, fmt.Errorf("built-in Factorio mod %q cannot be pinned", modName)
	}
	entry.Pinned = !entry.Pinned
	mf.Mods[modName] = entry
	if err := m.saveManifest(mf); err != nil {
		return false, err
	}
	return entry.Pinned, nil
}

// InstallMods resolves dependencies and concurrently installs one or more portal mods into a pack,
// checking the shared Mod Cache Pool first before downloading anything over the network.
// Supports "modname@version" syntax (which installs that exact version and pins it).
func (m *Manager) InstallMods(
	ctx context.Context,
	packID string,
	modNames []string,
	pinnedVersions map[string]string,
	resolveDeps bool,
	onProgress func(modName string, downloaded, total int64),
) (*InstallResult, error) {
	if m.Portal == nil {
		return nil, fmt.Errorf("portal service not initialized")
	}
	mf, warnings, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}

	// Parse any "modname@version" specs and copy pinnedVersions safely.
	cleanNames := make([]string, 0, len(modNames))
	explicitPins := make(map[string]bool)
	pinMap := make(map[string]string, len(pinnedVersions))
	for k, v := range pinnedVersions {
		pinMap[k] = v
	}
	for _, raw := range modNames {
		if idx := strings.Index(raw, "@"); idx > 0 && idx < len(raw)-1 {
			name := strings.TrimSpace(raw[:idx])
			ver := strings.TrimSpace(raw[idx+1:])
			cleanNames = append(cleanNames, name)
			pinMap[name] = ver
			explicitPins[name] = true
		} else {
			cleanNames = append(cleanNames, strings.TrimSpace(raw))
		}
	}
	modNames = cleanNames
	pinnedVersions = pinMap

	res := &InstallResult{Warnings: warnings}
	installed := m.InstalledForResolver(mf)

	var plan *resolver.InstallPlan
	if resolveDeps {
		plan, err = resolver.ResolveInstall(ctx, m.Portal, modNames, pinnedVersions, installed, mf.FactorioVersion)
		if err != nil {
			return nil, err
		}
	} else {
		// Prefetch all requested mod metadata concurrently!
		fetched := m.Portal.GetModsBatch(ctx, modNames, false, m.Config.WorkerCount())
		plan = &resolver.InstallPlan{}
		for _, name := range modNames {
			if factorio.IsBuiltinMod(name) {
				plan.ToEnable = append(plan.ToEnable, name)
				continue
			}
			fr := fetched[name]
			if fr.Err != nil {
				if errors.Is(fr.Err, portal.ErrModNotFound) {
					plan.Unresolved = append(plan.Unresolved, fmt.Sprintf("%q not found on Factorio Mod Portal", name))
					continue
				}
				return nil, fr.Err
			}
			modFull := fr.Mod
			var rel *portal.Release
			if v, ok := pinnedVersions[name]; ok && v != "" {
				rel = portal.FindRelease(modFull.Releases, v)
			}
			if rel == nil {
				rel = portal.BestRelease(modFull.Releases, mf.FactorioVersion, nil)
			}
			if rel == nil {
				plan.Unresolved = append(plan.Unresolved, fmt.Sprintf("no compatible release for %q (Factorio %s)", name, mf.FactorioVersion))
				continue
			}
			plan.ToDownload = append(plan.ToDownload, resolver.PlannedInstall{
				ModName:   modFull.Name,
				Title:     modFull.Title,
				Release:   *rel,
				Requested: true,
			})
		}
	}

	res.Unresolved = plan.Unresolved
	res.Conflicts = plan.Conflicts
	res.Skipped = plan.AlreadySatisf

	// Enable already-installed mods (portal, local, or builtin) required by the plan.
	for _, name := range plan.ToEnable {
		if entry, ok := mf.Mods[name]; ok {
			entry.Enabled = true
			mf.Mods[name] = entry
			res.Enabled = append(res.Enabled, name)
		} else if factorio.IsBuiltinMod(name) {
			mf.Mods[name] = ModEntry{
				Name:    name,
				Title:   name,
				Version: mf.FactorioVersion,
				Enabled: true,
				Source:  SourceBuiltin,
			}
			res.Enabled = append(res.Enabled, name)
		}
	}

	if len(plan.ToDownload) > 0 {
		creds := m.Config.ResolveCredentials()
		if err := m.installPlannedConcurrent(ctx, mf, plan.ToDownload, creds, onProgress, res); err != nil {
			_ = m.saveManifest(mf)
			return res, err
		}

		// Safety pass: inspect the actual info.json extracted from the downloaded .zip files.
		// If any required dependency was missing from portal metadata, resolve and install it right away!
		if resolveDeps {
			tried := make(map[string]bool)
			for _, p := range plan.ToDownload {
				tried[p.ModName] = true
			}
			for round := 0; round < 3; round++ {
				checkRep := resolver.Check(m.InstalledForResolver(mf), mf.FactorioVersion)
				var extraMissing []string
				for _, iss := range checkRep.Issues {
					switch iss.Kind {
					case resolver.IssueDisabledDep:
						if entry, ok := mf.Mods[iss.Target]; ok && !entry.Enabled {
							entry.Enabled = true
							mf.Mods[iss.Target] = entry
							res.Enabled = append(res.Enabled, iss.Target)
						}
					case resolver.IssueMissingDep, resolver.IssueVersionMismatch:
						if factorio.IsBuiltinMod(iss.Target) {
							if iss.Target != "core" {
								entry := mf.Mods[iss.Target]
								if !entry.Enabled || entry.Source != SourceBuiltin {
									entry.Name = iss.Target
									if entry.Title == "" {
										entry.Title = iss.Target
									}
									entry.Version = mf.FactorioVersion
									entry.Source = SourceBuiltin
									entry.Enabled = true
									entry.MissingFile = false
									mf.Mods[iss.Target] = entry
									res.Enabled = append(res.Enabled, iss.Target)
								}
							}
							continue
						}
						if !tried[iss.Target] {
							tried[iss.Target] = true
							extraMissing = append(extraMissing, iss.Target)
						}
					}
				}
				if len(extraMissing) == 0 {
					break
				}
				extraPlan, err := resolver.ResolveInstall(ctx, m.Portal, extraMissing, nil, m.InstalledForResolver(mf), mf.FactorioVersion)
				if err != nil {
					res.Warnings = append(res.Warnings, fmt.Sprintf("extra dep resolution: %v", err))
					break
				}
				res.Unresolved = append(res.Unresolved, extraPlan.Unresolved...)
				res.Conflicts = append(res.Conflicts, extraPlan.Conflicts...)
				for _, name := range extraPlan.ToEnable {
					if entry, ok := mf.Mods[name]; ok && !entry.Enabled {
						entry.Enabled = true
						mf.Mods[name] = entry
						res.Enabled = append(res.Enabled, name)
					}
				}
				if len(extraPlan.ToDownload) == 0 {
					break
				}
				if err := m.installPlannedConcurrent(ctx, mf, extraPlan.ToDownload, creds, onProgress, res); err != nil {
					_ = m.saveManifest(mf)
					return res, err
				}
			}
		}
	}

	// Apply explicit pin flag for any mod requested with "modname@version" syntax.
	for name := range explicitPins {
		if e, ok := mf.Mods[name]; ok && e.Source != SourceBuiltin {
			e.Pinned = true
			mf.Mods[name] = e
		}
	}

	if err := m.saveManifest(mf); err != nil {
		return res, err
	}
	return res, nil
}

func (m *Manager) installPlannedConcurrent(
	ctx context.Context,
	mf *Manifest,
	items []resolver.PlannedInstall,
	creds config.Credentials,
	onProgress func(modName string, downloaded, total int64),
	res *InstallResult,
) error {
	workers := m.Config.WorkerCount()
	if workers > len(items) {
		workers = len(items)
	}

	type outcome struct {
		entry    ModEntry
		label    string
		fromPool bool
		err      error
	}
	outcomes := make([]outcome, len(items))

	jobs := make(chan int, len(items))
	for i := range items {
		jobs <- i
	}
	close(jobs)

	var progMu sync.Mutex
	var safeProgress func(string, int64, int64)
	if onProgress != nil {
		safeProgress = func(modName string, dl, tot int64) {
			progMu.Lock()
			onProgress(modName, dl, tot)
			progMu.Unlock()
		}
	}

	// Capture previous filenames before workers start so map reads stay race-free.
	prevFiles := make(map[string]string, len(items))
	for _, it := range items {
		if prev, ok := mf.Mods[it.ModName]; ok {
			prevFiles[it.ModName] = prev.FileName
		}
	}
	packModsDir := m.PackModsDir(mf.ID)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				it := items[idx]
				entry, fromPool, err := m.fetchFromPoolOrPortal(ctx, packModsDir, prevFiles[it.ModName], it.ModName, it.Title, it.Release, creds, safeProgress)
				outcomes[idx] = outcome{
					entry:    entry,
					label:    fmt.Sprintf("%s@%s", it.ModName, it.Release.Version),
					fromPool: fromPool,
					err:      err,
				}
			}
		}()
	}
	wg.Wait()

	var firstErr error
	for _, o := range outcomes {
		if o.err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("install %s: %w", o.label, o.err)
			}
			continue
		}
		if prev, existed := mf.Mods[o.entry.Name]; existed && prev.Version != o.entry.Version {
			m.recordModHistory(mf, prev, o.entry.Version)
		}
		mf.Mods[o.entry.Name] = o.entry
		res.Installed = append(res.Installed, o.label)
		if o.fromPool {
			res.FromPool = append(res.FromPool, o.label)
		} else {
			res.Downloaded = append(res.Downloaded, o.label)
		}
	}
	return firstErr
}

// FixDependencies checks a pack for disabled/missing dependencies (including dependencies of local mods!),
// enables disabled ones, downloads missing portal ones concurrently (using the pool first!), and reports
// any missing non-uploaded deps gracefully.
func (m *Manager) FixDependencies(
	ctx context.Context,
	packID string,
	onProgress func(modName string, downloaded, total int64),
) (*InstallResult, error) {
	report, warnings, err := m.CheckPack(packID)
	if err != nil {
		return nil, err
	}
	var toEnable []string
	var missing []string
	missingSeen := make(map[string]bool)

	for _, iss := range report.Issues {
		switch iss.Kind {
		case resolver.IssueDisabledDep:
			toEnable = append(toEnable, iss.Target)
		case resolver.IssueMissingDep, resolver.IssueVersionMismatch:
			if factorio.IsBuiltinMod(iss.Target) {
				if iss.Target != "core" {
					toEnable = append(toEnable, iss.Target)
				}
				continue
			}
			if !missingSeen[iss.Target] {
				missingSeen[iss.Target] = true
				missing = append(missing, iss.Target)
			}
		}
	}

	res := &InstallResult{Warnings: warnings}
	if len(toEnable) > 0 {
		if _, err := m.SetModsEnabled(packID, toEnable, true); err != nil {
			return res, err
		}
		res.Enabled = append(res.Enabled, toEnable...)
	}
	if len(missing) > 0 {
		instRes, err := m.InstallMods(ctx, packID, missing, nil, true, onProgress)
		if instRes != nil {
			res.Installed = append(res.Installed, instRes.Installed...)
			res.FromPool = append(res.FromPool, instRes.FromPool...)
			res.Downloaded = append(res.Downloaded, instRes.Downloaded...)
			res.Enabled = append(res.Enabled, instRes.Enabled...)
			res.Unresolved = append(res.Unresolved, instRes.Unresolved...)
			res.Conflicts = append(res.Conflicts, instRes.Conflicts...)
		}
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

// fetchFromPoolOrPortal checks the shared Mod Cache Pool first; if missing, downloads from the
// Factorio Mod Portal into the pool, then links/copies into packModsDir. Thread-safe!
func (m *Manager) fetchFromPoolOrPortal(
	ctx context.Context,
	packModsDir string,
	prevFileName string,
	modName string,
	title string,
	rel portal.Release,
	creds config.Credentials,
	onProgress func(modName string, downloaded, total int64),
) (ModEntry, bool, error) {
	fileName := rel.FileName
	if fileName == "" {
		fileName = fmt.Sprintf("%s_%s.zip", modName, rel.Version)
	}

	pooledPath, fromPool := m.Pool.Lookup(fileName, modName, rel.Version, rel.SHA1)
	if !fromPool {
		if err := m.Pool.EnsureDir(); err != nil {
			return ModEntry{}, false, err
		}
		pooledPath = m.Pool.TargetPath(fileName)
		var prog portal.ProgressFunc
		if onProgress != nil {
			prog = func(dl, tot int64) { onProgress(modName, dl, tot) }
		}
		if err := m.Portal.Client.DownloadRelease(ctx, rel, creds, pooledPath, prog); err != nil {
			return ModEntry{}, false, err
		}
		if m.Config.Compression.IsAutoOptimizeOnIngest() {
			_, _, _, _, _ = m.Pool.OptimizeFile(fileName, m.DefaultOptimizeOptions())
		}
	}

	// Remove previous version file in this pack's mods/ folder if filename changed.
	if prevFileName != "" && prevFileName != fileName {
		_ = os.RemoveAll(filepath.Join(packModsDir, prevFileName))
	}

	dstPath := filepath.Join(packModsDir, fileName)
	if err := pool.LinkTo(pooledPath, dstPath, m.Config.LinkMode); err != nil {
		return ModEntry{}, fromPool, err
	}

	// Parse info.json from the actual zip so local dependencies & metadata are 100% accurate.
	entry := ModEntry{
		Name:            modName,
		Title:           title,
		Version:         rel.Version,
		FactorioVersion: rel.InfoJSON.FactorioVersion,
		Enabled:         true,
		Source:          SourcePortal,
		FileName:        fileName,
		IsDir:           false,
		SHA1:            rel.SHA1,
		Dependencies:    []string(rel.InfoJSON.Dependencies),
		MissingFile:     false,
	}
	if info, err := factorio.ReadModInfo(dstPath); err == nil {
		entry.Title = info.Title
		entry.Author = info.Author
		entry.Version = info.Version
		entry.FactorioVersion = info.FactorioVersion
		entry.Dependencies = []string(info.Dependencies)
	}
	return entry, fromPool, nil
}

// CheckUpdates concurrently checks every mod in a pack for available updates on the Factorio Mod Portal.
// Non-uploaded local mods and built-in mods are handled cleanly without failing!
func (m *Manager) CheckUpdates(ctx context.Context, packID string, forceRefresh bool) ([]UpdateStatus, error) {
	if m.Portal == nil {
		return nil, fmt.Errorf("portal service not initialized")
	}
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(mf.Mods))
	var toQuery []string
	for name, entry := range mf.Mods {
		names = append(names, name)
		if entry.Source != SourceBuiltin {
			toQuery = append(toQuery, name)
		}
	}
	sort.Strings(names)

	fetched := m.Portal.GetModsBatch(ctx, toQuery, forceRefresh, m.Config.WorkerCount())

	var statuses []UpdateStatus
	for _, name := range names {
		entry := mf.Mods[name]
		if entry.Source == SourceBuiltin {
			statuses = append(statuses, UpdateStatus{
				ModName:        name,
				Source:         SourceBuiltin,
				CurrentVersion: entry.Version,
				Status:         "builtin",
				Message:        "Built-in Factorio/DLC mod",
			})
			continue
		}

		fr := fetched[name]
		if fr.Err != nil {
			if errors.Is(fr.Err, portal.ErrModNotFound) {
				statuses = append(statuses, UpdateStatus{
					ModName:        name,
					Source:         SourceLocal,
					CurrentVersion: entry.Version,
					Status:         "local",
					Message:        "Not on Factorio Mod Portal (local/custom mod)",
				})
				continue
			}
			statuses = append(statuses, UpdateStatus{
				ModName:        name,
				Source:         entry.Source,
				CurrentVersion: entry.Version,
				Status:         "error",
				Message:        fr.Err.Error(),
			})
			continue
		}

		best := portal.BestRelease(fr.Mod.Releases, mf.FactorioVersion, nil)
		if best == nil {
			statuses = append(statuses, UpdateStatus{
				ModName:        name,
				Source:         entry.Source,
				CurrentVersion: entry.Version,
				Status:         "incompatible",
				Message:        fmt.Sprintf("No portal release for Factorio %s", mf.FactorioVersion),
			})
			continue
		}

		if factorio.CompareVersionStrings(best.Version, entry.Version) > 0 {
			rawChangelog := fr.Mod.Changelog
			if rawChangelog == "" {
				if fullMod, ferr := m.Portal.GetModFull(ctx, name, false); ferr == nil && fullMod != nil {
					rawChangelog = fullMod.Changelog
				}
			}
			chg := portal.ExtractChangelogSince(rawChangelog, entry.Version, 5)
			if entry.Pinned {
				statuses = append(statuses, UpdateStatus{
					ModName:        name,
					Source:         SourcePortal,
					CurrentVersion: entry.Version,
					LatestVersion:  best.Version,
					HasUpdate:      false,
					Pinned:         true,
					Status:         "pinned",
					Message:        fmt.Sprintf("Pinned at %s (latest: %s)", entry.Version, best.Version),
					Changelog:      chg,
				})
			} else {
				statuses = append(statuses, UpdateStatus{
					ModName:        name,
					Source:         SourcePortal,
					CurrentVersion: entry.Version,
					LatestVersion:  best.Version,
					HasUpdate:      true,
					Status:         "update_available",
					Message:        fmt.Sprintf("%s -> %s", entry.Version, best.Version),
					Changelog:      chg,
				})
			}
		} else {
			status := "up_to_date"
			msg := "Up to date"
			if entry.Pinned {
				status = "pinned"
				msg = fmt.Sprintf("Pinned at %s (up to date)", entry.Version)
			}
			statuses = append(statuses, UpdateStatus{
				ModName:        name,
				Source:         entry.Source,
				CurrentVersion: entry.Version,
				LatestVersion:  best.Version,
				HasUpdate:      false,
				Pinned:         entry.Pinned,
				Status:         status,
				Message:        msg,
			})
		}
	}
	return statuses, nil
}

// UpdateMods concurrently updates all portal mods with available updates in a pack (reusing the
// Mod Cache Pool when already downloaded), while leaving local/non-uploaded mods untouched.
func (m *Manager) UpdateMods(
	ctx context.Context,
	packID string,
	onProgress func(modName string, downloaded, total int64),
) ([]UpdateStatus, []string, error) {
	statuses, err := m.CheckUpdates(ctx, packID, true)
	if err != nil {
		return nil, nil, err
	}
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return statuses, nil, err
	}

	type updateJob struct {
		status     UpdateStatus
		modFull    *portal.ModFull
		release    portal.Release
		wasEnabled bool
		prevFile   string
	}

	var jobs []updateJob
	for _, st := range statuses {
		if !st.HasUpdate {
			continue
		}
		modFull, err := m.Portal.GetMod(ctx, st.ModName, false)
		if err != nil {
			continue
		}
		best := portal.BestRelease(modFull.Releases, mf.FactorioVersion, nil)
		if best == nil {
			continue
		}
		cur := mf.Mods[st.ModName]
		jobs = append(jobs, updateJob{
			status:     st,
			modFull:    modFull,
			release:    *best,
			wasEnabled: cur.Enabled,
			prevFile:   cur.FileName,
		})
	}

	if len(jobs) == 0 {
		return statuses, nil, nil
	}

	// Auto-snapshot the entire pack before updating (uses CoW reflinks + pool deduplication)
	// so the user can roll back the whole pack if an update breaks their save!
	if m.Config.Retention.IsEnabled() && m.Config.Retention.IsAutoSnapshotOnUpdate() {
		_, _ = m.CreateSnapshot(mf.ID, "pre-update")
	}

	creds := m.Config.ResolveCredentials()
	workers := m.Config.WorkerCount()
	if workers > len(jobs) {
		workers = len(jobs)
	}

	type outcome struct {
		entry      ModEntry
		wasEnabled bool
		summary    string
		err        error
	}
	outcomes := make([]outcome, len(jobs))

	jobCh := make(chan int, len(jobs))
	for i := range jobs {
		jobCh <- i
	}
	close(jobCh)

	var progMu sync.Mutex
	var safeProgress func(string, int64, int64)
	if onProgress != nil {
		safeProgress = func(modName string, dl, tot int64) {
			progMu.Lock()
			onProgress(modName, dl, tot)
			progMu.Unlock()
		}
	}

	packModsDir := m.PackModsDir(mf.ID)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobCh {
				j := jobs[idx]
				entry, fromPool, err := m.fetchFromPoolOrPortal(ctx, packModsDir, j.prevFile, j.modFull.Name, j.modFull.Title, j.release, creds, safeProgress)
				label := fmt.Sprintf("%s: %s -> %s", j.status.ModName, j.status.CurrentVersion, j.release.Version)
				if fromPool {
					label += " [pool]"
				}
				outcomes[idx] = outcome{
					entry:      entry,
					wasEnabled: j.wasEnabled,
					summary:    label,
					err:        err,
				}
			}
		}()
	}
	wg.Wait()

	var updated []string
	var firstErr error
	for _, o := range outcomes {
		if o.err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("update %s: %w", o.summary, o.err)
			}
			continue
		}
		o.entry.Enabled = o.wasEnabled
		if prev, existed := mf.Mods[o.entry.Name]; existed && prev.Version != o.entry.Version {
			m.recordModHistory(mf, prev, o.entry.Version)
		}
		mf.Mods[o.entry.Name] = o.entry
		updated = append(updated, o.summary)
	}

	if len(updated) > 0 {
		if err := m.saveManifest(mf); err != nil {
			return statuses, updated, err
		}
		if m.Config.Retention.IsAutoPrune() {
			_, _, _, _ = m.PrunePool(false)
		}
		if m.Config.Compression.IsAutoColdDedup() {
			opts := m.DefaultOptimizeOptions()
			opts.Mode = "off" // only run cold dedup on superseded inactive versions
			opts.ColdDedup = true
			_, _ = m.OptimizePool(opts, nil)
		}
	}
	return statuses, updated, firstErr
}

// DefaultOptimizeOptions constructs pool.OptimizeOptions from the user's compression config.
func (m *Manager) DefaultOptimizeOptions() pool.OptimizeOptions {
	cc := &m.Config.Compression
	return pool.OptimizeOptions{
		Mode:              cc.EffectiveMode(),
		Level:             cc.EffectiveLevel(),
		MinSizeBytes:      cc.EffectiveMinSizeBytes(),
		MinSavingsPercent: cc.EffectiveMinSavingsPercent(),
		OxipngPath:        cc.ResolveOxipng(),
		Workers:           m.Config.WorkerCount(),
		ColdDedup:         cc.IsColdDedupEnabled(),
	}
}

// OptimizePool runs smart lossless archive optimization and (optionally) cold file-level
// deduplication across the Mod Cache Pool, and relinks any non-symlink pack entries whose
// pooled .zip was replaced so hardlink/reflink/copy packs reclaim disk space too.
func (m *Manager) OptimizePool(opts pool.OptimizeOptions, progress ItemProgressFunc) (*pool.OptimizeSummary, error) {
	packs, err := m.ListPacks()
	if err != nil {
		return nil, err
	}
	activeFiles := make(map[string]bool)
	packModsDirs := make([]string, 0, len(packs))
	for _, p := range packs {
		packModsDirs = append(packModsDirs, p.ModsDir)
		mf, err := m.LoadManifest(p.ID)
		if err != nil {
			continue
		}
		for _, mod := range mf.Mods {
			if !mod.IsDir && mod.FileName != "" {
				activeFiles[filepath.Base(mod.FileName)] = true
			}
		}
	}

	var poolProg pool.ProgressFunc
	if progress != nil {
		poolProg = func(done, total int, item string) {
			progress(done, total, item)
		}
	}

	summary, err := m.Pool.OptimizePool(activeFiles, opts, poolProg)
	if err != nil {
		return summary, err
	}

	// For hardlink/reflink/copy packs, re-link replaced zips so old unoptimized inodes are freed immediately.
	if !opts.DryRun && len(summary.ReplacedFiles) > 0 {
		for _, fn := range summary.ReplacedFiles {
			pooledPath := m.Pool.TargetPath(fn)
			for _, modsDir := range packModsDirs {
				dst := filepath.Join(modsDir, fn)
				fi, lerr := os.Lstat(dst)
				if lerr != nil || fi.IsDir() {
					continue
				}
				if fi.Mode()&os.ModeSymlink != 0 {
					continue // symlink already points to the replaced pooled file!
				}
				_ = pool.LinkTo(pooledPath, dst, m.Config.LinkMode)
			}
		}
	}
	return summary, nil
}

// PrunePool removes mod .zip archives from the Mod Cache Pool that are not referenced by any pack
// or snapshot. Unless force is true, superseded archives inside the retention window are preserved for rollback.
func (m *Manager) PrunePool(force bool) (removed int, keptRetained int, freedBytes int64, err error) {
	packs, err := m.ListPacks()
	if err != nil {
		return 0, 0, 0, err
	}
	referenced := make(map[string]bool)
	for _, p := range packs {
		mf, _, err := m.LoadAndReconcile(p.ID)
		if err != nil {
			continue
		}
		for _, mod := range mf.Mods {
			if mod.FileName != "" && !mod.IsDir {
				referenced[filepath.Base(mod.FileName)] = true
			}
		}
		// Protect every zip referenced by saved snapshots of this pack!
		if snaps, err := m.ListSnapshots(p.ID); err == nil {
			for _, snap := range snaps {
				for _, mod := range snap.Manifest.Mods {
					if mod.FileName != "" && !mod.IsDir {
						referenced[filepath.Base(mod.FileName)] = true
					}
				}
			}
		}
	}
	return m.Pool.PruneWithRetention(referenced, force)
}

// ModSettingsPath returns the path to mod-settings.dat inside a modpack's isolated mods/ directory.
func (m *Manager) ModSettingsPath(packID string) string {
	return filepath.Join(m.PackModsDir(packID), "mod-settings.dat")
}

// LoadModSettings reads and decodes a pack's mod-settings.dat.
// If mod-settings.dat does not yet exist, returns a new empty ModSettingsFile and exists=false.
func (m *Manager) LoadModSettings(packID string) (ms *factorio.ModSettingsFile, exists bool, err error) {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return nil, false, err
	}
	p := m.ModSettingsPath(mf.ID)
	if _, statErr := os.Stat(p); os.IsNotExist(statErr) {
		return factorio.NewModSettingsFile(mf.FactorioVersion), false, nil
	}
	ms, err = factorio.ReadModSettings(p)
	if err != nil {
		return nil, true, err
	}
	return ms, true, nil
}

// SaveModSettings writes a ModSettingsFile back to a pack's mod-settings.dat (with .bak backup).
func (m *Manager) SaveModSettings(packID string, ms *factorio.ModSettingsFile) error {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return err
	}
	return factorio.WriteModSettings(m.ModSettingsPath(mf.ID), ms)
}

// CopySettings copies mod-settings.dat from one modpack to another (backing up destination if present).
func (m *Manager) CopySettings(srcPackID, dstPackID string) error {
	srcMF, err := m.LoadManifest(srcPackID)
	if err != nil {
		return err
	}
	dstMF, err := m.LoadManifest(dstPackID)
	if err != nil {
		return err
	}
	srcPath := m.ModSettingsPath(srcMF.ID)
	if _, err := os.Stat(srcPath); err != nil {
		return fmt.Errorf("source pack %q has no mod-settings.dat", srcMF.ID)
	}
	dstPath := m.ModSettingsPath(dstMF.ID)
	if existing, err := os.ReadFile(dstPath); err == nil && len(existing) > 0 {
		_ = os.WriteFile(dstPath+".bak", existing, 0o644)
	}
	return copyFile(srcPath, dstPath)
}

// SyncSettingsFromFactorio copies mod-settings.dat (and mod-list.json) from Factorio's live mods/ directory
// back into the specified pack (useful when using link-mode=copy).
func (m *Manager) SyncSettingsFromFactorio(packID string) (synced bool, err error) {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return false, err
	}
	liveModsDir := m.Config.FactorioModsDir()
	if liveModsDir == "" {
		return false, nil
	}
	// If liveModsDir is a symlink or Windows junction pointing to this pack already, edits are already live!
	if isLink, err := fsutil.IsLinkOrJunction(liveModsDir); err == nil && isLink {
		return false, nil
	}
	liveSettings := filepath.Join(liveModsDir, "mod-settings.dat")
	if _, err := os.Stat(liveSettings); err == nil {
		if err := copyFile(liveSettings, m.ModSettingsPath(mf.ID)); err != nil {
			return false, err
		}
		synced = true
	}
	return synced, nil
}

// ActivatePack points Factorio's live mods/ directory to this pack's isolated mods/ directory
// (using symlinks on Unix or zero-admin NTFS directory junctions on Windows, safely backing up any
// existing real mods/ directory first, and syncing back mod-settings.dat in copy mode).
func (m *Manager) ActivatePack(packID string) (backupPath string, err error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return "", err
	}
	targetModsDir := m.Config.FactorioModsDir()
	if targetModsDir == "" {
		return "", fmt.Errorf("factorio_data_dir is not configured")
	}
	if err := os.MkdirAll(filepath.Dir(targetModsDir), 0o755); err != nil {
		return "", err
	}

	packModsDir := m.PackModsDir(mf.ID)

	if _, err := os.Lstat(targetModsDir); err == nil {
		isLink, _ := fsutil.IsLinkOrJunction(targetModsDir)
		if isLink {
			if err := fsutil.RemoveLinkOrJunction(targetModsDir); err != nil {
				return "", fmt.Errorf("remove existing mods link/junction: %w", err)
			}
		} else {
			prevManaged := m.Config.ActivePack != "" && m.Config.LinkMode == "copy"
			if prevManaged {
				if m.Config.IsAutoSyncSettingsBack() {
					_, _ = m.SyncSettingsFromFactorio(m.Config.ActivePack)
				}
				if err := os.RemoveAll(targetModsDir); err != nil {
					return "", fmt.Errorf("replace previous copied mods dir: %w", err)
				}
			} else if m.Config.IsAutoBackupOnActivate() {
				backupPath = fmt.Sprintf("%s.fmm-backup-%s", targetModsDir, time.Now().Format("20060102-150405"))
				if err := os.Rename(targetModsDir, backupPath); err != nil {
					return "", fmt.Errorf("backup existing Factorio mods dir: %w", err)
				}
			} else {
				if err := os.RemoveAll(targetModsDir); err != nil {
					return "", fmt.Errorf("remove existing Factorio mods dir: %w", err)
				}
			}
		}
	}

	if m.Config.LinkMode == "copy" {
		if err := copyDirPreserveSymlinks(packModsDir, targetModsDir); err != nil {
			return backupPath, fmt.Errorf("copy pack mods to Factorio dir: %w", err)
		}
	} else {
		if err := fsutil.LinkDir(packModsDir, targetModsDir); err != nil {
			return backupPath, fmt.Errorf("link pack mods to Factorio dir: %w", err)
		}
	}

	// Persist ActivePack into mutable <DataDir>/state.json (works even when ~/.config/fmm/config.json is read-only in NixOS!).
	if err := m.Config.SaveActivePack(mf.ID); err != nil {
		return backupPath, err
	}
	return backupPath, nil
}

// LaunchPack starts Factorio with --mod-directory pointing at this pack's isolated mods/ folder.
// If the pack has IsolatedSaves enabled, also passes --config <pack>/instance/config.ini so saves
// are isolated per pack without ever touching ~/.factorio/saves (100% Steam Cloud-safe!).
// Automatically handles NixOS/FHS wrapping (steam-run), Factorio 2.1's #!/bin/bash multi-arch shim,
// Steam AppID environment variables, and custom launch_wrapper commands.
func (m *Manager) LaunchPack(packID string, extraArgs []string) (*exec.Cmd, error) {
	return m.LaunchPackWithWrapper(packID, "", extraArgs)
}

// LaunchPackWithWrapper launches Factorio like LaunchPack, optionally overriding the configured
// launch_wrapper for this single launch (e.g. "auto", "steam", "direct", "steam-run", or custom).
func (m *Manager) LaunchPackWithWrapper(packID, wrapperOverride string, extraArgs []string) (*exec.Cmd, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, len(extraArgs)+4)
	if mf.IsolatedSaves {
		cfgIni, err := m.PrepareIsolatedInstance(mf.ID)
		if err != nil {
			return nil, fmt.Errorf("prepare isolated saves instance: %w", err)
		}
		args = append(args, "--config", cfgIni)
	}
	args = append(args, "--mod-directory", m.PackModsDir(mf.ID))
	if strings.TrimSpace(mf.LaunchArgs) != "" {
		args = append(args, parseCommandTokens(mf.LaunchArgs)...)
	}
	args = append(args, extraArgs...)

	wrapper := m.Config.LaunchWrapper
	if strings.TrimSpace(mf.LaunchWrapper) != "" {
		wrapper = strings.TrimSpace(mf.LaunchWrapper)
	}
	if strings.TrimSpace(wrapperOverride) != "" {
		wrapper = strings.TrimSpace(wrapperOverride)
	}
	factorioBin := strings.TrimSpace(mf.FactorioBinary)
	if factorioBin == "" {
		factorioBin = m.Config.FactorioBinary
	}
	plan, err := ResolveLaunchPlan(factorioBin, args, wrapper)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(plan.Program, plan.Args...)
	prepareCmdProcessGroup(cmd)
	if len(plan.ExtraEnv) > 0 {
		cmd.Env = mergeEnv(os.Environ(), plan.ExtraEnv)
	}

	// Capture stdout/stderr into a dedicated per-pack launch log (<pack>/logs/launch-*.log).
	logFile, logPath, logErr := m.createPackLaunchLog(mf.ID)
	viaLabel := wrapper
	if viaLabel == "" {
		viaLabel = "auto"
	}
	if logErr == nil && logFile != nil {
		_, _ = fmt.Fprintf(logFile, "=== FMM Launch: %s (%s) | %s | via=%s ===\n=== Command: %s %s ===\n\n",
			mf.Name, mf.ID, time.Now().Format(time.RFC3339), viaLabel, plan.Program, strings.Join(plan.Args, " "))
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}

	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_, _ = fmt.Fprintf(logFile, "\n=== Launch failed: %v ===\n", err)
			_ = logFile.Close()
		}
		return nil, err
	}

	startTime := time.Now().UTC()
	pid := cmd.Process.Pid
	mf.LastPlayed = startTime
	_ = m.saveManifest(mf)

	m.runMu.Lock()
	if m.running == nil {
		m.running = make(map[string]*runningProc)
	}
	m.running[mf.ID] = &runningProc{
		info: RunningInstance{
			PackID:    mf.ID,
			PID:       pid,
			StartedAt: startTime,
			Via:       viaLabel,
			LogPath:   logPath,
		},
		cmd: cmd,
	}
	cb := m.onRunEvent
	m.runMu.Unlock()
	if cb != nil {
		cb(mf.ID, true, pid, nil)
	}

	// Reap the child process in the background, record playtime, and finalize the per-pack launch log cleanly.
	packIDCopy := mf.ID
	go func() {
		waitErr := cmd.Wait()
		elapsed := int64(time.Since(startTime).Seconds())

		m.runMu.Lock()
		if cur, ok := m.running[packIDCopy]; ok && cur.cmd == cmd {
			delete(m.running, packIDCopy)
		}
		exitCB := m.onRunEvent
		m.runMu.Unlock()

		if elapsed > 0 {
			if latestMF, lerr := m.LoadManifest(packIDCopy); lerr == nil {
				latestMF.PlaytimeSeconds += elapsed
				latestMF.LastPlayed = startTime
				_ = m.saveManifest(latestMF)
			}
		}

		if logFile != nil {
			if waitErr != nil {
				_, _ = fmt.Fprintf(logFile, "\n=== Process exited with error: %v (%s) ===\n", waitErr, time.Now().Format(time.RFC3339))
			} else {
				_, _ = fmt.Fprintf(logFile, "\n=== Process exited cleanly (%s) ===\n", time.Now().Format(time.RFC3339))
			}
			_ = logFile.Close()
		}
		if exitCB != nil {
			exitCB(packIDCopy, false, pid, waitErr)
		}
	}()
	return cmd, nil
}

func copyFile(src, dst string) error {
	return fsutil.CopyFile(src, dst)
}

func copyDirPreserveSymlinks(src, dst string) error {
	return fsutil.CopyDirPreserveSymlinks(src, dst)
}
