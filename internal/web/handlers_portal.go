package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
)

func (s *Server) handlePortalSearch(w http.ResponseWriter, r *http.Request) {
	if s.mgr.Portal == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "portal service unavailable")
		return
	}
	q := r.URL.Query()
	sortBy := q.Get("sort")
	if sortBy == "" {
		sortBy = s.mgr.Config.DefaultPortalSort
	}
	mods, total, err := s.mgr.Portal.Search(r.Context(), portal.SearchOptions{
		Query:           q.Get("q"),
		Category:        q.Get("category"),
		Tag:             q.Get("tag"),
		FactorioVersion: q.Get("version"),
		SortBy:          sortBy,
		Limit:           80,
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mods": mods, "total": total})
}

func (s *Server) handlePortalSync(w http.ResponseWriter, r *http.Request) {
	if s.mgr.Portal == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "portal service unavailable")
		return
	}
	var body struct {
		Version string `json:"version"`
		Force   bool   `json:"force"`
	}
	_ = decodeJSON(r, &body)
	ver := body.Version
	if ver == "" {
		ver = s.mgr.Config.FactorioVersion
	}
	if !s.tryStartJob("Syncing Factorio " + ver + " Mod Portal catalog...") {
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		cnt, _, err := s.mgr.Portal.SyncCatalog(context.Background(), ver, true)
		if err != nil {
			s.finishJob("error", "Portal sync failed: "+err.Error())
			return
		}
		s.finishJob("success", fmt.Sprintf("Cached %d Factorio %s mods in SQLite.", cnt, ver))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

// StartAutoSync runs a non-blocking startup (and optional periodic) check to sync the local
// Mod Portal SQLite catalog when auto_sync_catalog is enabled and the cache is empty or stale.
// When the cache is still within cache_ttl_hours, zero network calls are made.
func (s *Server) StartAutoSync(ctx context.Context) {
	if s.mgr == nil || s.mgr.Config == nil || s.mgr.Portal == nil || s.mgr.Portal.Cache == nil {
		return
	}
	if !s.mgr.Config.IsAutoSyncCatalog() {
		return
	}

	maybeSync := func() {
		if ctx.Err() != nil || !s.mgr.Config.IsAutoSyncCatalog() {
			return
		}
		ver := s.mgr.Config.FactorioVersion
		stats, err := s.mgr.Portal.Cache.Stats(ctx)
		if err == nil && stats.CatalogCount > 0 && !stats.LastCatalogSync.IsZero() &&
			time.Since(stats.LastCatalogSync) < s.mgr.Portal.CacheTTL &&
			(ver == "" || stats.CatalogVersion == ver) {
			return // Cache is fresh -> 0 API calls
		}
		if !s.tryStartJob("Auto-syncing Factorio " + ver + " Mod Portal catalog...") {
			return
		}
		cnt, fetched, serr := s.mgr.Portal.SyncCatalog(ctx, ver, false)
		if serr != nil {
			s.finishJob("warn", "Auto-sync skipped: "+serr.Error())
			return
		}
		if fetched {
			s.finishJob("success", fmt.Sprintf("Auto-synced %d Factorio %s mods into SQLite cache.", cnt, ver))
		} else {
			s.finishJob("info", "")
		}
	}

	go func() {
		// Brief delay so initial UI render / IPC bindings settle first.
		select {
		case <-ctx.Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
		maybeSync()

		interval := s.mgr.Config.EffectiveAutoSyncInterval()
		if interval <= 0 {
			return
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				maybeSync()
			}
		}
	}()
}

// handlePortalModDetail returns full Mod Portal metadata (full Markdown description,
// summary, changelog, tags, homepage, source_url, license) backed by the local SQLite
// `mod_details` cache to avoid repeat Mod Portal API calls.
//
// Query parameters:
//   - cache_only=true: return strictly from local SQLite (never makes a network call)
//   - refresh=true: force-refresh from the Mod Portal API and update the SQLite cache
func (s *Server) handlePortalModDetail(w http.ResponseWriter, r *http.Request) {
	if s.mgr.Portal == nil || s.mgr.Portal.Cache == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "portal service unavailable")
		return
	}
	modName := strings.TrimSpace(r.PathValue("mod"))
	if modName == "" {
		writeJSONError(w, http.StatusBadRequest, "missing mod name")
		return
	}

	q := r.URL.Query()
	cacheOnly := q.Get("cache_only") == "true" || q.Get("cache_only") == "1"
	forceRefresh := q.Get("refresh") == "true" || q.Get("refresh") == "1"

	// Check local SQLite detail cache first so we serve full descriptions permanently
	// without making repeat Mod Portal API calls (unless refresh=true is explicitly passed).
	cached, isFull, notFound, cachedAt, ok, _ := s.mgr.Portal.Cache.GetDetail(r.Context(), modName)
	if !forceRefresh && ok && isFull && !notFound && cached != nil {
		w.Header().Set("X-FMM-Detail-Cache", "hit")
		writeJSON(w, http.StatusOK, map[string]any{
			"mod":       cached,
			"cached":    true,
			"is_full":   true,
			"cached_at": cachedAt,
		})
		return
	}
	if cacheOnly {
		if ok && !notFound && cached != nil {
			w.Header().Set("X-FMM-Detail-Cache", "hit")
			writeJSON(w, http.StatusOK, map[string]any{
				"mod":       cached,
				"cached":    true,
				"is_full":   isFull,
				"cached_at": cachedAt,
			})
			return
		}
		// Fall back to lightweight catalog summary from SQLite if full detail isn't cached yet.
		meta := s.mgr.Portal.Cache.GetCatalogMeta(r.Context(), []string{modName})
		if cm, has := meta[modName]; has {
			w.Header().Set("X-FMM-Detail-Cache", "catalog")
			writeJSON(w, http.StatusOK, map[string]any{
				"mod": &portal.ModFull{
					ModSummary: portal.ModSummary{
						Name:      modName,
						Summary:   cm.Summary,
						Thumbnail: cm.Thumbnail,
						Category:  cm.Category,
					},
				},
				"cached":  true,
				"is_full": false,
			})
			return
		}
		writeJSONError(w, http.StatusNotFound, "mod details not cached locally")
		return
	}

	wasFullHit := ok && isFull && !notFound && !forceRefresh
	full, err := s.mgr.Portal.GetModFull(r.Context(), modName, forceRefresh)
	if err != nil {
		if errors.Is(err, portal.ErrModNotFound) {
			writeJSONError(w, http.StatusNotFound, "mod not found on Factorio Mod Portal (local or unreleased mod)")
			return
		}
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	if wasFullHit {
		w.Header().Set("X-FMM-Detail-Cache", "hit")
	} else {
		w.Header().Set("X-FMM-Detail-Cache", "miss")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mod":     full,
		"cached":  wasFullHit,
		"is_full": true,
	})
}

func (s *Server) handlePortalThumbnail(w http.ResponseWriter, r *http.Request) {
	if !s.mgr.Config.Web.IsShowThumbnails() {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	cleanPath, err := SanitizeThumbnailPath(r.URL.Query().Get("path"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.mgr.Config.Web.IsCacheThumbnails() {
		w.Header().Set("X-FMM-Thumb-Cache", "disabled")
		http.Redirect(w, r, strings.TrimRight(s.thumbs.baseURL, "/")+cleanPath, http.StatusFound)
		return
	}

	data, ct, hit, err := s.thumbs.GetOrFetch(r.Context(), cleanPath)
	if err != nil {
		http.Error(w, "thumbnail unavailable", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=604800")
	if hit {
		w.Header().Set("X-FMM-Thumb-Cache", "hit")
	} else {
		w.Header().Set("X-FMM-Thumb-Cache", "miss")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

var errNoThumbnail = errors.New("no thumbnail available")

// handleModThumbnail resolves and serves a mod's thumbnail image by mod name:
//  1. Local disk thumbnail cache hit (instant, 0 API calls)
//  2. Extract thumbnail.png directly from local installed mod .zip / directory (0 API calls!)
//  3. SQLite mod_details cached path -> Factorio CDN -> save to local disk cache
//  4. Throttled one-time Mod Portal /api/mods/{mod} lookup (cached in SQLite) -> Factorio CDN
func (s *Server) handleModThumbnail(w http.ResponseWriter, r *http.Request) {
	if !s.mgr.Config.Web.IsShowThumbnails() {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	modName := strings.TrimSpace(r.PathValue("mod"))
	if modName == "" || factorio.IsBuiltinMod(modName) {
		http.NotFound(w, r)
		return
	}

	cacheEnabled := s.mgr.Config.Web.IsCacheThumbnails()
	if cacheEnabled {
		if data, ct, negHit, ok := s.thumbs.GetModCached(modName); ok {
			if negHit {
				w.Header().Set("X-FMM-Thumb-Cache", "neg-hit")
				w.Header().Set("Cache-Control", "public, max-age=86400")
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", ct)
			w.Header().Set("Cache-Control", "public, max-age=604800")
			w.Header().Set("X-FMM-Thumb-Cache", "hit")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
	}

	packID := strings.TrimSpace(r.URL.Query().Get("pack"))
	if packID == "" {
		packID = s.mgr.Config.ActivePack
	}

	data, ct, src, err := s.resolveModThumbnail(r.Context(), packID, modName, cacheEnabled)
	if err != nil {
		if errors.Is(err, errNoThumbnail) {
			w.Header().Set("Cache-Control", "public, max-age=86400")
			http.NotFound(w, r)
			return
		}
		http.Error(w, "thumbnail unavailable", http.StatusBadGateway)
		return
	}

	// When disk caching is disabled and the thumbnail comes from CDN, redirect directly.
	if src == "redirect" {
		w.Header().Set("X-FMM-Thumb-Cache", "disabled")
		http.Redirect(w, r, string(data), http.StatusFound)
		return
	}

	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=604800")
	w.Header().Set("X-FMM-Thumb-Cache", src)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) resolveModThumbnail(ctx context.Context, packID, modName string, writeToDisk bool) ([]byte, string, string, error) {
	return s.thumbs.DoModSingleflight(ctx, modName, func(ctx context.Context) ([]byte, string, string, error) {
		// Re-check disk cache inside singleflight
		if writeToDisk {
			if data, ct, negHit, ok := s.thumbs.GetModCached(modName); ok {
				if negHit {
					return nil, "", "neg-hit", errNoThumbnail
				}
				return data, ct, "hit", nil
			}
		}

		// 1. Try local installed mod .zip or unpacked directory first (0 API calls, works offline!)
		if packID != "" {
			if mf, err := s.mgr.LoadManifest(packID); err == nil {
				if entry, ok := mf.Mods[modName]; ok && entry.FileName != "" {
					modPath := filepath.Join(s.mgr.PackModsDir(mf.ID), entry.FileName)
					if data, ct, found := ExtractLocalModThumbnail(modPath, entry.IsDir); found {
						if writeToDisk {
							s.thumbs.PutModCached(modName, data, ct)
						}
						return data, ct, "local", nil
					}
				}
			}
		}

		// 2. Check SQLite mod_details cache for an already-known thumbnail path
		thumbPath := ""
		if s.mgr.Portal != nil && s.mgr.Portal.Cache != nil {
			cached, _, notFound, _, ok, _ := s.mgr.Portal.Cache.GetDetail(ctx, modName)
			if ok && !notFound && cached != nil {
				thumbPath = strings.TrimSpace(cached.Thumbnail)
			} else if !ok {
				// 3. Throttled one-time Mod Portal lookup (cached in SQLite mod_details)
				release, serr := s.thumbs.AcquireAPISlot(ctx)
				if serr != nil {
					return nil, "", "", serr
				}
				modInfo, merr := s.mgr.Portal.GetMod(ctx, modName, false)
				release()
				if merr == nil && modInfo != nil {
					thumbPath = strings.TrimSpace(modInfo.Thumbnail)
				}
			}
		}

		// Factorio uses "/assets/.thumb.png" as its generic empty placeholder
		if thumbPath == "" || thumbPath == "/assets/.thumb.png" {
			if writeToDisk {
				s.thumbs.PutModNegative(modName)
			}
			return nil, "", "", errNoThumbnail
		}

		cleanPath, serr := SanitizeThumbnailPath(thumbPath)
		if serr != nil {
			if writeToDisk {
				s.thumbs.PutModNegative(modName)
			}
			return nil, "", "", errNoThumbnail
		}

		if !writeToDisk {
			return []byte(strings.TrimRight(s.thumbs.baseURL, "/") + cleanPath), "", "redirect", nil
		}

		data, ct, ferr := s.thumbs.FetchFromCDN(ctx, cleanPath)
		if ferr != nil {
			return nil, "", "", ferr
		}
		s.thumbs.PutModCached(modName, data, ct)
		return data, ct, "miss", nil
	})
}

func (s *Server) handleClearThumbnails(w http.ResponseWriter, r *http.Request) {
	removed, freed, err := s.thumbs.Clear()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"removed":     removed,
		"freed_bytes": freed,
	})
}

func (s *Server) handlePrefetchThumbnails(w http.ResponseWriter, r *http.Request) {
	if !s.mgr.Config.Web.IsCacheThumbnails() {
		writeJSONError(w, http.StatusBadRequest, "thumbnail caching is disabled in config (web.cache_thumbnails = false)")
		return
	}
	id := r.PathValue("id")
	mf, err := s.mgr.LoadManifest(id)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	var modNames []string
	for name, entry := range mf.Mods {
		if entry.Source != pack.SourceBuiltin {
			modNames = append(modNames, name)
		}
	}
	sort.Strings(modNames)
	if len(modNames) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"started": false, "message": "No non-builtin mods in this pack."})
		return
	}
	if !s.tryStartJob(fmt.Sprintf("Caching %d mod thumbnails for %s", len(modNames), mf.Name)) {
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		workers := s.mgr.Config.WorkerCount()
		if workers > 6 {
			workers = 6
		}
		if workers < 1 {
			workers = 1
		}
		ch := make(chan string)
		var wg sync.WaitGroup
		var progMu sync.Mutex
		doneCnt, cachedCnt, localCnt, fetchedCnt, missingCnt := 0, 0, 0, 0, 0

		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for name := range ch {
					_, _, src, err := s.resolveModThumbnail(context.Background(), mf.ID, name, true)
					progMu.Lock()
					doneCnt++
					if err != nil {
						missingCnt++
					} else if src == "hit" {
						cachedCnt++
					} else if src == "local" {
						localCnt++
					} else {
						fetchedCnt++
					}
					d := doneCnt
					progMu.Unlock()
					s.updateJobProgress(d, len(modNames), name)
				}
			}()
		}
		for _, name := range modNames {
			ch <- name
		}
		close(ch)
		wg.Wait()
		s.finishJob("success", fmt.Sprintf("Cached pack thumbnails: %d extracted locally, %d downloaded, %d already cached (%d no icon).",
			localCnt, fetchedCnt, cachedCnt, missingCnt))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true, "total": len(modNames)})
}

func (s *Server) handleClearAPICache(w http.ResponseWriter, r *http.Request) {
	if s.mgr.Portal == nil || s.mgr.Portal.Cache == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "portal cache unavailable")
		return
	}
	if err := s.mgr.Portal.Cache.Clear(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": true})
}

func (s *Server) handleUpdateWebConfig(w http.ResponseWriter, r *http.Request) {
	if s.mgr.Config.IsNixManaged() {
		writeJSONError(w, http.StatusConflict, "config.json is managed by Nix (/nix/store) — edit programs.fmm.settings in your NixOS/Home Manager config instead")
		return
	}
	var body struct {
		LaunchWrapper         *string `json:"launch_wrapper"`
		AutoSyncCatalog       *bool   `json:"auto_sync_catalog"`
		AutoSyncIntervalHours *int    `json:"auto_sync_interval_hours"`
		CacheTTLHours         *int    `json:"cache_ttl_hours"`
		CacheThumbnails       *bool   `json:"cache_thumbnails"`
		ShowThumbnails        *bool   `json:"show_thumbnails"`
		ThumbnailCacheMB      *int    `json:"thumbnail_cache_mb"`
		Compact               *bool             `json:"compact"`
		UIScale               *int              `json:"ui_scale"`
		Theme                 *string           `json:"theme"`
		ThemeColors           map[string]string `json:"theme_colors"`
		DesktopWidth          *int              `json:"desktop_width"`
		DesktopHeight         *int    `json:"desktop_height"`
		DesktopStartState     *string `json:"desktop_start_state"`
		DesktopFrameless      *bool   `json:"desktop_frameless"`
		DisableDMABUF         *bool   `json:"disable_dmabuf_renderer"`
		ClearWaylandHints     *bool   `json:"clear_wayland_hints"`
		DebugInspector        *bool   `json:"debug_inspector"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.LaunchWrapper != nil {
		w := strings.TrimSpace(*body.LaunchWrapper)
		if strings.EqualFold(w, "auto") {
			w = ""
		}
		s.mgr.Config.LaunchWrapper = w
	}
	if body.AutoSyncCatalog != nil {
		v := *body.AutoSyncCatalog
		s.mgr.Config.AutoSyncCatalog = &v
	}
	if body.AutoSyncIntervalHours != nil && *body.AutoSyncIntervalHours >= 0 {
		s.mgr.Config.AutoSyncIntervalHours = *body.AutoSyncIntervalHours
	}
	if body.CacheTTLHours != nil && *body.CacheTTLHours > 0 {
		s.mgr.Config.CacheTTLHours = *body.CacheTTLHours
		if s.mgr.Portal != nil {
			s.mgr.Portal.CacheTTL = time.Duration(*body.CacheTTLHours) * time.Hour
		}
	}
	if body.CacheThumbnails != nil {
		v := *body.CacheThumbnails
		s.mgr.Config.Web.CacheThumbnails = &v
	}
	if body.ShowThumbnails != nil {
		v := *body.ShowThumbnails
		s.mgr.Config.Web.ShowThumbnails = &v
	}
	if body.ThumbnailCacheMB != nil && *body.ThumbnailCacheMB > 0 {
		s.mgr.Config.Web.ThumbnailCacheMB = *body.ThumbnailCacheMB
		s.thumbs.maxBytes = s.mgr.Config.Web.EffectiveThumbnailCacheBytes()
	}
	if body.Compact != nil {
		v := *body.Compact
		s.mgr.Config.Web.Compact = &v
	}
	if body.UIScale != nil && *body.UIScale >= 75 && *body.UIScale <= 130 {
		s.mgr.Config.Web.UIScale = *body.UIScale
	}
	if body.Theme != nil {
		t := strings.ToLower(strings.TrimSpace(*body.Theme))
		if t == "" {
			t = "prism"
		}
		s.mgr.Config.Web.Theme = t
	}
	if body.ThemeColors != nil {
		cleaned := make(map[string]string, len(body.ThemeColors))
		for k, v := range body.ThemeColors {
			k = strings.ToLower(strings.TrimSpace(k))
			v = strings.TrimSpace(v)
			if k != "" && strings.HasPrefix(v, "#") && (len(v) == 4 || len(v) == 7) {
				cleaned[k] = v
			}
		}
		if len(cleaned) == 0 {
			s.mgr.Config.Web.ThemeColors = nil
		} else {
			s.mgr.Config.Web.ThemeColors = cleaned
		}
	}
	if body.DesktopWidth != nil && *body.DesktopWidth >= 400 {
		s.mgr.Config.Desktop.Width = *body.DesktopWidth
	}
	if body.DesktopHeight != nil && *body.DesktopHeight >= 300 {
		s.mgr.Config.Desktop.Height = *body.DesktopHeight
	}
	if body.DesktopStartState != nil {
		s.mgr.Config.Desktop.StartState = *body.DesktopStartState
		s.mgr.Config.Desktop.StartState = s.mgr.Config.Desktop.EffectiveStartState()
	}
	if body.DesktopFrameless != nil {
		v := *body.DesktopFrameless
		s.mgr.Config.Desktop.Frameless = &v
	}
	if body.DisableDMABUF != nil {
		v := *body.DisableDMABUF
		s.mgr.Config.Desktop.DisableDMABUF = &v
	}
	if body.ClearWaylandHints != nil {
		v := *body.ClearWaylandHints
		s.mgr.Config.Desktop.ClearWaylandHints = &v
	}
	if body.DebugInspector != nil {
		v := *body.DebugInspector
		s.mgr.Config.Desktop.DebugInspector = &v
	}
	if err := s.mgr.Config.Save(); err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cache_thumbnails":   s.mgr.Config.Web.IsCacheThumbnails(),
		"show_thumbnails":    s.mgr.Config.Web.IsShowThumbnails(),
		"thumbnail_cache_mb": s.mgr.Config.Web.EffectiveThumbnailCacheMB(),
		"compact":            s.mgr.Config.Web.IsCompact(),
		"ui_scale":           s.mgr.Config.Web.EffectiveUIScale(),
		"theme":              s.mgr.Config.Web.EffectiveTheme(),
		"theme_colors":       s.mgr.Config.Web.ThemeColors,
	})
}

func (s *Server) handleUpdateTheme(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Theme       string            `json:"theme"`
		ThemeColors map[string]string `json:"theme_colors"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	cleaned := make(map[string]string, len(body.ThemeColors))
	for k, v := range body.ThemeColors {
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if k != "" && strings.HasPrefix(v, "#") && (len(v) == 4 || len(v) == 7) {
			cleaned[k] = v
		}
	}
	if err := s.mgr.Config.SaveUITheme(body.Theme, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// If config.json is writable (non-Nix), keep config.json in sync too.
	if !s.mgr.Config.IsNixManaged() {
		_ = s.mgr.Config.Save()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"theme":        s.mgr.Config.Web.EffectiveTheme(),
		"theme_colors": s.mgr.Config.Web.ThemeColors,
	})
}

func (s *Server) handlePoolOptimize(w http.ResponseWriter, r *http.Request) {
	if !s.tryStartJob("Optimizing & cold-deduping Mod Cache Pool") {
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	opts := s.mgr.DefaultOptimizeOptions()
	go func() {
		sum, err := s.mgr.OptimizePool(opts, s.updateJobProgress)
		if err != nil {
			s.finishJob("error", "Pool optimize failed: "+err.Error())
			return
		}
		s.finishJob("success", fmt.Sprintf("Optimized %d zip(s), cold-deduped %d version(s) — saved %.1f MiB!",
			sum.Optimized, sum.ColdDeduped, float64(sum.BytesSaved())/(1024*1024)))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

func (s *Server) handlePoolPrune(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Force bool `json:"force"`
	}
	_ = decodeJSON(r, &body)
	if !s.tryStartJob("Pruning Mod Cache Pool...") {
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		rem, kept, freed, err := s.mgr.PrunePool(body.Force)
		if err != nil {
			s.finishJob("error", "Pool prune failed: "+err.Error())
			return
		}
		s.finishJob("success", fmt.Sprintf("Pruned %d archive(s) (%.1f MiB freed, %d retained kept).",
			rem, float64(freed)/(1024*1024), kept))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}
