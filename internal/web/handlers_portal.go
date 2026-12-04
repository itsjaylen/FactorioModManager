package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"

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

	// Check local SQLite detail cache first so we can report cache hit/miss accurately.
	cached, isFull, notFound, cachedAt, ok, _ := s.mgr.Portal.Cache.GetDetail(r.Context(), modName)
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
	if s.mgr.Portal == nil || s.mgr.Portal.Cache == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "portal cache unavailable")
		return
	}
	id := r.PathValue("id")
	mf, err := s.mgr.LoadManifest(id)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	names := make([]string, 0, len(mf.Mods))
	for name, entry := range mf.Mods {
		if entry.Source != pack.SourceBuiltin {
			names = append(names, name)
		}
	}
	thumbMap := s.mgr.Portal.Cache.GetThumbnails(r.Context(), names)
	type jobItem struct {
		mod  string
		path string
	}
	var items []jobItem
	for mod, p := range thumbMap {
		if p != "" {
			items = append(items, jobItem{mod: mod, path: p})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod < items[j].mod })
	if len(items) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"started": false, "message": "No cached portal thumbnails found for this pack (sync the Mod Portal catalog first)."})
		return
	}
	if !s.tryStartJob(fmt.Sprintf("Caching %d mod thumbnails for %s", len(items), mf.Name)) {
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
		ch := make(chan jobItem)
		var wg sync.WaitGroup
		var progMu sync.Mutex
		doneCnt, hits, fetched, failed := 0, 0, 0, 0

		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for it := range ch {
					_, _, hit, err := s.thumbs.GetOrFetch(context.Background(), it.path)
					progMu.Lock()
					doneCnt++
					if err != nil {
						failed++
					} else if hit {
						hits++
					} else {
						fetched++
					}
					d := doneCnt
					progMu.Unlock()
					s.updateJobProgress(d, len(items), it.mod)
				}
			}()
		}
		for _, it := range items {
			ch <- it
		}
		close(ch)
		wg.Wait()
		s.finishJob("success", fmt.Sprintf("Cached pack thumbnails: %d downloaded, %d already cached (%d unavailable).", fetched, hits, failed))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true, "total": len(items)})
}

func (s *Server) handleUpdateWebConfig(w http.ResponseWriter, r *http.Request) {
	if s.mgr.Config.IsNixManaged() {
		writeJSONError(w, http.StatusConflict, "config.json is managed by Nix (/nix/store) — set web.cache_thumbnails / web.show_thumbnails in programs.fmm.settings instead")
		return
	}
	var body struct {
		CacheThumbnails  *bool `json:"cache_thumbnails"`
		ShowThumbnails   *bool `json:"show_thumbnails"`
		ThumbnailCacheMB *int  `json:"thumbnail_cache_mb"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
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
	if err := s.mgr.Config.Save(); err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cache_thumbnails":   s.mgr.Config.Web.IsCacheThumbnails(),
		"show_thumbnails":    s.mgr.Config.Web.IsShowThumbnails(),
		"thumbnail_cache_mb": s.mgr.Config.Web.EffectiveThumbnailCacheMB(),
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
