package web

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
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
		Group       *string `json:"group"`
		Notes       *string `json:"notes"`
		Description *string `json:"description"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mf, err := s.mgr.UpdatePackMeta(id, body.Group, body.Notes, body.Description)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":          mf.ID,
		"group":       mf.Group,
		"notes":       mf.Notes,
		"description": mf.Description,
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
