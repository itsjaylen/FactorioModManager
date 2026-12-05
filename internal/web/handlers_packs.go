package web

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
	"github.com/jaylen/factorio-modpackmanager/internal/resolver"
)

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	packs, err := s.mgr.ListPacks()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	poolStats, _ := s.mgr.Pool.Stats()
	var cacheStats portal.CacheStats
	if s.mgr.Portal != nil && s.mgr.Portal.Cache != nil {
		cacheStats, _ = s.mgr.Portal.Cache.Stats(r.Context())
	}
	running, pid := factorio.IsFactorioRunning()
	runningPacks := s.mgr.RunningInstances()
	if !running && len(runningPacks) > 0 {
		running = true
		for _, inst := range runningPacks {
			pid = inst.PID
			break
		}
	}
	creds := s.mgr.Config.ResolveCredentials()
	oxi := s.mgr.Config.Compression.ResolveOxipng()

	s.mu.Lock()
	job := s.job
	s.mu.Unlock()

	cfgPath, _ := config.ConfigFilePath()
	writeJSON(w, http.StatusOK, map[string]any{
		"active_pack":       s.mgr.Config.ActivePack,
		"factorio_version":  s.mgr.Config.FactorioVersion,
		"factorio_running":  running,
		"factorio_pid":      pid,
		"running_packs":     runningPacks,
		"username":          creds.Username,
		"credentials_src":   creds.Source,
		"link_mode":         s.mgr.Config.LinkMode,
		"compression_mode":  s.mgr.Config.Compression.EffectiveMode(),
		"compression_level": s.mgr.Config.Compression.EffectiveLevel(),
		"oxipng_available":  oxi != "",
		"oxipng_path":       oxi,
		"cold_dedup":        s.mgr.Config.Compression.IsColdDedupEnabled(),
		"web": map[string]any{
			"addr":               s.mgr.Config.Web.EffectiveAddr(),
			"open_browser":       s.mgr.Config.Web.IsOpenBrowser(),
			"cache_thumbnails":   s.mgr.Config.Web.IsCacheThumbnails(),
			"show_thumbnails":    s.mgr.Config.Web.IsShowThumbnails(),
			"thumbnail_cache_mb": s.mgr.Config.Web.EffectiveThumbnailCacheMB(),
			"compact":            s.mgr.Config.Web.IsCompact(),
			"ui_scale":           s.mgr.Config.Web.EffectiveUIScale(),
			"theme":              s.mgr.Config.Web.EffectiveTheme(),
			"theme_colors":       s.mgr.Config.Web.ThemeColors,
			"nix_managed":        s.mgr.Config.IsNixManaged(),
		},
		"desktop": map[string]any{
			"width":                   s.mgr.Config.Desktop.EffectiveWidth(),
			"height":                  s.mgr.Config.Desktop.EffectiveHeight(),
			"start_state":             s.mgr.Config.Desktop.EffectiveStartState(),
			"frameless":               s.mgr.Config.Desktop.IsFrameless(),
			"disable_dmabuf_renderer": s.mgr.Config.Desktop.IsDisableDMABUF(),
			"clear_wayland_hints":     s.mgr.Config.Desktop.IsClearWaylandHints(),
			"debug_inspector":         s.mgr.Config.Desktop.IsDebugInspector(),
		},
		"config": map[string]any{
			"config_path":             cfgPath,
			"state_path":              s.mgr.Config.StateFilePath(),
			"data_dir":                s.mgr.Config.DataDir,
			"factorio_data_dir":       s.mgr.Config.FactorioDataDir,
			"factorio_binary":         s.mgr.Config.FactorioBinary,
			"launch_wrapper":          s.mgr.Config.LaunchWrapper,
			"factorio_version":         s.mgr.Config.FactorioVersion,
			"cache_ttl_hours":          s.mgr.Config.CacheTTLHours,
			"auto_sync_catalog":        s.mgr.Config.IsAutoSyncCatalog(),
			"auto_sync_interval_hours": s.mgr.Config.AutoSyncIntervalHours,
			"link_mode":                s.mgr.Config.LinkMode,
			"concurrency":             s.mgr.Config.WorkerCount(),
			"auto_backup_on_activate": s.mgr.Config.IsAutoBackupOnActivate(),
			"auto_sync_settings_back": s.mgr.Config.IsAutoSyncSettingsBack(),
			"default_space_age":       s.mgr.Config.IsDefaultSpaceAge(),
			"default_isolated_saves":  s.mgr.Config.IsDefaultIsolatedSaves(),
			"default_portal_sort":     s.mgr.Config.DefaultPortalSort,
			"auto_resolve_deps":       s.mgr.Config.IsAutoResolveDeps(),
			"nix_managed":             s.mgr.Config.IsNixManaged(),
			"retention": map[string]any{
				"enabled":                 s.mgr.Config.Retention.IsEnabled(),
				"days":                    s.mgr.Config.Retention.EffectiveDays(),
				"max_versions_per_mod":    s.mgr.Config.Retention.EffectiveMaxVersions(),
				"max_snapshots":           s.mgr.Config.Retention.EffectiveMaxSnapshots(),
				"auto_snapshot_on_update": s.mgr.Config.Retention.IsAutoSnapshotOnUpdate(),
				"auto_prune":              s.mgr.Config.Retention.IsAutoPrune(),
			},
			"compression": map[string]any{
				"enabled":                 s.mgr.Config.Compression.IsEnabled(),
				"mode":                    s.mgr.Config.Compression.EffectiveMode(),
				"level":                   s.mgr.Config.Compression.EffectiveLevel(),
				"min_size_mb":             s.mgr.Config.Compression.EffectiveMinSizeMB(),
				"min_savings_percent":     s.mgr.Config.Compression.EffectiveMinSavingsPercent(),
				"auto_optimize_on_ingest": s.mgr.Config.Compression.IsAutoOptimizeOnIngest(),
				"cold_dedup":              s.mgr.Config.Compression.IsColdDedupEnabled(),
				"auto_cold_dedup":         s.mgr.Config.Compression.IsAutoColdDedup(),
			},
		},
		"thumbnails": s.thumbs.Stats(),
		"packs":      packs,
		"pool":       poolStats,
		"cache":      cacheStats,
		"job":        job,
	})
}

func (s *Server) handleCreatePack(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name          string `json:"name"`
		Version       string `json:"factorio_version"`
		Description   string `json:"description"`
		SpaceAge      *bool  `json:"space_age"`
		IsolatedSaves bool   `json:"isolated_saves"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	sa := s.mgr.Config.IsDefaultSpaceAge()
	if body.SpaceAge != nil {
		sa = *body.SpaceAge
	}
	mf, err := s.mgr.CreatePack(body.Name, body.Version, body.Description, sa)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.IsolatedSaves {
		mf, _ = s.mgr.SetIsolatedSaves(mf.ID, true)
	}
	writeJSON(w, http.StatusCreated, mf)
}

func (s *Server) handleGetPack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	mf, warns, err := s.mgr.LoadAndReconcile(id)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	health := resolver.Check(s.mgr.InstalledForResolver(mf), mf.FactorioVersion)
	tree := pack.BuildDepTreeFromManifest(mf)
	snaps, _ := s.mgr.ListSnapshots(mf.ID)
	presets, _ := s.mgr.ListPresets(mf.ID)
	saves, isolated, _ := s.mgr.ListPackSaves(mf.ID)

	var settings []factorio.SettingEntry
	settingsVer := ""
	if ms, exists, serr := s.mgr.LoadModSettings(mf.ID); serr == nil && exists && ms != nil {
		settings = ms.ListSettings("")
		settingsVer = ms.VersionString()
	}

	type modView struct {
		pack.ModEntry
		Role          string `json:"role"`
		RequiredByCnt int    `json:"required_by_count"`
		DepsCnt       int    `json:"deps_count"`
		Thumbnail     string `json:"thumbnail,omitempty"`
		Summary       string `json:"summary,omitempty"`
		Category      string `json:"category,omitempty"`
	}

	var metaMap map[string]portal.CatalogMeta
	if s.mgr.Portal != nil && s.mgr.Portal.Cache != nil {
		names := make([]string, 0, len(mf.Mods))
		for name, entry := range mf.Mods {
			if entry.Source != pack.SourceBuiltin {
				names = append(names, name)
			}
		}
		metaMap = s.mgr.Portal.Cache.GetCatalogMeta(r.Context(), names)
	}

	showThumbs := s.mgr.Config.Web.IsShowThumbnails()
	mods := make([]modView, 0, len(mf.Mods))
	for _, entry := range mf.Mods {
		role := "builtin"
		reqBy, depCnt := 0, 0
		if entry.Source != pack.SourceBuiltin && entry.Enabled {
			role = tree.ModRole(entry.Name)
			reqBy = len(tree.RequiredBy[entry.Name])
			depCnt = len(tree.NonBuiltinDeps(entry.Name, false))
		}
		cm := metaMap[entry.Name]
		thumb := ""
		if showThumbs {
			thumb = cm.Thumbnail
		}
		mods = append(mods, modView{
			ModEntry:      entry,
			Role:          role,
			RequiredByCnt: reqBy,
			DepsCnt:       depCnt,
			Thumbnail:     thumb,
			Summary:       cm.Summary,
			Category:      cm.Category,
		})
	}
	sort.Slice(mods, func(i, j int) bool {
		bi := mods[i].Source == pack.SourceBuiltin
		bj := mods[j].Source == pack.SourceBuiltin
		if bi != bj {
			return bi
		}
		if mods[i].Enabled != mods[j].Enabled {
			return mods[i].Enabled
		}
		return strings.ToLower(mods[i].Name) < strings.ToLower(mods[j].Name)
	})

	iconPath, _, iconUpdated := s.mgr.PackIconPath(mf.ID)
	var runningInfo *pack.RunningInstance
	if inst, ok := s.mgr.IsPackRunning(mf.ID); ok {
		runningInfo = &inst
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"manifest":        mf,
		"is_active":       s.mgr.Config.ActivePack == mf.ID,
		"running":         runningInfo,
		"has_icon":        iconPath != "",
		"icon_updated_at": iconUpdated,
		"mods":            mods,
		"warnings":  warns,
		"health":    health,
		"dep_summary": map[string]int{
			"enabled":    len(tree.EnabledMods),
			"roots":      len(tree.Roots),
			"standalone": len(tree.Standalone),
			"stray":      len(tree.UnusedLibraries),
			"shared":     len(tree.SharedLibs),
		},
		"stray_libs":       tree.UnusedLibraries,
		"snapshots":        snaps,
		"presets":          presets,
		"settings":         settings,
		"settings_version": settingsVer,
		"isolated_saves":   isolated,
		"saves":            saves,
	})
}

func (s *Server) handleDeletePack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.mgr.DeletePack(id); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleActivatePack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	backup, err := s.mgr.ActivatePack(id)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"active_pack": id, "backup": backup})
}

func (s *Server) handleLaunchPack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Via      string `json:"via"`
		LoadGame string `json:"load_game"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var extraArgs []string
	if lg := strings.TrimSpace(body.LoadGame); lg != "" {
		extraArgs = append(extraArgs, "--load-game", lg)
	}
	cmd, err := s.mgr.LaunchPackWithWrapper(id, body.Via, extraArgs)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	via := strings.TrimSpace(body.Via)
	if via == "" {
		via = strings.TrimSpace(s.mgr.Config.LaunchWrapper)
	}
	if via == "" {
		via = "auto"
	}
	writeJSON(w, http.StatusOK, map[string]any{"pid": cmd.Process.Pid, "via": via})
}

func (s *Server) handleKillPack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.mgr.KillPack(id); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"killed": id})
}

func (s *Server) handleClonePack(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.tryStartJob("Cloning " + id + " -> " + body.Name) {
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		mf, err := s.mgr.ClonePack(id, body.Name)
		if err != nil {
			s.finishJob("error", "Clone failed: "+err.Error())
			return
		}
		s.finishJob("success", fmt.Sprintf("Cloned %q into %q.", id, mf.Name))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

func (s *Server) handleIsolatedSaves(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mf, err := s.mgr.SetIsolatedSaves(id, body.Enabled)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"isolated_saves": mf.IsolatedSaves,
		"saves_dir":      s.mgr.PackSavesDir(mf.ID),
	})
}

func (s *Server) handleFixDeps(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.tryStartJob("Auto-fixing dependencies for " + id) {
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		res, err := s.mgr.FixDependencies(context.Background(), id, func(modName string, dl, tot int64) {
			if tot > 0 {
				s.updateJobProgress(int(dl/1024), int(tot/1024), modName)
			}
		})
		if err != nil {
			s.finishJob("error", "Fix deps failed: "+err.Error())
			return
		}
		s.finishJob("success", fmt.Sprintf("Fixed dependencies: %d installed, %d enabled, %d unresolved.",
			len(res.Installed), len(res.Enabled), len(res.Unresolved)))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

func (s *Server) handleCheckUpdates(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	statuses, err := s.mgr.CheckUpdates(r.Context(), id, true)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"statuses": statuses})
}

func (s *Server) handleApplyUpdates(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.tryStartJob("Updating portal mods for " + id) {
		writeJSONError(w, http.StatusConflict, "another background operation is running")
		return
	}
	go func() {
		_, updated, err := s.mgr.UpdateMods(context.Background(), id, func(modName string, dl, tot int64) {
			if tot > 0 {
				s.updateJobProgress(int(dl/1024), int(tot/1024), modName)
			}
		})
		if err != nil {
			s.finishJob("error", "Update failed: "+err.Error())
			return
		}
		s.finishJob("success", fmt.Sprintf("Updated %d mod(s) (pre-update CoW snapshot saved).", len(updated)))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

func (s *Server) handleDiagnose(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rep, err := s.mgr.DiagnoseLog(id, "")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleDepGraph(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tree, err := s.mgr.BuildDepTree(id)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	enabledSet := make(map[string]bool, len(tree.EnabledMods))
	for _, n := range tree.EnabledMods {
		enabledSet[n] = true
	}

	type node struct {
		ID      string   `json:"id"`
		Title   string   `json:"title"`
		Version string   `json:"version"`
		Role    string   `json:"role"`
		Pinned  bool     `json:"pinned"`
		ReqBy   []string `json:"reqBy"`
		OptBy   []string `json:"optBy"`
		Deps    []string `json:"deps"`
		OptDeps []string `json:"optDeps"`
	}
	type edge struct {
		From     string `json:"from"`
		To       string `json:"to"`
		Optional bool   `json:"optional,omitempty"`
	}

	nodes := make([]node, 0, len(tree.EnabledMods))
	var edges []edge
	for _, name := range tree.EnabledMods {
		mod := tree.Mods[name]
		var reqDeps, optDeps []string
		for _, e := range tree.NonBuiltinDeps(name, true) {
			if !enabledSet[e.Target] {
				continue
			}
			if e.Optional {
				optDeps = append(optDeps, e.Target)
			} else {
				reqDeps = append(reqDeps, e.Target)
			}
			edges = append(edges, edge{From: name, To: e.Target, Optional: e.Optional})
		}
		title := mod.Title
		if title == "" {
			title = name
		}
		nodes = append(nodes, node{
			ID:      name,
			Title:   title,
			Version: mod.Version,
			Role:    tree.ModRole(name),
			Pinned:  mod.Pinned,
			ReqBy:   tree.RequiredBy[name],
			OptBy:   tree.OptionalBy[name],
			Deps:    reqDeps,
			OptDeps: optDeps,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pack":  tree.PackID,
		"nodes": nodes,
		"edges": edges,
	})
}
