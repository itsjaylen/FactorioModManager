package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/pack"
)

func (s *Server) handleGetPackIcon(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	iconPath, mimeType, _ := s.mgr.PackIconPath(id)
	if iconPath == "" {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(iconPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleSetPackIcon(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	defer r.Body.Close()
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 12*1024*1024))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		DataURL string `json:"data_url"`
	}
	if err := json.Unmarshal(rawBody, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	du := strings.TrimSpace(body.DataURL)
	if !strings.HasPrefix(du, "data:image/") {
		writeJSONError(w, http.StatusBadRequest, "expected data:image/... base64 data URL")
		return
	}
	comma := strings.IndexByte(du, ',')
	if comma < 0 {
		writeJSONError(w, http.StatusBadRequest, "malformed image data URL")
		return
	}
	header := strings.ToLower(du[:comma])
	payload := du[comma+1:]

	ext := ""
	switch {
	case strings.Contains(header, "image/png"):
		ext = ".png"
	case strings.Contains(header, "image/jpeg"), strings.Contains(header, "image/jpg"):
		ext = ".jpg"
	case strings.Contains(header, "image/webp"):
		ext = ".webp"
	case strings.Contains(header, "image/gif"):
		ext = ".gif"
	case strings.Contains(header, "image/svg+xml"):
		ext = ".svg"
	default:
		writeJSONError(w, http.StatusBadRequest, "unsupported image format (use PNG, JPG, WebP, GIF, or SVG)")
		return
	}

	imgBytes, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid base64 image data")
		return
	}
	if err := s.mgr.SetPackIcon(id, imgBytes, ext); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _, updated := s.mgr.PackIconPath(id)
	writeJSON(w, http.StatusOK, map[string]any{
		"has_icon":        true,
		"icon_updated_at": updated,
	})
}

func (s *Server) handleDeletePackIcon(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.mgr.ClearPackIcon(id); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"has_icon": false})
}

func (s *Server) handleUpdatePackMeta(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Group           *string `json:"group"`
		Notes           *string `json:"notes"`
		Description     *string `json:"description"`
		FactorioVersion *string `json:"factorio_version"`
		FactorioBinary  *string `json:"factorio_binary"`
		LaunchWrapper   *string `json:"launch_wrapper"`
		LaunchArgs      *string `json:"launch_args"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mf, err := s.mgr.UpdatePackMeta(id, pack.PackMetaPatch{
		Group:           body.Group,
		Notes:           body.Notes,
		Description:     body.Description,
		FactorioVersion: body.FactorioVersion,
		FactorioBinary:  body.FactorioBinary,
		LaunchWrapper:   body.LaunchWrapper,
		LaunchArgs:      body.LaunchArgs,
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":               mf.ID,
		"group":            mf.Group,
		"notes":            mf.Notes,
		"description":      mf.Description,
		"factorio_version": mf.FactorioVersion,
		"factorio_binary":  mf.FactorioBinary,
		"launch_wrapper":   mf.LaunchWrapper,
		"launch_args":      mf.LaunchArgs,
	})
}

func (s *Server) handleListPackLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	logs, err := s.mgr.ListPackLogs(id)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"logs":     logs,
		"logs_dir": s.mgr.PackLogsDir(id),
	})
}

func (s *Server) handleReadPackLog(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	logID := r.URL.Query().Get("file")
	info, content, truncated, err := s.mgr.ReadPackLog(id, logID, 512*1024)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"log":       info,
		"content":   content,
		"truncated": truncated,
	})
}

func (s *Server) handleClearPackLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	removed, err := s.mgr.ClearPackLogs(id)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

// --- Open Folder ---

func openPathInFileManager(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", dir)
	case "windows":
		cmd = exec.Command("explorer", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

func (s *Server) handleOpenPackFolder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	mf, err := s.mgr.LoadManifest(id)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	var body struct {
		Target string `json:"target"` // "pack", "mods", "logs", "saves"
	}
	_ = decodeJSON(r, &body)

	var dir string
	switch strings.ToLower(strings.TrimSpace(body.Target)) {
	case "mods":
		dir = s.mgr.PackModsDir(mf.ID)
	case "logs":
		dir = s.mgr.PackLogsDir(mf.ID)
	case "saves":
		if mf.IsolatedSaves {
			dir = filepath.Join(s.mgr.PackInstanceDir(mf.ID), "saves")
		} else if s.mgr.Config.FactorioDataDir != "" {
			dir = filepath.Join(s.mgr.Config.FactorioDataDir, "saves")
		} else {
			dir = s.mgr.PackDir(mf.ID)
		}
	default:
		dir = s.mgr.PackDir(mf.ID)
	}
	if err := openPathInFileManager(dir); err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("open folder %s: %v", dir, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"opened": dir})
}

func (s *Server) handleOpenGlobalFolder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target string `json:"target"` // "data", "pool", "packs", "factorio", "thumbnails"
	}
	_ = decodeJSON(r, &body)
	var dir string
	switch strings.ToLower(strings.TrimSpace(body.Target)) {
	case "pool":
		dir = s.mgr.Config.PoolDir()
	case "packs":
		dir = s.mgr.Config.PacksDir()
	case "thumbnails":
		dir = s.mgr.Config.ThumbnailsDir()
	case "factorio":
		dir = s.mgr.Config.FactorioDataDir
	default:
		dir = s.mgr.Config.DataDir
	}
	if dir == "" {
		writeJSONError(w, http.StatusBadRequest, "directory not configured")
		return
	}
	if err := openPathInFileManager(dir); err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("open folder %s: %v", dir, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"opened": dir})
}

// --- Export / Import / Sync-to-Save ---

func defaultExportDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dl := filepath.Join(home, "Downloads")
		if st, serr := os.Stat(dl); serr == nil && st.IsDir() {
			return dl
		}
		return home
	}
	return os.TempDir()
}

func expandHomePath(p string) string {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "~/") || p == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func (s *Server) handleExportPack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	mf, err := s.mgr.LoadManifest(id)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	var body struct {
		Format       string `json:"format"`        // "json" or "bundle"
		IncludeLocal bool   `json:"include_local"` // for bundle zip
		OutPath      string `json:"out_path"`      // optional custom output file path
	}
	_ = decodeJSON(r, &body)

	format := strings.ToLower(strings.TrimSpace(body.Format))
	if format != "bundle" {
		format = "json"
	}
	ext := ".fmmpack.json"
	if format == "bundle" {
		ext = ".fmmpack.zip"
	}

	outPath := expandHomePath(body.OutPath)
	if outPath == "" {
		outPath = filepath.Join(defaultExportDir(), mf.ID+ext)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	if format == "bundle" {
		if err := s.mgr.ExportBundle(mf.ID, outPath, body.IncludeLocal); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		if err := s.mgr.ExportJSON(mf.ID, outPath); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	var sz int64
	if st, serr := os.Stat(outPath); serr == nil {
		sz = st.Size()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":     outPath,
		"filename": filepath.Base(outPath),
		"size":     sz,
		"format":   format,
	})
}

func (s *Server) handleImportPack(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	// Allow up to 64 MiB base64 uploads for saves / bundle zips.
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 64*1024*1024))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		Mode            string `json:"mode"`             // "file" (default) or "dir"
		SrcPath         string `json:"src_path"`         // local file or directory path
		FileName        string `json:"file_name"`        // uploaded file name (when using file_base64)
		FileBase64      string `json:"file_base64"`      // base64-encoded uploaded file
		PackName        string `json:"pack_name"`        // optional name override (required for dir mode)
		FactorioVersion string `json:"factorio_version"` // optional for dir mode
		DownloadPortal  *bool  `json:"download_portal"`  // default true
	}
	if err := json.Unmarshal(rawBody, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	downloadPortal := body.DownloadPortal == nil || *body.DownloadPortal

	if mode == "dir" {
		srcDir := expandHomePath(body.SrcPath)
		if srcDir == "" {
			srcDir = s.mgr.Config.FactorioModsDir()
		}
		packName := strings.TrimSpace(body.PackName)
		if packName == "" {
			packName = "Imported Mods"
		}
		if !s.tryStartJob("Importing mods folder into " + packName) {
			writeJSONError(w, http.StatusConflict, "another background operation is running")
			return
		}
		go func() {
			mf, warns, ierr := s.mgr.ImportModsDirWithProgress(packName, srcDir, strings.TrimSpace(body.FactorioVersion), func(done, total int, item string) {
				s.updateJobProgress(done, total, item)
			})
			if ierr != nil {
				s.finishJob("error", "Import folder failed: "+ierr.Error())
				return
			}
			msg := fmt.Sprintf("Imported %q (%d mods).", mf.Name, len(mf.Mods))
			if len(warns) > 0 {
				msg += fmt.Sprintf(" (%d warnings)", len(warns))
			}
			s.finishJob("success", msg)
		}()
		writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
		return
	}

	// File mode: either a local path or an uploaded base64 file.
	srcPath := expandHomePath(body.SrcPath)
	cleanupTmp := ""
	if srcPath == "" && strings.TrimSpace(body.FileBase64) != "" {
		raw, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(body.FileBase64))
		if derr != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid base64 file payload")
			return
		}
		tmpDir, terr := os.MkdirTemp("", "fmm-import-*")
		if terr != nil {
			writeJSONError(w, http.StatusInternalServerError, terr.Error())
			return
		}
		fname := filepath.Base(strings.TrimSpace(body.FileName))
		if fname == "" || fname == "." || fname == "/" {
			fname = "import.fmmpack.json"
		}
		srcPath = filepath.Join(tmpDir, fname)
		if werr := os.WriteFile(srcPath, raw, 0o600); werr != nil {
			_ = os.RemoveAll(tmpDir)
			writeJSONError(w, http.StatusInternalServerError, werr.Error())
			return
		}
		cleanupTmp = tmpDir
	}
	if srcPath == "" {
		writeJSONError(w, http.StatusBadRequest, "provide a file or local path to import")
		return
	}
	if _, serr := os.Stat(srcPath); serr != nil {
		if cleanupTmp != "" {
			_ = os.RemoveAll(cleanupTmp)
		}
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("source file not accessible: %v", serr))
		return
	}

	if !s.tryStartJob("Importing " + filepath.Base(srcPath)) {
		if cleanupTmp != "" {
			_ = os.RemoveAll(cleanupTmp)
		}
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		if cleanupTmp != "" {
			defer os.RemoveAll(cleanupTmp)
		}
		sum, ierr := s.mgr.ImportPack(context.Background(), srcPath, strings.TrimSpace(body.PackName), downloadPortal, func(modName string, dl, tot int64) {
			if tot > 0 {
				s.updateJobProgress(int(dl/1024), int(tot/1024), modName)
			} else {
				s.updateJobProgress(0, 0, modName)
			}
		})
		if ierr != nil {
			s.finishJob("error", "Import failed: "+ierr.Error())
			return
		}
		s.finishJob("success", fmt.Sprintf("Imported %q (%d mods from %s).", sum.Manifest.Name, len(sum.Manifest.Mods), sum.SourceType))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

func (s *Server) handleListFactorioSaves(w http.ResponseWriter, r *http.Request) {
	type saveOption struct {
		Name    string    `json:"name"`
		Path    string    `json:"path"`
		Source  string    `json:"source"` // "global" or "isolated"
		Size    int64     `json:"size"`
		ModTime time.Time `json:"mod_time"`
	}
	var out []saveOption
	seen := make(map[string]bool)

	scanDir := func(dir, source string) {
		if dir == "" {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
				continue
			}
			p := filepath.Join(dir, e.Name())
			if seen[p] {
				continue
			}
			seen[p] = true
			if fi, ierr := e.Info(); ierr == nil {
				out = append(out, saveOption{
					Name:    e.Name(),
					Path:    p,
					Source:  source,
					Size:    fi.Size(),
					ModTime: fi.ModTime(),
				})
			}
		}
	}

	if packID := strings.TrimSpace(r.URL.Query().Get("pack")); packID != "" {
		scanDir(filepath.Join(s.mgr.PackInstanceDir(packID), "saves"), "isolated")
	}
	if s.mgr.Config.FactorioDataDir != "" {
		scanDir(filepath.Join(s.mgr.Config.FactorioDataDir, "saves"), "global")
	}

	sort.Slice(out, func(i, j int) bool { return out[i].ModTime.After(out[j].ModTime) })
	writeJSON(w, http.StatusOK, map[string]any{"saves": out})
}

func (s *Server) handleSyncSave(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.mgr.LoadManifest(id); err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	defer r.Body.Close()
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 64*1024*1024))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		SavePath        string `json:"save_path"`
		FileName        string `json:"file_name"`
		FileBase64      string `json:"file_base64"`
		ExactVersions   *bool  `json:"exact_versions"`
		DownloadMissing *bool  `json:"download_missing"`
		PinMatched      bool   `json:"pin_matched"`
	}
	if err := json.Unmarshal(rawBody, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	savePath := expandHomePath(body.SavePath)
	cleanupTmp := ""
	if savePath == "" && strings.TrimSpace(body.FileBase64) != "" {
		raw, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(body.FileBase64))
		if derr != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid base64 save file")
			return
		}
		tmpDir, terr := os.MkdirTemp("", "fmm-save-*")
		if terr != nil {
			writeJSONError(w, http.StatusInternalServerError, terr.Error())
			return
		}
		fname := filepath.Base(strings.TrimSpace(body.FileName))
		if fname == "" || !strings.HasSuffix(strings.ToLower(fname), ".zip") {
			fname = "save.zip"
		}
		savePath = filepath.Join(tmpDir, fname)
		if werr := os.WriteFile(savePath, raw, 0o600); werr != nil {
			_ = os.RemoveAll(tmpDir)
			writeJSONError(w, http.StatusInternalServerError, werr.Error())
			return
		}
		cleanupTmp = tmpDir
	}
	if savePath == "" {
		writeJSONError(w, http.StatusBadRequest, "select a Factorio .zip save file to sync with")
		return
	}
	if _, serr := os.Stat(savePath); serr != nil {
		if cleanupTmp != "" {
			_ = os.RemoveAll(cleanupTmp)
		}
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("save file not accessible: %v", serr))
		return
	}

	opts := pack.SyncSaveOptions{
		ExactVersions:   body.ExactVersions == nil || *body.ExactVersions,
		DownloadMissing: body.DownloadMissing == nil || *body.DownloadMissing,
		PinMatched:      body.PinMatched,
	}

	if !s.tryStartJob("Syncing " + id + " to " + filepath.Base(savePath)) {
		if cleanupTmp != "" {
			_ = os.RemoveAll(cleanupTmp)
		}
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		if cleanupTmp != "" {
			defer os.RemoveAll(cleanupTmp)
		}
		res, serr := s.mgr.SyncPackToSave(context.Background(), id, savePath, opts, func(modName string, dl, tot int64) {
			if tot > 0 {
				s.updateJobProgress(int(dl/1024), int(tot/1024), modName)
			} else {
				s.updateJobProgress(0, 0, modName)
			}
		})
		if serr != nil {
			s.finishJob("error", "Sync to save failed: "+serr.Error())
			return
		}
		s.finishJob("success", fmt.Sprintf("Synced to save (%d mods): %d enabled, %d disabled, %d installed, %d version-matched.",
			res.SaveModCount, len(res.Enabled), len(res.Disabled), len(res.Installed), len(res.VersionChanged)))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

// --- Interactive Crash Bisect ---

func (s *Server) handleBisectStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st, err := s.mgr.BisectStatus(id)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active":          st != nil,
		"state":           st,
		"steps_remaining": st.EstimatedStepsRemaining(),
	})
}

func (s *Server) handleBisectStart(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		KeepMods []string `json:"keep_mods"`
	}
	_ = decodeJSON(r, &body)
	st, err := s.mgr.BisectStart(id, body.KeepMods)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active":          true,
		"state":           st,
		"steps_remaining": st.EstimatedStepsRemaining(),
	})
}

func (s *Server) handleBisectStep(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Verdict string `json:"verdict"` // "good" or "bad"
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	st, err := s.mgr.BisectStep(id, body.Verdict)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active":          true,
		"state":           st,
		"steps_remaining": st.EstimatedStepsRemaining(),
	})
}

func (s *Server) handleBisectReset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.mgr.BisectReset(id); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"active": false})
}

// --- Pack-to-Pack Diff ---

func (s *Server) handleDiffPacks(w http.ResponseWriter, r *http.Request) {
	left := r.PathValue("id")
	right := r.PathValue("other")
	rep, err := s.mgr.DiffPacks(left, right)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// --- Desktop Shortcut ---

func (s *Server) handleCreateShortcut(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Target string `json:"target"` // "applications" or "desktop"
	}
	_ = decodeJSON(r, &body)
	res, err := s.mgr.CreatePackShortcut(id, body.Target)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Dedicated Saves Inspector & Actions ---

func (s *Server) handleInspectPackSaves(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	saves, savesDir, isolated, err := s.mgr.InspectPackSaves(id)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"saves":          saves,
		"saves_dir":      savesDir,
		"isolated_saves": isolated,
	})
}

func (s *Server) handleBackupPackSave(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeJSONError(w, http.StatusBadRequest, "provide save name")
		return
	}
	dst, err := s.mgr.BackupPackSave(id, body.Name)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"backup_path": dst,
		"backup_name": filepath.Base(dst),
	})
}

func (s *Server) handleDeletePackSave(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeJSONError(w, http.StatusBadRequest, "provide save name")
		return
	}
	if err := s.mgr.DeletePackSave(id, body.Name); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": body.Name})
}
