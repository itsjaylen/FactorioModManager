package web

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
)

func newTestServer(t *testing.T) (*Server, *pack.Manager) {
	t.Helper()
	tmp := t.TempDir()
	cfg := &config.Config{
		DataDir:         filepath.Join(tmp, "fmm"),
		FactorioDataDir: filepath.Join(tmp, "factorio"),
		FactorioVersion: "2.0",
		CacheTTLHours:   24,
		LinkMode:        "symlink",
		Concurrency:     4,
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FMM_CONFIG", filepath.Join(tmp, "config.json"))

	cache, err := portal.OpenCache(cfg.CacheDBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cache.Close() })

	svc := portal.NewService(portal.NewClient(), cache, 0)
	mgr := pack.NewManager(cfg, svc)
	return NewServer(mgr), mgr
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, origin string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWebEmbeddedUIAndCoreAPI(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()

	// 1. Embedded index.html
	rec := doJSON(t, h, http.MethodGet, "/", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Factorio ModPack Manager") {
		t.Fatalf("GET / missing embedded UI title")
	}

	// 2. Overview
	rec = doJSON(t, h, http.MethodGet, "/api/overview", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/overview status = %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Create pack
	rec = doJSON(t, h, http.MethodPost, "/api/packs", map[string]any{
		"name":             "Space Web Pack",
		"factorio_version": "2.0",
		"space_age":        true,
		"isolated_saves":   true,
	}, "http://127.0.0.1:4777")
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/packs status = %d: %s", rec.Code, rec.Body.String())
	}
	var created pack.Manifest
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || !created.IsolatedSaves {
		t.Fatalf("unexpected created pack: %+v", created)
	}

	// 4. Get pack details
	rec = doJSON(t, h, http.MethodGet, "/api/packs/"+created.ID, nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/packs/%s status = %d: %s", created.ID, rec.Code, rec.Body.String())
	}

	// 5. Toggle a builtin mod (space-age) + bulk enable/disable
	rec = doJSON(t, h, http.MethodPost, "/api/packs/"+created.ID+"/mods/space-age/toggle", map[string]any{}, "http://localhost:4777")
	if rec.Code != http.StatusOK {
		t.Fatalf("toggle mod status = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodPost, "/api/packs/"+created.ID+"/mods/bulk", map[string]any{
		"action": "enable",
		"mods":   []string{"space-age"},
	}, "http://localhost:4777")
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk enable status = %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Save and apply a toggle preset
	rec = doJSON(t, h, http.MethodPost, "/api/packs/"+created.ID+"/presets", map[string]any{
		"name":        "solo",
		"description": "solo run",
	}, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("save preset status = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodPost, "/api/packs/"+created.ID+"/presets/solo/apply", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("apply preset status = %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Write and read back mod-settings.dat entry
	rec = doJSON(t, h, http.MethodPost, "/api/packs/"+created.ID+"/settings", map[string]any{
		"scope": "startup",
		"name":  "test-web-setting",
		"value": "true",
		"type":  "bool",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("save setting status = %d: %s", rec.Code, rec.Body.String())
	}

	// 8. Dependency graph endpoint
	rec = doJSON(t, h, http.MethodGet, "/api/packs/"+created.ID+"/depgraph", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("depgraph status = %d: %s", rec.Code, rec.Body.String())
	}
	var graph struct {
		Pack  string `json:"pack"`
		Nodes []any  `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &graph); err != nil {
		t.Fatal(err)
	}
	if graph.Pack != created.ID {
		t.Fatalf("depgraph pack = %q, want %q", graph.Pack, created.ID)
	}
}

func TestWebCSRFProtectionBlocksCrossOriginMutations(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Handler()

	rec := doJSON(t, h, http.MethodPost, "/api/packs", map[string]any{
		"name": "Evil Pack",
	}, "https://evil.example")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestWebThumbnailCacheSettingsAndSecurity(t *testing.T) {
	srv, mgr := newTestServer(t)

	// Minimal 1x1 PNG header+bytes so http.DetectContentType identifies image/png
	fakePNG := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	}
	var upstreamHits atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		if r.URL.Path != "/assets/test-mod.thumb.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(fakePNG)
	}))
	defer cdn.Close()
	srv.SetThumbnailBaseURL(cdn.URL)
	h := srv.Handler()

	// 1. SSRF / path traversal rejected
	for _, bad := range []string{"", "/etc/passwd", "/assets/../../etc/passwd", "https://evil.example/a.png"} {
		rec := doJSON(t, h, http.MethodGet, "/api/portal/thumbnail?path="+bad, nil, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad thumbnail path %q, got %d", bad, rec.Code)
		}
	}

	// 2. Cache enabled (default): first request is miss, second is disk hit (upstream called once!)
	rec1 := doJSON(t, h, http.MethodGet, "/api/portal/thumbnail?path=/assets/test-mod.thumb.png", nil, "")
	if rec1.Code != http.StatusOK || rec1.Header().Get("X-FMM-Thumb-Cache") != "miss" {
		t.Fatalf("first fetch = %d cache=%q, want 200 miss", rec1.Code, rec1.Header().Get("X-FMM-Thumb-Cache"))
	}
	if !bytes.Equal(rec1.Body.Bytes(), fakePNG) {
		t.Fatalf("unexpected PNG bytes returned")
	}

	rec2 := doJSON(t, h, http.MethodGet, "/api/portal/thumbnail?path=/assets/test-mod.thumb.png", nil, "")
	if rec2.Code != http.StatusOK || rec2.Header().Get("X-FMM-Thumb-Cache") != "hit" {
		t.Fatalf("second fetch = %d cache=%q, want 200 hit", rec2.Code, rec2.Header().Get("X-FMM-Thumb-Cache"))
	}
	if got := upstreamHits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 upstream fetch, got %d", got)
	}
	if st := srv.thumbs.Stats(); st.Count != 1 {
		t.Fatalf("expected 1 cached thumbnail file, got %d", st.Count)
	}

	// 3. Clear thumbnail cache via API
	recClr := doJSON(t, h, http.MethodPost, "/api/thumbnails/clear", nil, "")
	if recClr.Code != http.StatusOK {
		t.Fatalf("clear thumbnails status = %d: %s", recClr.Code, recClr.Body.String())
	}
	if st := srv.thumbs.Stats(); st.Count != 0 {
		t.Fatalf("expected 0 cached thumbnails after clear, got %d", st.Count)
	}

	// 4. Disable local disk caching (web.cache_thumbnails = false): redirects without writing to disk
	off := false
	mgr.Config.Web.CacheThumbnails = &off
	recOff := doJSON(t, h, http.MethodGet, "/api/portal/thumbnail?path=/assets/test-mod.thumb.png", nil, "")
	if recOff.Code != http.StatusFound || recOff.Header().Get("X-FMM-Thumb-Cache") != "disabled" {
		t.Fatalf("cache disabled = %d header=%q, want 302 disabled", recOff.Code, recOff.Header().Get("X-FMM-Thumb-Cache"))
	}
	if st := srv.thumbs.Stats(); st.Count != 0 {
		t.Fatalf("expected 0 cached files when cache_thumbnails=false, got %d", st.Count)
	}

	// 5. Disable showing thumbnails entirely (web.show_thumbnails = false): returns 204
	mgr.Config.Web.ShowThumbnails = &off
	recNoShow := doJSON(t, h, http.MethodGet, "/api/portal/thumbnail?path=/assets/test-mod.thumb.png", nil, "")
	if recNoShow.Code != http.StatusNoContent {
		t.Fatalf("show_thumbnails=false status = %d, want 204", recNoShow.Code)
	}

	// 6. Verify SQLite GetThumbnails resolves portal catalog thumbnails
	if err := mgr.Portal.Cache.UpsertCatalog(context.Background(), []portal.ModSummary{
		{Name: "cool-mod", Title: "Cool Mod", Thumbnail: "/assets/test-mod.thumb.png"},
	}, "2.0"); err != nil {
		t.Fatal(err)
	}
	gotMap := mgr.Portal.Cache.GetThumbnails(context.Background(), []string{"cool-mod"})
	if gotMap["cool-mod"] != "/assets/test-mod.thumb.png" {
		t.Fatalf("GetThumbnails = %#v, want /assets/test-mod.thumb.png", gotMap)
	}
}

func TestWebCachedModDescriptionAvoidsAPICalls(t *testing.T) {
	srv, mgr := newTestServer(t)
	h := srv.Handler()

	// Seed SQLite cache directly with a full mod description (simulating an already-cached portal mod).
	if err := mgr.Portal.Cache.PutDetail(context.Background(), &portal.ModFull{
		ModSummary: portal.ModSummary{
			Name:      "krastorio2",
			Title:     "Krastorio 2",
			Owner:     "raiguard",
			Summary:   "Major Factorio overhaul.",
			Thumbnail: "/assets/k2.thumb.png",
		},
		Description: "# Krastorio 2\nFull cached description text.",
		Homepage:    "https://mods.factorio.com/mod/Krastorio2",
		Tags:        []string{"overhaul", "logistics"},
	}, true); err != nil {
		t.Fatal(err)
	}

	// Default fetch hits SQLite cache directly without touching the network.
	rec := doJSON(t, h, http.MethodGet, "/api/portal/mods/krastorio2", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/portal/mods/krastorio2 = %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-FMM-Detail-Cache") != "hit" {
		t.Fatalf("expected X-FMM-Detail-Cache=hit, got %q", rec.Header().Get("X-FMM-Detail-Cache"))
	}
	if !strings.Contains(rec.Body.String(), "Full cached description text.") {
		t.Fatalf("missing cached description in response: %s", rec.Body.String())
	}

	// cache_only=true returns 404 cleanly for uncached mods without making any API call.
	recMiss := doJSON(t, h, http.MethodGet, "/api/portal/mods/not-cached-anywhere?cache_only=true", nil, "")
	if recMiss.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for uncached cache_only lookup, got %d", recMiss.Code)
	}
}

func TestWebLocalModZipThumbnailExtractionAndCache(t *testing.T) {
	srv, mgr := newTestServer(t)
	h := srv.Handler()

	mf, err := mgr.CreatePack("thumb-pack", "2.0", "", false)
	if err != nil {
		t.Fatal(err)
	}

	// Build a local mod zip containing info.json and thumbnail.png
	fakePNG := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	}
	zipPath := filepath.Join(mgr.PackModsDir(mf.ID), "local-cool-mod_1.0.0.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	wInfo, _ := zw.Create("local-cool-mod_1.0.0/info.json")
	_, _ = wInfo.Write([]byte(`{"name":"local-cool-mod","version":"1.0.0","title":"Local Cool Mod","author":"dev","factorio_version":"2.0"}`))
	wThumb, _ := zw.Create("local-cool-mod_1.0.0/thumbnail.png")
	_, _ = wThumb.Write(fakePNG)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	// Reconcile so pack.json picks up local-cool-mod
	if _, _, err := mgr.LoadAndReconcile(mf.ID); err != nil {
		t.Fatal(err)
	}

	// 1st request extracts directly from local zip (0 API calls) and caches on disk
	rec1 := doJSON(t, h, http.MethodGet, "/api/mods/local-cool-mod/thumbnail?pack="+mf.ID, nil, "")
	if rec1.Code != http.StatusOK || rec1.Header().Get("X-FMM-Thumb-Cache") != "local" {
		t.Fatalf("first local thumb = %d cache=%q, want 200 local", rec1.Code, rec1.Header().Get("X-FMM-Thumb-Cache"))
	}
	if !bytes.Equal(rec1.Body.Bytes(), fakePNG) {
		t.Fatalf("unexpected PNG bytes from local zip")
	}

	// 2nd request serves straight from disk cache
	rec2 := doJSON(t, h, http.MethodGet, "/api/mods/local-cool-mod/thumbnail?pack="+mf.ID, nil, "")
	if rec2.Code != http.StatusOK || rec2.Header().Get("X-FMM-Thumb-Cache") != "hit" {
		t.Fatalf("second local thumb = %d cache=%q, want 200 hit", rec2.Code, rec2.Header().Get("X-FMM-Thumb-Cache"))
	}
}

func TestWebLaunchPackViaOverride(t *testing.T) {
	srv, mgr := newTestServer(t)
	h := srv.Handler()

	mf, err := mgr.CreatePack("Launch Test", "2.0", "", false)
	if err != nil {
		t.Fatal(err)
	}

	fakeBin := filepath.Join(t.TempDir(), "fake-factorio")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr.Config.FactorioBinary = fakeBin
	mgr.Config.LaunchWrapper = "direct"

	// Empty body uses configured launch_wrapper ("direct")
	rec1 := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/launch", nil, "http://127.0.0.1:4777")
	if rec1.Code != http.StatusOK {
		t.Fatalf("default launch status = %d: %s", rec1.Code, rec1.Body.String())
	}
	var out1 struct {
		PID int    `json:"pid"`
		Via string `json:"via"`
	}
	if err := json.Unmarshal(rec1.Body.Bytes(), &out1); err != nil {
		t.Fatal(err)
	}
	if out1.PID <= 0 || out1.Via != "direct" {
		t.Fatalf("unexpected default launch response: %+v", out1)
	}

	// Explicit via override ("direct")
	rec2 := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/launch", map[string]any{"via": "direct"}, "http://127.0.0.1:4777")
	if rec2.Code != http.StatusOK {
		t.Fatalf("via=direct launch status = %d: %s", rec2.Code, rec2.Body.String())
	}
	var out2 struct {
		PID int    `json:"pid"`
		Via string `json:"via"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &out2); err != nil {
		t.Fatal(err)
	}
	if out2.PID <= 0 || out2.Via != "direct" {
		t.Fatalf("unexpected override launch response: %+v", out2)
	}
}

func TestWebPackIconsNotesLogsAndTheme(t *testing.T) {
	srv, mgr := newTestServer(t)
	h := srv.Handler()

	mf, err := mgr.CreatePack("Prism Pack", "2.1", "", false)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Custom pack icon upload, fetch, and delete
	pngDataURL := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	recIcon := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/icon", map[string]any{"data_url": pngDataURL}, "http://127.0.0.1:4777")
	if recIcon.Code != http.StatusOK {
		t.Fatalf("POST icon status = %d: %s", recIcon.Code, recIcon.Body.String())
	}
	recGetIcon := doJSON(t, h, http.MethodGet, "/api/packs/"+mf.ID+"/icon", nil, "")
	if recGetIcon.Code != http.StatusOK || recGetIcon.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("GET icon status = %d ct=%q", recGetIcon.Code, recGetIcon.Header().Get("Content-Type"))
	}

	// 2. Pack metadata (group + notes)
	recMeta := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/meta", map[string]any{
		"group": "Main",
		"notes": "# Coop Notes\n- Use Space Age",
	}, "http://127.0.0.1:4777")
	if recMeta.Code != http.StatusOK {
		t.Fatalf("POST meta status = %d: %s", recMeta.Code, recMeta.Body.String())
	}
	reloaded, err := mgr.LoadManifest(mf.ID)
	if err != nil || reloaded.Group != "Main" || !strings.Contains(reloaded.Notes, "Coop Notes") {
		t.Fatalf("unexpected reloaded meta: %+v err=%v", reloaded, err)
	}

	// 3. Per-pack separate logs created on launch + read + clear
	fakeBin := filepath.Join(t.TempDir(), "fake-factorio")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\necho '0.000 Factorio test log line'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mgr.Config.FactorioBinary = fakeBin
	mgr.Config.LaunchWrapper = "direct"
	recLaunch := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/launch", nil, "http://127.0.0.1:4777")
	if recLaunch.Code != http.StatusOK {
		t.Fatalf("launch failed: %d %s", recLaunch.Code, recLaunch.Body.String())
	}
	recLogs := doJSON(t, h, http.MethodGet, "/api/packs/"+mf.ID+"/logs", nil, "")
	if recLogs.Code != http.StatusOK || !strings.Contains(recLogs.Body.String(), "launch-") {
		t.Fatalf("expected captured per-pack launch log, got %d: %s", recLogs.Code, recLogs.Body.String())
	}
	recRead := doJSON(t, h, http.MethodGet, "/api/packs/"+mf.ID+"/logs/content", nil, "")
	if recRead.Code != http.StatusOK || !strings.Contains(recRead.Body.String(), "FMM Launch:") {
		t.Fatalf("expected launch header in log content, got %d: %s", recRead.Code, recRead.Body.String())
	}
	recClear := doJSON(t, h, http.MethodDelete, "/api/packs/"+mf.ID+"/logs", nil, "http://127.0.0.1:4777")
	if recClear.Code != http.StatusOK {
		t.Fatalf("DELETE logs failed: %d %s", recClear.Code, recClear.Body.String())
	}

	// 4. Delete pack icon
	recDelIcon := doJSON(t, h, http.MethodDelete, "/api/packs/"+mf.ID+"/icon", nil, "http://127.0.0.1:4777")
	if recDelIcon.Code != http.StatusOK {
		t.Fatalf("DELETE icon failed: %d %s", recDelIcon.Code, recDelIcon.Body.String())
	}

	// 5. Custom theme preset + color overrides via POST /api/config/theme (persists to mutable state.json!)
	recTheme := doJSON(t, h, http.MethodPost, "/api/config/theme", map[string]any{
		"theme": "catppuccin-mocha",
		"theme_colors": map[string]string{
			"accent": "#cba6f7",
		},
	}, "http://127.0.0.1:4777")
	if recTheme.Code != http.StatusOK {
		t.Fatalf("POST theme failed: %d %s", recTheme.Code, recTheme.Body.String())
	}
	if mgr.Config.Web.EffectiveTheme() != "catppuccin-mocha" || mgr.Config.Web.ThemeColors["accent"] != "#cba6f7" {
		t.Fatalf("unexpected theme config: theme=%q colors=%v", mgr.Config.Web.Theme, mgr.Config.Web.ThemeColors)
	}
	// Verify state.json preserves both ActivePack and UITheme across reload
	if err := mgr.Config.SaveActivePack(mf.ID); err != nil {
		t.Fatal(err)
	}
	rawState, err := os.ReadFile(mgr.Config.StateFilePath())
	if err != nil || !strings.Contains(string(rawState), "catppuccin-mocha") || !strings.Contains(string(rawState), mf.ID) {
		t.Fatalf("expected state.json to preserve both theme and active_pack, got: %s (err=%v)", string(rawState), err)
	}
}

func TestWebExportDiffBisectAndInstanceMeta(t *testing.T) {
	srv, mgr := newTestServer(t)
	h := srv.Handler()

	mfA, err := mgr.CreatePack("Pack Alpha", "2.0", "", true)
	if err != nil {
		t.Fatal(err)
	}
	mfB, err := mgr.CreatePack("Pack Beta", "2.1", "", false)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Update per-pack factorio_version, launch_wrapper & launch_args
	recMeta := doJSON(t, h, http.MethodPost, "/api/packs/"+mfA.ID+"/meta", map[string]any{
		"factorio_version": "2.1",
		"launch_wrapper":   "direct",
		"launch_args":      "--verbose",
	}, "http://127.0.0.1:4777")
	if recMeta.Code != http.StatusOK {
		t.Fatalf("POST meta failed: %d %s", recMeta.Code, recMeta.Body.String())
	}
	reloadedA, err := mgr.LoadManifest(mfA.ID)
	if err != nil || reloadedA.FactorioVersion != "2.1" || reloadedA.LaunchWrapper != "direct" || reloadedA.LaunchArgs != "--verbose" {
		t.Fatalf("unexpected updated pack meta: %+v err=%v", reloadedA, err)
	}

	// 2. Export JSON & Bundle ZIP
	outJSON := filepath.Join(t.TempDir(), "alpha.fmmpack.json")
	recExp := doJSON(t, h, http.MethodPost, "/api/packs/"+mfA.ID+"/export", map[string]any{
		"format":   "json",
		"out_path": outJSON,
	}, "http://127.0.0.1:4777")
	if recExp.Code != http.StatusOK {
		t.Fatalf("POST export json failed: %d %s", recExp.Code, recExp.Body.String())
	}
	if _, err := os.Stat(outJSON); err != nil {
		t.Fatalf("expected exported file %s: %v", outJSON, err)
	}

	// 3. Pack-to-Pack Diff
	recDiff := doJSON(t, h, http.MethodGet, "/api/packs/"+mfA.ID+"/diff/"+mfB.ID, nil, "")
	if recDiff.Code != http.StatusOK {
		t.Fatalf("GET pack diff failed: %d %s", recDiff.Code, recDiff.Body.String())
	}

	// 4. List Factorio saves endpoint
	savesDir := filepath.Join(mgr.Config.FactorioDataDir, "saves")
	if err := os.MkdirAll(savesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(savesDir, "coop.zip"), []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	recSaves := doJSON(t, h, http.MethodGet, "/api/factorio/saves?pack="+mfA.ID, nil, "")
	if recSaves.Code != http.StatusOK || !strings.Contains(recSaves.Body.String(), "coop.zip") {
		t.Fatalf("GET factorio saves failed: %d %s", recSaves.Code, recSaves.Body.String())
	}

	// 5. Bisect status (inactive)
	recBisect := doJSON(t, h, http.MethodGet, "/api/packs/"+mfA.ID+"/bisect", nil, "")
	if recBisect.Code != http.StatusOK || !strings.Contains(recBisect.Body.String(), `"active":false`) {
		t.Fatalf("GET bisect status failed: %d %s", recBisect.Code, recBisect.Body.String())
	}
}

func TestWebProcessKillSavesShortcutLocalModAndTags(t *testing.T) {
	srv, mgr := newTestServer(t)
	h := srv.Handler()

	mf, err := mgr.CreatePack("Power Pack", "2.1", "test", false)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Add local mod via base64 .zip upload
	var modBuf bytes.Buffer
	zw := zip.NewWriter(&modBuf)
	fw, err := zw.Create("my-local-mod_1.2.3/info.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(`{"name":"my-local-mod","version":"1.2.3","title":"My Local Mod","author":"Dev","factorio_version":"2.1","dependencies":["base >= 2.0"]}`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	recLocal := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/mods/local", map[string]any{
		"file_name":   "my-local-mod_1.2.3.zip",
		"file_base64": base64.StdEncoding.EncodeToString(modBuf.Bytes()),
	}, "")
	if recLocal.Code != http.StatusOK || !strings.Contains(recLocal.Body.String(), `"my-local-mod"`) {
		t.Fatalf("POST add local mod failed: %d %s", recLocal.Code, recLocal.Body.String())
	}

	// 2. Inspect, backup, and delete saves
	savesDir := filepath.Join(mgr.Config.FactorioDataDir, "saves")
	if err := os.MkdirAll(savesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(savesDir, "factory-1.zip"), []byte("dummy-save"), 0o644); err != nil {
		t.Fatal(err)
	}
	recSaves := doJSON(t, h, http.MethodGet, "/api/packs/"+mf.ID+"/saves", nil, "")
	if recSaves.Code != http.StatusOK || !strings.Contains(recSaves.Body.String(), `"factory-1.zip"`) {
		t.Fatalf("GET pack saves failed: %d %s", recSaves.Code, recSaves.Body.String())
	}
	recBackup := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/saves/backup", map[string]any{
		"name": "factory-1.zip",
	}, "")
	if recBackup.Code != http.StatusOK || !strings.Contains(recBackup.Body.String(), "factory-1-backup-") {
		t.Fatalf("POST backup save failed: %d %s", recBackup.Code, recBackup.Body.String())
	}
	recDelSave := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/saves/delete", map[string]any{
		"name": "factory-1.zip",
	}, "")
	if recDelSave.Code != http.StatusOK {
		t.Fatalf("POST delete save failed: %d %s", recDelSave.Code, recDelSave.Body.String())
	}

	// 3. Create OS desktop shortcut (isolated HOME)
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(fakeHome, ".local", "share"))
	recShortcut := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/shortcut", map[string]any{
		"target": "applications",
	}, "")
	if recShortcut.Code != http.StatusOK {
		t.Fatalf("POST shortcut failed: %d %s", recShortcut.Code, recShortcut.Body.String())
	}
	var scResp struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(recShortcut.Body.Bytes(), &scResp); err != nil || scResp.Path == "" {
		t.Fatalf("invalid shortcut response: %s", recShortcut.Body.String())
	}
	if _, err := os.Stat(scResp.Path); err != nil {
		t.Fatalf("expected shortcut file at %s: %v", scResp.Path, err)
	}

	// 4. Portal tag search (indexed tag + keyword fallback)
	if err := mgr.Portal.Cache.UpsertCatalog(context.Background(), []portal.ModSummary{
		{
			Name:           "cybersyn",
			Title:          "Project Cybersyn",
			Owner:          "Mami",
			Summary:        "Logistics train network manager",
			Category:       "content",
			DownloadsCount: 500000,
		},
		{
			Name:           "custom-tagged",
			Title:          "Opaque Name",
			Owner:          "Dev",
			Summary:        "Something totally unrelated",
			Category:       "utilities",
			Tags:           []string{"planets"},
			DownloadsCount: 100,
		},
	}, "2.1"); err != nil {
		t.Fatal(err)
	}
	recTagTrains := doJSON(t, h, http.MethodGet, "/api/portal/search?tag=trains", nil, "")
	if recTagTrains.Code != http.StatusOK || !strings.Contains(recTagTrains.Body.String(), `"cybersyn"`) {
		t.Fatalf("GET tag=trains failed: %d %s", recTagTrains.Code, recTagTrains.Body.String())
	}
	recTagPlanets := doJSON(t, h, http.MethodGet, "/api/portal/search?tag=planets", nil, "")
	if recTagPlanets.Code != http.StatusOK || !strings.Contains(recTagPlanets.Body.String(), `"custom-tagged"`) {
		t.Fatalf("GET tag=planets failed: %d %s", recTagPlanets.Code, recTagPlanets.Body.String())
	}

	// 5. Per-pack factorio_binary override + live process tracking + KillPack
	if runtime.GOOS != "windows" {
		fakeBin := filepath.Join(t.TempDir(), "fake-factorio")
		if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		recMeta := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/meta", map[string]any{
			"factorio_binary": fakeBin,
		}, "")
		if recMeta.Code != http.StatusOK || !strings.Contains(recMeta.Body.String(), fakeBin) {
			t.Fatalf("POST factorio_binary meta failed: %d %s", recMeta.Code, recMeta.Body.String())
		}

		recLaunch := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/launch", map[string]any{
			"via": "direct",
		}, "")
		if recLaunch.Code != http.StatusOK {
			t.Fatalf("POST launch failed: %d %s", recLaunch.Code, recLaunch.Body.String())
		}
		if _, running := mgr.IsPackRunning(mf.ID); !running {
			t.Fatalf("expected pack %s to be tracked as running", mf.ID)
		}

		recKill := doJSON(t, h, http.MethodPost, "/api/packs/"+mf.ID+"/kill", nil, "")
		if recKill.Code != http.StatusOK {
			t.Fatalf("POST kill failed: %d %s", recKill.Code, recKill.Body.String())
		}

		// Wait briefly for the killed process to be reaped cleanly.
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, running := mgr.IsPackRunning(mf.ID); !running {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if _, running := mgr.IsPackRunning(mf.ID); running {
			t.Fatalf("expected pack %s to stop running after Kill", mf.ID)
		}
		updatedMF, err := mgr.LoadManifest(mf.ID)
		if err != nil {
			t.Fatal(err)
		}
		if updatedMF.LastPlayed.IsZero() {
			t.Fatalf("expected LastPlayed to be recorded after launch")
		}
	}
}
