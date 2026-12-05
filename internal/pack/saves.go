package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/fsutil"
)

// SaveInfo describes a Factorio save .zip inside a modpack's isolated saves directory.
type SaveInfo struct {
	Name    string
	Path    string
	Size    int64
	ModTime time.Time
}

// SaveCompat summarizes how well a save file's embedded mod list matches a modpack.
type SaveCompat struct {
	Parsed          bool     `json:"parsed"`
	ParseError      string   `json:"parse_error,omitempty"`
	FactorioVersion string   `json:"factorio_version,omitempty"`
	SaveModCount    int      `json:"save_mod_count"`
	Compatible      bool     `json:"compatible"`
	Missing         []string `json:"missing,omitempty"`
	Disabled        []string `json:"disabled,omitempty"`
	Extra           []string `json:"extra,omitempty"`
	VersionMismatch []string `json:"version_mismatch,omitempty"`
}

// SaveDetail describes a Factorio save archive with mod-compatibility diagnostics.
type SaveDetail struct {
	Name    string     `json:"name"`
	Path    string     `json:"path"`
	Source  string     `json:"source"` // "isolated" or "global"
	Size    int64      `json:"size"`
	ModTime time.Time  `json:"mod_time"`
	Compat  SaveCompat `json:"compat"`
}

// PackInstanceDir returns the isolated Factorio write-data directory for a pack.
// This directory lives completely outside ~/.factorio/saves so Steam Cloud Sync
// is NEVER interfered with or tricked into deleting saves!
func (m *Manager) PackInstanceDir(packID string) string {
	return filepath.Join(m.PackDir(packID), "instance")
}

// PackSavesDir returns the isolated saves directory for a pack.
func (m *Manager) PackSavesDir(packID string) string {
	return filepath.Join(m.PackInstanceDir(packID), "saves")
}

// PackInstanceConfigPath returns the per-pack Factorio config.ini used when launching
// with isolated saves (--config <path>).
func (m *Manager) PackInstanceConfigPath(packID string) string {
	return filepath.Join(m.PackInstanceDir(packID), "config.ini")
}

// SetIsolatedSaves toggles Steam Cloud-safe per-pack isolated saves on a modpack.
func (m *Manager) SetIsolatedSaves(packID string, enabled bool) (*Manifest, error) {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return nil, err
	}
	mf.IsolatedSaves = enabled
	if enabled {
		if _, err := m.PrepareIsolatedInstance(mf.ID); err != nil {
			return nil, err
		}
	}
	if err := m.saveManifest(mf); err != nil {
		return nil, err
	}
	return mf, nil
}

// PrepareIsolatedInstance sets up <packDir>/instance/{config.ini,saves/} so Factorio
// can be launched with `--config <instance>/config.ini --mod-directory <pack>/mods`.
//
// Steam Cloud safety guarantee:
//   - NEVER modifies, renames, or symlinks Factorio's default saves/ directory.
//   - Steam Cloud continues syncing default saves/ cleanly without false deletions or conflicts.
//   - Copies graphics/keybind/audio preferences from the user's existing Factorio config.ini
//     (if present) and overrides ONLY write-data under [path].
func (m *Manager) PrepareIsolatedInstance(packID string) (string, error) {
	id := SanitizeID(packID)
	instDir := m.PackInstanceDir(id)
	savesDir := m.PackSavesDir(id)
	if err := os.MkdirAll(savesDir, 0o755); err != nil {
		return "", err
	}

	absInst, err := filepath.Abs(instDir)
	if err != nil {
		absInst = instDir
	}
	cfgIniPath := m.PackInstanceConfigPath(id)

	// Start from the user's real Factorio config.ini (if available) so graphics, UI scale,
	// audio, and keybinds carry over into isolated packs seamlessly.
	var baseINI string
	if m.Config.FactorioDataDir != "" {
		realINI := filepath.Join(m.Config.FactorioDataDir, "config", "config.ini")
		if raw, rerr := os.ReadFile(realINI); rerr == nil {
			baseINI = string(raw)
		}
	}
	patched := rewriteFactorioConfigWriteData(baseINI, absInst)
	if err := os.WriteFile(cfgIniPath, []byte(patched), 0o644); err != nil {
		return "", fmt.Errorf("write isolated config.ini: %w", err)
	}

	// Share read-only/login essentials (player-data.json and blueprint library) from FactorioDataDir
	// if not already present inside the isolated instance. We NEVER touch saves/!
	if m.Config.FactorioDataDir != "" {
		for _, name := range []string{"player-data.json", "blueprint-storage.dat", "blueprint-storage-2.dat"} {
			src := filepath.Join(m.Config.FactorioDataDir, name)
			dst := filepath.Join(instDir, name)
			if _, err := os.Lstat(dst); err == nil {
				continue // already linked or customized
			}
			if st, err := os.Stat(src); err == nil && !st.IsDir() {
				// On Unix symlink keeps login token & blueprints live; on Windows fallback to copy without admin rights.
				if runtime.GOOS != "windows" {
					_ = os.Symlink(src, dst)
				} else {
					_ = fsutil.CopyFile(src, dst)
				}
			}
		}
	}

	return cfgIniPath, nil
}

// rewriteFactorioConfigWriteData sets write-data=<writeDataDir> inside the [path] section
// of a Factorio config.ini while preserving all other sections and settings.
func rewriteFactorioConfigWriteData(existingINI, writeDataDir string) string {
	// Factorio expects forward slashes or clean native path; forward slashes work on Linux/macOS/Windows.
	cleanPath := filepath.ToSlash(writeDataDir)
	if strings.TrimSpace(existingINI) == "" {
		return fmt.Sprintf("[path]\nread-data=__PATH__executable__/../../data\nwrite-data=%s\n", cleanPath)
	}

	lines := strings.Split(strings.ReplaceAll(existingINI, "\r\n", "\n"), "\n")
	var out []string
	inPathSection := false
	sawPathSection := false
	wroteWriteData := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if inPathSection && !wroteWriteData {
				out = append(out, "write-data="+cleanPath)
				wroteWriteData = true
			}
			inPathSection = strings.EqualFold(trimmed, "[path]")
			if inPathSection {
				sawPathSection = true
			}
			out = append(out, line)
			continue
		}
		if inPathSection {
			low := strings.ToLower(trimmed)
			if strings.HasPrefix(low, "write-data=") || strings.HasPrefix(low, "write-data =") ||
				strings.HasPrefix(low, "; write-data=") || strings.HasPrefix(low, "# write-data=") {
				if !wroteWriteData {
					out = append(out, "write-data="+cleanPath)
					wroteWriteData = true
				}
				continue
			}
		}
		out = append(out, line)
	}

	if inPathSection && !wroteWriteData {
		out = append(out, "write-data="+cleanPath)
		wroteWriteData = true
	}
	if !sawPathSection {
		header := []string{"[path]", "read-data=__PATH__executable__/../../data", "write-data=" + cleanPath, ""}
		out = append(header, out...)
	}
	return strings.Join(out, "\n")
}

// ListPackSaves returns saves inside a pack's isolated saves directory (or indicates isolated saves are off).
func (m *Manager) ListPackSaves(packID string) (saves []SaveInfo, isolated bool, err error) {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return nil, false, err
	}
	if !mf.IsolatedSaves {
		return nil, false, nil
	}
	dir := m.PackSavesDir(mf.ID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, true, nil
		}
		return nil, true, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		saves = append(saves, SaveInfo{
			Name:    e.Name(),
			Path:    filepath.Join(dir, e.Name()),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
	}
	sort.Slice(saves, func(i, j int) bool {
		return saves[i].ModTime.After(saves[j].ModTime)
	})
	return saves, true, nil
}

// EffectiveSavesDir returns the active saves directory for a pack (isolated saves dir if enabled,
// otherwise global Factorio saves dir) along with source ("isolated" or "global").
func (m *Manager) EffectiveSavesDir(mf *Manifest) (dir string, source string) {
	if mf.IsolatedSaves {
		return m.PackSavesDir(mf.ID), "isolated"
	}
	if m.Config.FactorioDataDir != "" {
		return filepath.Join(m.Config.FactorioDataDir, "saves"), "global"
	}
	return "", "global"
}

// InspectPackSaves lists saves for a pack (isolated if enabled, otherwise global Factorio saves)
// and checks each save's embedded mod list against the pack's currently enabled mods.
func (m *Manager) InspectPackSaves(packID string) (saves []SaveDetail, savesDir string, isolated bool, err error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, "", false, err
	}
	savesDir, source := m.EffectiveSavesDir(mf)
	isolated = mf.IsolatedSaves
	if savesDir == "" {
		return nil, "", isolated, nil
	}
	entries, rerr := os.ReadDir(savesDir)
	if rerr != nil {
		if os.IsNotExist(rerr) {
			return nil, savesDir, isolated, nil
		}
		return nil, savesDir, isolated, rerr
	}

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		p := filepath.Join(savesDir, e.Name())
		saves = append(saves, SaveDetail{
			Name:    e.Name(),
			Path:    p,
			Source:  source,
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
	}
	sort.Slice(saves, func(i, j int) bool {
		return saves[i].ModTime.After(saves[j].ModTime)
	})

	// Inspect mod compatibility for each save (cap at 100 newest to stay snappy).
	limit := len(saves)
	if limit > 100 {
		limit = 100
	}
	for i := 0; i < limit; i++ {
		meta, perr := factorio.ParseSaveMods(saves[i].Path)
		if perr != nil {
			saves[i].Compat = SaveCompat{
				Parsed:     false,
				ParseError: perr.Error(),
			}
			continue
		}
		saves[i].Compat = compareSaveToManifest(meta, mf)
	}
	return saves, savesDir, isolated, nil
}

func compareSaveToManifest(meta *factorio.SaveMetadata, mf *Manifest) SaveCompat {
	c := SaveCompat{
		Parsed:          true,
		FactorioVersion: meta.FactorioVersion.String(),
		SaveModCount:    len(meta.Mods),
	}
	saveMods := make(map[string]string, len(meta.Mods))
	for _, sm := range meta.Mods {
		if sm.Name == "core" {
			continue
		}
		saveMods[sm.Name] = sm.Version
		entry, exists := mf.Mods[sm.Name]
		if !exists {
			c.Missing = append(c.Missing, sm.Name)
			continue
		}
		if !entry.Enabled {
			c.Disabled = append(c.Disabled, sm.Name)
			continue
		}
		// Built-in mods use major.minor in pack manifest vs major.minor.patch in saves; skip strict patch mismatch for builtins.
		if entry.Source != SourceBuiltin && sm.Version != "" && entry.Version != "" && entry.Version != sm.Version {
			c.VersionMismatch = append(c.VersionMismatch, fmt.Sprintf("%s (save %s vs pack %s)", sm.Name, sm.Version, entry.Version))
		}
	}
	for name, entry := range mf.Mods {
		if !entry.Enabled || name == "core" {
			continue
		}
		if _, inSave := saveMods[name]; !inSave {
			c.Extra = append(c.Extra, name)
		}
	}
	sort.Strings(c.Missing)
	sort.Strings(c.Disabled)
	sort.Strings(c.Extra)
	sort.Strings(c.VersionMismatch)
	c.Compatible = len(c.Missing) == 0 && len(c.Disabled) == 0 && len(c.Extra) == 0 && len(c.VersionMismatch) == 0
	return c
}

func resolveSafeSavePath(savesDir, saveName string) (string, error) {
	if savesDir == "" {
		return "", fmt.Errorf("saves directory not configured")
	}
	cleanName := filepath.Base(strings.TrimSpace(saveName))
	if cleanName == "" || cleanName != strings.TrimSpace(saveName) || !strings.HasSuffix(strings.ToLower(cleanName), ".zip") {
		return "", fmt.Errorf("invalid save filename %q", saveName)
	}
	full := filepath.Join(savesDir, cleanName)
	if _, err := os.Stat(full); err != nil {
		return "", fmt.Errorf("save %q not found", cleanName)
	}
	return full, nil
}

// BackupPackSave creates a timestamped copy of a save .zip in the same saves directory.
func (m *Manager) BackupPackSave(packID, saveName string) (string, error) {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return "", err
	}
	savesDir, _ := m.EffectiveSavesDir(mf)
	src, err := resolveSafeSavePath(savesDir, saveName)
	if err != nil {
		return "", err
	}
	stem := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	backupName := fmt.Sprintf("%s-backup-%s.zip", stem, time.Now().Format("20060102-150405"))
	dst := filepath.Join(savesDir, backupName)
	if err := fsutil.CopyFile(src, dst); err != nil {
		return "", fmt.Errorf("backup save: %w", err)
	}
	return dst, nil
}

// DeletePackSave removes a save .zip strictly inside the pack's effective saves directory.
func (m *Manager) DeletePackSave(packID, saveName string) error {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return err
	}
	savesDir, _ := m.EffectiveSavesDir(mf)
	target, err := resolveSafeSavePath(savesDir, saveName)
	if err != nil {
		return err
	}
	return os.Remove(target)
}
