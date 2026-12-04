package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/fsutil"
)

// SaveInfo describes a Factorio save .zip inside a modpack's isolated saves directory.
type SaveInfo struct {
	Name    string
	Path    string
	Size    int64
	ModTime time.Time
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
