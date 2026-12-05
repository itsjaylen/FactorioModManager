package pack

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	maxPackIconBytes = 8 * 1024 * 1024 // 8 MiB max custom pack image
	maxRetainedLogs  = 12              // Keep last 12 per-pack launch logs
)

var allowedIconExts = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
	".svg":  "image/svg+xml",
}

// PackLogInfo describes a single log file associated with a modpack.
type PackLogInfo struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Source  string    `json:"source"` // "pack" (captured launch log), "instance" (isolated saves log), or "global"
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
}

// PackLogsDir returns the dedicated logs directory for a modpack (<DataDir>/packs/<id>/logs).
func (m *Manager) PackLogsDir(packID string) string {
	return filepath.Join(m.PackDir(packID), "logs")
}

// PackIconPath returns the absolute path and MIME type of a pack's custom icon if present.
func (m *Manager) PackIconPath(packID string) (string, string, int64) {
	id := SanitizeID(packID)
	dir := m.PackDir(id)
	if mf, err := m.LoadManifest(id); err == nil && mf.IconFile != "" {
		cand := filepath.Join(dir, filepath.Base(mf.IconFile))
		if st, serr := os.Stat(cand); serr == nil && !st.IsDir() {
			ext := strings.ToLower(filepath.Ext(cand))
			if mime, ok := allowedIconExts[ext]; ok {
				return cand, mime, st.ModTime().UnixMilli()
			}
		}
	}
	for _, ext := range []string{".png", ".webp", ".jpg", ".jpeg", ".gif", ".svg"} {
		cand := filepath.Join(dir, "icon"+ext)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand, allowedIconExts[ext], st.ModTime().UnixMilli()
		}
	}
	return "", "", 0
}

// SetPackIcon stores a custom image file inside the pack directory (<pack>/icon.<ext>)
// and updates pack.json so Prism-style pack icons persist across sessions.
func (m *Manager) SetPackIcon(packID string, data []byte, ext string) error {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return fmt.Errorf("image data is empty")
	}
	if len(data) > maxPackIconBytes {
		return fmt.Errorf("image exceeds maximum size of 8 MiB")
	}
	ext = strings.ToLower(strings.TrimSpace(ext))
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if _, ok := allowedIconExts[ext]; !ok {
		return fmt.Errorf("unsupported image format %q (use png, jpg, webp, gif, or svg)", ext)
	}

	dir := m.PackDir(mf.ID)
	// Remove any previous icon.* files before writing the new one.
	for oldExt := range allowedIconExts {
		_ = os.Remove(filepath.Join(dir, "icon"+oldExt))
	}
	fileName := "icon" + ext
	dst := filepath.Join(dir, fileName)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write pack icon: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("save pack icon: %w", err)
	}
	mf.IconFile = fileName
	return m.saveManifest(mf)
}

// ClearPackIcon removes any custom pack icon and resets the pack back to its default emblem.
func (m *Manager) ClearPackIcon(packID string) error {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return err
	}
	dir := m.PackDir(mf.ID)
	for ext := range allowedIconExts {
		_ = os.Remove(filepath.Join(dir, "icon"+ext))
	}
	if mf.IconFile != "" {
		_ = os.Remove(filepath.Join(dir, filepath.Base(mf.IconFile)))
		mf.IconFile = ""
		return m.saveManifest(mf)
	}
	return nil
}

// PackMetaPatch holds optional fields to update on a pack's manifest.
type PackMetaPatch struct {
	Group           *string
	Notes           *string
	Description     *string
	FactorioVersion *string
	FactorioBinary  *string
	LaunchWrapper   *string
	LaunchArgs      *string
}

// UpdatePackMeta updates optional user metadata fields on a pack manifest.
func (m *Manager) UpdatePackMeta(packID string, patch PackMetaPatch) (*Manifest, error) {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return nil, err
	}
	if patch.Group != nil {
		mf.Group = strings.TrimSpace(*patch.Group)
	}
	if patch.Notes != nil {
		mf.Notes = *patch.Notes
	}
	if patch.Description != nil {
		mf.Description = strings.TrimSpace(*patch.Description)
	}
	if patch.FactorioVersion != nil {
		v := strings.TrimSpace(*patch.FactorioVersion)
		if v != "" {
			mf.FactorioVersion = v
		}
	}
	if patch.FactorioBinary != nil {
		mf.FactorioBinary = strings.TrimSpace(*patch.FactorioBinary)
	}
	if patch.LaunchWrapper != nil {
		lw := strings.TrimSpace(*patch.LaunchWrapper)
		if strings.EqualFold(lw, "default") {
			lw = ""
		}
		mf.LaunchWrapper = lw
	}
	if patch.LaunchArgs != nil {
		mf.LaunchArgs = strings.TrimSpace(*patch.LaunchArgs)
	}
	if err := m.saveManifest(mf); err != nil {
		return nil, err
	}
	return mf, nil
}

// createPackLaunchLog opens a fresh timestamped log file in <pack>/logs/ and prunes old logs.
func (m *Manager) createPackLaunchLog(packID string) (*os.File, string, error) {
	dir := m.PackLogsDir(packID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", err
	}
	name := fmt.Sprintf("launch-%s.log", time.Now().Format("20060102-150405"))
	p := filepath.Join(dir, name)
	// Avoid collision if launched twice within the same second.
	if _, err := os.Stat(p); err == nil {
		name = fmt.Sprintf("launch-%s-%d.log", time.Now().Format("20060102-150405"), time.Now().UnixMilli()%1000)
		p = filepath.Join(dir, name)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, "", err
	}
	m.pruneOldPackLogs(packID, maxRetainedLogs)
	return f, p, nil
}

func (m *Manager) pruneOldPackLogs(packID string, keep int) {
	dir := m.PackLogsDir(packID)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= keep {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	var logs []item
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		if fi, err := e.Info(); err == nil {
			logs = append(logs, item{name: e.Name(), mod: fi.ModTime()})
		}
	}
	sort.Slice(logs, func(i, j int) bool { return logs[i].mod.After(logs[j].mod) })
	for i := keep; i < len(logs); i++ {
		_ = os.Remove(filepath.Join(dir, logs[i].name))
	}
}

// ListPackLogs returns all available logs for a pack: dedicated per-pack captured launch logs,
// isolated instance factorio-current.log (if present), and the global Factorio log as fallback.
func (m *Manager) ListPackLogs(packID string) ([]PackLogInfo, error) {
	id := SanitizeID(packID)
	if _, err := m.LoadManifest(id); err != nil {
		return nil, err
	}
	var out []PackLogInfo

	// 1. Per-pack captured launch logs (<pack>/logs/*.log), newest first.
	if entries, err := os.ReadDir(m.PackLogsDir(id)); err == nil {
		var packLogs []PackLogInfo
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".log") {
				continue
			}
			fi, ierr := e.Info()
			if ierr != nil {
				continue
			}
			p := filepath.Join(m.PackLogsDir(id), e.Name())
			packLogs = append(packLogs, PackLogInfo{
				ID:      "pack:" + e.Name(),
				Name:    e.Name(),
				Source:  "pack",
				Path:    p,
				Size:    fi.Size(),
				ModTime: fi.ModTime(),
			})
		}
		sort.Slice(packLogs, func(i, j int) bool { return packLogs[i].ModTime.After(packLogs[j].ModTime) })
		out = append(out, packLogs...)
	}

	// 2. Isolated instance log (<pack>/instance/factorio-current.log).
	instLog := filepath.Join(m.PackInstanceDir(id), "factorio-current.log")
	if fi, err := os.Stat(instLog); err == nil && !fi.IsDir() {
		out = append(out, PackLogInfo{
			ID:      "instance:factorio-current.log",
			Name:    "instance/factorio-current.log",
			Source:  "instance",
			Path:    instLog,
			Size:    fi.Size(),
			ModTime: fi.ModTime(),
		})
	}

	// 3. Global Factorio logs (~/.factorio/factorio-current.log & factorio-previous.log).
	if m.Config.FactorioDataDir != "" {
		for _, fname := range []string{"factorio-current.log", "factorio-previous.log"} {
			p := filepath.Join(m.Config.FactorioDataDir, fname)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				out = append(out, PackLogInfo{
					ID:      "global:" + fname,
					Name:    "global/" + fname,
					Source:  "global",
					Path:    p,
					Size:    fi.Size(),
					ModTime: fi.ModTime(),
				})
			}
		}
	}

	return out, nil
}

// LatestPackLogPath returns the newest per-pack log path (either captured launch log or isolated
// instance log) if one exists and is non-empty.
func (m *Manager) LatestPackLogPath(packID string) string {
	logs, err := m.ListPackLogs(packID)
	if err != nil {
		return ""
	}
	var best PackLogInfo
	for _, l := range logs {
		if l.Source == "global" || l.Size == 0 {
			continue
		}
		if best.Path == "" || l.ModTime.After(best.ModTime) {
			best = l
		}
	}
	return best.Path
}

// ReadPackLog reads up to maxBytes (tail-preserving) of a specific pack log ID.
// If logID is empty, reads the newest available log for the pack.
func (m *Manager) ReadPackLog(packID, logID string, maxBytes int64) (info PackLogInfo, content string, truncated bool, err error) {
	logs, err := m.ListPackLogs(packID)
	if err != nil {
		return info, "", false, err
	}
	if len(logs) == 0 {
		return info, "", false, nil
	}
	if strings.TrimSpace(logID) == "" {
		info = logs[0]
	} else {
		found := false
		for _, l := range logs {
			if l.ID == logID || l.Name == logID {
				info = l
				found = true
				break
			}
		}
		if !found {
			return info, "", false, fmt.Errorf("log %q not found for pack %q", logID, packID)
		}
	}

	f, err := os.Open(info.Path)
	if err != nil {
		return info, "", false, err
	}
	defer f.Close()

	if maxBytes <= 0 {
		maxBytes = 512 * 1024 // 512 KiB tail by default for crisp UI rendering
	}
	st, err := f.Stat()
	if err != nil {
		return info, "", false, err
	}
	info.Size = st.Size()
	info.ModTime = st.ModTime()

	if st.Size() > maxBytes {
		truncated = true
		if _, err := f.Seek(st.Size()-maxBytes, io.SeekStart); err != nil {
			return info, "", false, err
		}
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return info, "", false, err
	}
	text := string(raw)
	if truncated {
		// Trim partial leading line after tail seek
		if idx := strings.IndexByte(text, '\n'); idx >= 0 && idx < 512 {
			text = text[idx+1:]
		}
	}
	return info, text, truncated, nil
}

// ClearPackLogs deletes all captured per-pack launch logs in <pack>/logs/.
func (m *Manager) ClearPackLogs(packID string) (int, error) {
	id := SanitizeID(packID)
	if _, err := m.LoadManifest(id); err != nil {
		return 0, err
	}
	dir := m.PackLogsDir(id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		if os.Remove(filepath.Join(dir, e.Name())) == nil {
			removed++
		}
	}
	return removed, nil
}
