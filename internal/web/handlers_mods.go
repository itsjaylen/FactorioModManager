package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (s *Server) handleToggleMod(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	modName := r.PathValue("mod")
	var body struct {
		Cascade     bool `json:"cascade"`
		WithOrphans bool `json:"with_orphans"`
	}
	_ = decodeJSON(r, &body)

	if body.Cascade || body.WithOrphans {
		res, err := s.mgr.DisableModsCascade(id, []string{modName}, body.WithOrphans)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "cascade": res})
		return
	}
	newState, err := s.mgr.ToggleMod(id, modName)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mod": modName, "enabled": newState})
}

func (s *Server) handlePinMod(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	modName := r.PathValue("mod")
	pinned, err := s.mgr.ToggleModPin(id, modName)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mod": modName, "pinned": pinned})
}

func (s *Server) handleRemoveMod(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	modName := r.PathValue("mod")
	if err := s.mgr.RemoveMod(id, modName); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": modName})
}

func (s *Server) handleWhyMod(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	modName := r.PathValue("mod")
	why, err := s.mgr.WhyMod(id, modName)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	cands, _ := s.mgr.ModRollbackCandidates(id, modName)
	writeJSON(w, http.StatusOK, map[string]any{
		"why":      why,
		"rollback": cands,
	})
}

func (s *Server) handleRollbackMod(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	modName := r.PathValue("mod")
	var body struct {
		Version string `json:"version"`
	}
	_ = decodeJSON(r, &body)
	fromV, toV, err := s.mgr.RollbackMod(id, modName, body.Version)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mod": modName, "from": fromV, "to": toV})
}

func (s *Server) handleInstallMods(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Mods   []string `json:"mods"`
		NoDeps bool     `json:"no_deps"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.Mods) == 0 {
		writeJSONError(w, http.StatusBadRequest, "provide at least one mod name")
		return
	}
	if !s.tryStartJob("Installing " + strings.Join(body.Mods, ", ")) {
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		res, err := s.mgr.InstallMods(context.Background(), id, body.Mods, nil, !body.NoDeps, func(modName string, dl, tot int64) {
			if tot > 0 {
				s.updateJobProgress(int(dl/1024), int(tot/1024), modName)
			}
		})
		if err != nil {
			s.finishJob("error", "Install failed: "+err.Error())
			return
		}
		s.finishJob("success", fmt.Sprintf("Installed %d mod(s) (%d from pool, %d downloaded, %d enabled).",
			len(res.Installed), len(res.FromPool), len(res.Downloaded), len(res.Enabled)))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

func (s *Server) handleBulkMods(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Action string   `json:"action"` // "enable", "disable", "pin", "unpin", "remove"
		Mods   []string `json:"mods"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.Mods) == 0 {
		writeJSONError(w, http.StatusBadRequest, "provide action and at least one mod name")
		return
	}
	switch strings.ToLower(strings.TrimSpace(body.Action)) {
	case "enable":
		changed, err := s.mgr.SetModsEnabled(id, body.Mods, true)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"action": "enable", "changed": changed})
	case "disable":
		changed, err := s.mgr.SetModsEnabled(id, body.Mods, false)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"action": "disable", "changed": changed})
	case "pin", "unpin":
		want := strings.ToLower(strings.TrimSpace(body.Action)) == "pin"
		changed := make([]string, 0, len(body.Mods))
		for _, m := range body.Mods {
			if _, err := s.mgr.SetModPinned(id, m, want); err == nil {
				changed = append(changed, m)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"action": body.Action, "changed": changed})
	case "remove":
		removed := make([]string, 0, len(body.Mods))
		for _, m := range body.Mods {
			if err := s.mgr.RemoveMod(id, m); err == nil {
				removed = append(removed, m)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"action": "remove", "changed": removed})
	default:
		writeJSONError(w, http.StatusBadRequest, "action must be enable, disable, pin, unpin, or remove")
	}
}

func (s *Server) handlePruneOrphans(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Remove bool `json:"remove"`
	}
	_ = decodeJSON(r, &body)
	orphans, err := s.mgr.PruneOrphanMods(id, body.Remove, false)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"orphans": orphans})
}

func (s *Server) handleAddLocalMod(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	defer r.Body.Close()
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 64*1024*1024))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		Path       string `json:"path"`
		Symlink    bool   `json:"symlink"`
		FileName   string `json:"file_name"`
		FileBase64 string `json:"file_base64"`
	}
	if err := json.Unmarshal(rawBody, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	srcPath := expandHomePath(body.Path)
	useSymlink := body.Symlink
	cleanupTmp := ""

	if srcPath == "" && strings.TrimSpace(body.FileBase64) != "" {
		raw, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(body.FileBase64))
		if derr != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid base64 mod archive")
			return
		}
		tmpDir, terr := os.MkdirTemp("", "fmm-localmod-*")
		if terr != nil {
			writeJSONError(w, http.StatusInternalServerError, terr.Error())
			return
		}
		fname := filepath.Base(strings.TrimSpace(body.FileName))
		if fname == "" || fname == "." || fname == "/" {
			fname = "local-mod.zip"
		}
		srcPath = filepath.Join(tmpDir, fname)
		if werr := os.WriteFile(srcPath, raw, 0o600); werr != nil {
			_ = os.RemoveAll(tmpDir)
			writeJSONError(w, http.StatusInternalServerError, werr.Error())
			return
		}
		cleanupTmp = tmpDir
		useSymlink = false
	}
	if cleanupTmp != "" {
		defer os.RemoveAll(cleanupTmp)
	}
	if srcPath == "" {
		writeJSONError(w, http.StatusBadRequest, "provide a local mod .zip upload or path")
		return
	}

	entry, err := s.mgr.AddLocalMod(id, srcPath, useSymlink)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mod": entry})
}
