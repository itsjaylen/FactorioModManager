package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/pack"
)

//go:embed all:static
var staticFS embed.FS

// Server serves the embedded optional FMM Web UI and localhost REST + SSE API.
type Server struct {
	mgr    *pack.Manager
	mux    *http.ServeMux
	thumbs *ThumbnailCache

	mu          sync.Mutex
	job         JobState
	subscribers map[chan JobState]struct{}
	jobListener func(JobState)
}

// StaticFS returns the embedded built Svelte frontend filesystem rooted at static/.
func StaticFS() fs.FS {
	sub, _ := fs.Sub(staticFS, "static")
	return sub
}

// SetJobListener registers an optional callback notified whenever JobState changes
// (used by the Wails desktop wrapper to push live progress over native IPC events).
func (s *Server) SetJobListener(fn func(JobState)) {
	s.mu.Lock()
	s.jobListener = fn
	s.mu.Unlock()
}

// NewServer constructs an FMM Web UI HTTP handler backed by mgr.
func NewServer(mgr *pack.Manager) *Server {
	s := &Server{
		mgr:         mgr,
		mux:         http.NewServeMux(),
		thumbs:      NewThumbnailCache(mgr.Config.ThumbnailsDir(), mgr.Config.Web.EffectiveThumbnailCacheBytes()),
		subscribers: make(map[chan JobState]struct{}),
	}
	mgr.SetRunEventHandler(func(packID string, running bool, pid int, exitErr error) {
		if running {
			s.emitNotice("info", fmt.Sprintf("Factorio started for %s (PID %d).", packID, pid))
		} else if exitErr != nil {
			s.emitNotice("warn", fmt.Sprintf("Factorio exited for %s (%v).", packID, exitErr))
		} else {
			s.emitNotice("info", fmt.Sprintf("Factorio closed for %s.", packID))
		}
	})
	s.registerRoutes()
	return s
}

// SetThumbnailBaseURL overrides the upstream Mod Portal asset CDN URL (used by tests).
func (s *Server) SetThumbnailBaseURL(baseURL string) {
	if s.thumbs != nil && baseURL != "" {
		s.thumbs.baseURL = baseURL
	}
}

// Handler returns the root http.Handler with localhost Origin/CSRF protection.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Prevent cross-site POST/DELETE from external websites while running on localhost.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if origin := r.Header.Get("Origin"); origin != "" {
				low := strings.ToLower(origin)
				if !strings.HasPrefix(low, "http://127.0.0.1") &&
					!strings.HasPrefix(low, "http://localhost") &&
					!strings.HasPrefix(low, "http://[::1]") &&
					!strings.HasPrefix(low, "wails://") &&
					!strings.HasPrefix(low, "http://wails.localhost") {
					writeJSONError(w, http.StatusForbidden, "cross-origin mutation blocked")
					return
				}
			}
		}
		s.mux.ServeHTTP(w, r)
	})
}

// ListenAndServe starts the web server on addr (default "127.0.0.1:4777") and optionally opens the browser.
func (s *Server) ListenAndServe(ctx context.Context, addr string, openBrowser bool) error {
	if strings.TrimSpace(addr) == "" {
		addr = "127.0.0.1:4777"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	url := "http://" + ln.Addr().String()
	fmt.Printf("FMM Web UI running at %s (press Ctrl+C to stop)\n", url)
	if openBrowser {
		go openInBrowser(url)
	}
	s.StartAutoSync(ctx)

	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func openInBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func (s *Server) registerRoutes() {
	sub, _ := fs.Sub(staticFS, "static")
	fileSrv := http.FileServer(http.FS(sub))

	s.mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			fileSrv.ServeHTTP(w, r)
			return
		}
		data, err := staticFS.ReadFile("static/index.html")
		if err != nil {
			http.Error(w, "missing index.html", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(data)
	})

	// SSE & Overview
	s.mux.HandleFunc("GET /api/events", s.handleEvents)
	s.mux.HandleFunc("GET /api/overview", s.handleOverview)

	// Packs (handlers_packs.go)
	s.mux.HandleFunc("POST /api/packs", s.handleCreatePack)
	s.mux.HandleFunc("GET /api/packs/{id}", s.handleGetPack)
	s.mux.HandleFunc("DELETE /api/packs/{id}", s.handleDeletePack)
	s.mux.HandleFunc("POST /api/packs/{id}/activate", s.handleActivatePack)
	s.mux.HandleFunc("POST /api/packs/{id}/launch", s.handleLaunchPack)
	s.mux.HandleFunc("POST /api/packs/{id}/kill", s.handleKillPack)
	s.mux.HandleFunc("POST /api/packs/{id}/shortcut", s.handleCreateShortcut)
	s.mux.HandleFunc("GET /api/packs/{id}/saves", s.handleInspectPackSaves)
	s.mux.HandleFunc("POST /api/packs/{id}/saves/backup", s.handleBackupPackSave)
	s.mux.HandleFunc("POST /api/packs/{id}/saves/delete", s.handleDeletePackSave)
	s.mux.HandleFunc("POST /api/packs/{id}/clone", s.handleClonePack)
	s.mux.HandleFunc("POST /api/packs/{id}/isolated-saves", s.handleIsolatedSaves)
	s.mux.HandleFunc("POST /api/packs/{id}/fix-deps", s.handleFixDeps)
	s.mux.HandleFunc("GET /api/packs/{id}/updates", s.handleCheckUpdates)
	s.mux.HandleFunc("POST /api/packs/{id}/updates/apply", s.handleApplyUpdates)
	s.mux.HandleFunc("GET /api/packs/{id}/diagnose", s.handleDiagnose)
	s.mux.HandleFunc("GET /api/packs/{id}/depgraph", s.handleDepGraph)
	s.mux.HandleFunc("GET /api/packs/{id}/icon", s.handleGetPackIcon)
	s.mux.HandleFunc("POST /api/packs/{id}/icon", s.handleSetPackIcon)
	s.mux.HandleFunc("DELETE /api/packs/{id}/icon", s.handleDeletePackIcon)
	s.mux.HandleFunc("POST /api/packs/{id}/meta", s.handleUpdatePackMeta)
	s.mux.HandleFunc("GET /api/packs/{id}/logs", s.handleListPackLogs)
	s.mux.HandleFunc("GET /api/packs/{id}/logs/content", s.handleReadPackLog)
	s.mux.HandleFunc("DELETE /api/packs/{id}/logs", s.handleClearPackLogs)
	s.mux.HandleFunc("POST /api/packs/{id}/open-folder", s.handleOpenPackFolder)
	s.mux.HandleFunc("POST /api/open-folder", s.handleOpenGlobalFolder)
	s.mux.HandleFunc("POST /api/packs/{id}/export", s.handleExportPack)
	s.mux.HandleFunc("POST /api/packs/import", s.handleImportPack)
	s.mux.HandleFunc("GET /api/factorio/saves", s.handleListFactorioSaves)
	s.mux.HandleFunc("POST /api/packs/{id}/sync-save", s.handleSyncSave)
	s.mux.HandleFunc("GET /api/packs/{id}/bisect", s.handleBisectStatus)
	s.mux.HandleFunc("POST /api/packs/{id}/bisect/start", s.handleBisectStart)
	s.mux.HandleFunc("POST /api/packs/{id}/bisect/step", s.handleBisectStep)
	s.mux.HandleFunc("POST /api/packs/{id}/bisect/reset", s.handleBisectReset)
	s.mux.HandleFunc("GET /api/packs/{id}/diff/{other}", s.handleDiffPacks)

	// Mods (handlers_mods.go)
	s.mux.HandleFunc("POST /api/packs/{id}/mods/install", s.handleInstallMods)
	s.mux.HandleFunc("POST /api/packs/{id}/mods/local", s.handleAddLocalMod)
	s.mux.HandleFunc("POST /api/packs/{id}/mods/bulk", s.handleBulkMods)
	s.mux.HandleFunc("POST /api/packs/{id}/mods/prune-orphans", s.handlePruneOrphans)
	s.mux.HandleFunc("POST /api/packs/{id}/mods/{mod}/toggle", s.handleToggleMod)
	s.mux.HandleFunc("POST /api/packs/{id}/mods/{mod}/pin", s.handlePinMod)
	s.mux.HandleFunc("DELETE /api/packs/{id}/mods/{mod}", s.handleRemoveMod)
	s.mux.HandleFunc("GET /api/packs/{id}/mods/{mod}/why", s.handleWhyMod)
	s.mux.HandleFunc("POST /api/packs/{id}/mods/{mod}/rollback", s.handleRollbackMod)

	// Snapshots, Presets & Settings (handlers_snapshots.go)
	s.mux.HandleFunc("POST /api/packs/{id}/snapshots", s.handleCreateSnapshot)
	s.mux.HandleFunc("POST /api/packs/{id}/snapshots/{snap}/restore", s.handleRestoreSnapshot)
	s.mux.HandleFunc("GET /api/packs/{id}/snapshots/{snap}/diff", s.handleDiffSnapshot)
	s.mux.HandleFunc("DELETE /api/packs/{id}/snapshots/{snap}", s.handleDeleteSnapshot)
	s.mux.HandleFunc("POST /api/packs/{id}/presets", s.handleSavePreset)
	s.mux.HandleFunc("POST /api/packs/{id}/presets/{name}/apply", s.handleApplyPreset)
	s.mux.HandleFunc("DELETE /api/packs/{id}/presets/{name}", s.handleDeletePreset)
	s.mux.HandleFunc("POST /api/packs/{id}/settings", s.handleSetSetting)
	s.mux.HandleFunc("DELETE /api/packs/{id}/settings", s.handleDeleteSetting)

	// Portal, Cached Descriptions, Thumbnails & Pool (handlers_portal.go)
	s.mux.HandleFunc("GET /api/portal/search", s.handlePortalSearch)
	s.mux.HandleFunc("POST /api/portal/sync", s.handlePortalSync)
	s.mux.HandleFunc("GET /api/portal/mods/{mod}", s.handlePortalModDetail)
	s.mux.HandleFunc("GET /api/portal/thumbnail", s.handlePortalThumbnail)
	s.mux.HandleFunc("GET /api/mods/{mod}/thumbnail", s.handleModThumbnail)
	s.mux.HandleFunc("POST /api/thumbnails/clear", s.handleClearThumbnails)
	s.mux.HandleFunc("POST /api/packs/{id}/thumbnails/prefetch", s.handlePrefetchThumbnails)
	s.mux.HandleFunc("POST /api/cache/clear", s.handleClearAPICache)
	s.mux.HandleFunc("POST /api/config/web", s.handleUpdateWebConfig)
	s.mux.HandleFunc("POST /api/config/theme", s.handleUpdateTheme)
	s.mux.HandleFunc("POST /api/pool/optimize", s.handlePoolOptimize)
	s.mux.HandleFunc("POST /api/pool/prune", s.handlePoolPrune)
}

// --- JSON helpers ---

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	return json.Unmarshal(data, dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
