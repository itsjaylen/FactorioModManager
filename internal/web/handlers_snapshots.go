package web

import (
	"fmt"
	"net/http"
)

func (s *Server) handleCreateSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Label string `json:"label"`
	}
	_ = decodeJSON(r, &body)
	if !s.tryStartJob("Creating CoW snapshot for " + id) {
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		snap, err := s.mgr.CreateSnapshotWithProgress(id, body.Label, s.updateJobProgress)
		if err != nil {
			s.finishJob("error", "Snapshot failed: "+err.Error())
			return
		}
		s.finishJob("success", fmt.Sprintf("Created snapshot %s (%d mods, %d CoW-cloned files).", snap.ID, snap.ModCount, snap.CoWFiles))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

func (s *Server) handleRestoreSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snapID := r.PathValue("snap")
	if !s.tryStartJob("Restoring snapshot " + snapID) {
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		mf, warns, err := s.mgr.RestoreSnapshotWithProgress(id, snapID, s.updateJobProgress)
		if err != nil {
			s.finishJob("error", "Restore snapshot failed: "+err.Error())
			return
		}
		if len(warns) > 0 {
			s.finishJob("warn", fmt.Sprintf("Restored snapshot %s (%d warnings).", snapID, len(warns)))
			return
		}
		s.finishJob("success", fmt.Sprintf("Restored pack %q to snapshot %s.", mf.Name, snapID))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

func (s *Server) handleDiffSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snapID := r.PathValue("snap")
	rep, err := s.mgr.DiffSnapshot(id, snapID, "")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleDeleteSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snapID := r.PathValue("snap")
	if err := s.mgr.DeleteSnapshot(id, snapID); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": snapID})
}

func (s *Server) handleSavePreset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	p, err := s.mgr.SavePreset(id, body.Name, body.Description)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleApplyPreset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	en, dis, err := s.mgr.ApplyPreset(id, name)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": en, "disabled": dis})
}

func (s *Server) handleDeletePreset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	if err := s.mgr.DeletePreset(id, name); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": name})
}

func (s *Server) handleSetSetting(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Scope string `json:"scope"`
		Name  string `json:"name"`
		Value string `json:"value"`
		Type  string `json:"type"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	ms, _, err := s.mgr.LoadModSettings(id)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Type == "" {
		body.Type = "auto"
	}
	if err := ms.SetSetting(body.Scope, body.Name, body.Value, body.Type); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.mgr.SaveModSettings(id, ms); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": body.Name})
}

func (s *Server) handleDeleteSetting(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Scope string `json:"scope"`
		Name  string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	ms, exists, err := s.mgr.LoadModSettings(id)
	if err != nil || !exists {
		writeJSONError(w, http.StatusNotFound, "mod-settings.dat not found")
		return
	}
	if !ms.DeleteSetting(body.Scope, body.Name) {
		writeJSONError(w, http.StatusNotFound, "setting not found")
		return
	}
	if err := s.mgr.SaveModSettings(id, ms); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": body.Name})
}
