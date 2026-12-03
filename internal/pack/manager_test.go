package pack

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
)

func makeModZip(t *testing.T, info map[string]any) ([]byte, string) {
	t.Helper()
	rawInfo, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	folder := info["name"].(string) + "_" + info["version"].(string)
	w, err := zw.Create(folder + "/info.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(rawInfo)
	_ = zw.Close()
	sum := sha1.Sum(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:])
}

func TestPackManagerEndToEndWithNonUploadedLocalMods(t *testing.T) {
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "fmm-data")
	facDataDir := filepath.Join(tmp, "factorio")
	if err := os.MkdirAll(filepath.Join(facDataDir, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Pre-existing file inside ~/.factorio/mods so we can verify safe backup on ActivatePack!
	if err := os.WriteFile(filepath.Join(facDataDir, "mods", "existing.txt"), []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Build two versions of portal mod "flib" (0.14.0 & 0.15.0) and "rate-calc" (depends on flib >= 0.14.0)
	flib14, flib14SHA := makeModZip(t, map[string]any{
		"name": "flib", "version": "0.14.0", "title": "Factorio Library", "author": "raiguard",
		"factorio_version": "2.0", "dependencies": []string{"base >= 2.0"},
	})
	flib15, flib15SHA := makeModZip(t, map[string]any{
		"name": "flib", "version": "0.15.0", "title": "Factorio Library", "author": "raiguard",
		"factorio_version": "2.0", "dependencies": []string{"base >= 2.0"},
	})
	rateZip, rateSHA := makeModZip(t, map[string]any{
		"name": "rate-calc", "version": "1.0.0", "title": "Rate Calc", "author": "raiguard",
		"factorio_version": "2.0", "dependencies": []string{"base >= 2.0", "flib >= 0.14.0"},
	})

	flibLatest := "0.14.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/mods/flib":
			// Real Factorio short endpoint omits dependencies!
			rels := []portal.Release{
				{Version: "0.14.0", FileName: "flib_0.14.0.zip", DownloadURL: "/dl/flib-14", SHA1: flib14SHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.0"}},
			}
			if flibLatest == "0.15.0" {
				rels = append(rels, portal.Release{Version: "0.15.0", FileName: "flib_0.15.0.zip", DownloadURL: "/dl/flib-15", SHA1: flib15SHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.0"}})
			}
			_ = json.NewEncoder(w).Encode(portal.ModSummary{Name: "flib", Title: "Factorio Library", Releases: rels})
		case "/api/mods/flib/full":
			rels := []portal.Release{
				{Version: "0.14.0", FileName: "flib_0.14.0.zip", DownloadURL: "/dl/flib-14", SHA1: flib14SHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.0", Dependencies: []string{"base >= 2.0"}}},
			}
			if flibLatest == "0.15.0" {
				rels = append(rels, portal.Release{Version: "0.15.0", FileName: "flib_0.15.0.zip", DownloadURL: "/dl/flib-15", SHA1: flib15SHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.0", Dependencies: []string{"base >= 2.0"}}})
			}
			_ = json.NewEncoder(w).Encode(portal.ModFull{ModSummary: portal.ModSummary{Name: "flib", Title: "Factorio Library", Releases: rels}})
		case "/api/mods/rate-calc":
			// Short endpoint omits dependencies!
			_ = json.NewEncoder(w).Encode(portal.ModSummary{
				Name: "rate-calc", Title: "Rate Calc",
				Releases: []portal.Release{
					{Version: "1.0.0", FileName: "rate-calc_1.0.0.zip", DownloadURL: "/dl/rate", SHA1: rateSHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.0"}},
				},
			})
		case "/api/mods/rate-calc/full":
			_ = json.NewEncoder(w).Encode(portal.ModFull{ModSummary: portal.ModSummary{
				Name: "rate-calc", Title: "Rate Calc",
				Releases: []portal.Release{
					{Version: "1.0.0", FileName: "rate-calc_1.0.0.zip", DownloadURL: "/dl/rate", SHA1: rateSHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.0", Dependencies: []string{"base >= 2.0", "flib >= 0.14.0"}}},
				},
			}})
		case "/dl/flib-14":
			_, _ = w.Write(flib14)
		case "/dl/flib-15":
			_, _ = w.Write(flib15)
		case "/dl/rate":
			_, _ = w.Write(rateZip)
		default:
			// Any non-uploaded custom mod returns 404!
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		DataDir:         dataDir,
		FactorioDataDir: facDataDir,
		FactorioVersion: "2.0",
		Username:        "testuser",
		Token:           "testtoken",
		CacheTTLHours:   24,
		LinkMode:        "symlink",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	// Point config save path to temp dir so we never touch user's real ~/.config/fmm
	t.Setenv("FMM_CONFIG", filepath.Join(tmp, "config.json"))

	cache, err := portal.OpenCache(cfg.CacheDBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()

	client := portal.NewClient()
	client.BaseURL = srv.URL
	svc := portal.NewService(client, cache, time.Hour)
	mgr := NewManager(cfg, svc)

	ctx := context.Background()

	// 1. Create isolated pack
	mf, err := mgr.CreatePack("My Space Pack", "2.0", "Testing Prism-style packs", true)
	if err != nil {
		t.Fatalf("CreatePack: %v", err)
	}

	// 2. Add a non-uploaded LOCAL unpacked directory mod that depends on a portal mod ("rate-calc")!
	wipDir := filepath.Join(tmp, "my-private-overhaul")
	if err := os.MkdirAll(wipDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wipDir, "info.json"), []byte(`{
		"name": "my-private-overhaul",
		"version": "0.2.0",
		"title": "My Private Overhaul",
		"author": "Jaylen",
		"factorio_version": "2.0",
		"dependencies": ["base >= 2.0", "rate-calc >= 1.0.0", "my-private-lib >= 0.1.0"]
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	localEntry, err := mgr.AddLocalMod(mf.ID, wipDir, false)
	if err != nil {
		t.Fatalf("AddLocalMod(unpacked dir): %v", err)
	}
	if localEntry.Source != SourceLocal || !localEntry.IsDir {
		t.Fatalf("expected local unpacked mod entry, got %+v", localEntry)
	}

	// 3. Also drop a non-uploaded LOCAL .zip directly into the pack's mods/ folder to test auto-reconciliation!
	privLibZip, _ := makeModZip(t, map[string]any{
		"name": "my-private-lib", "version": "0.1.5", "title": "Private Lib", "author": "Jaylen",
		"factorio_version": "2.0", "dependencies": []string{"base >= 2.0"},
	})
	if err := os.WriteFile(filepath.Join(mgr.PackModsDir(mf.ID), "my-private-lib_0.1.5.zip"), privLibZip, 0o644); err != nil {
		t.Fatal(err)
	}

	// CheckPack should reconcile my-private-lib (satisfied!) and flag missing portal dep "rate-calc".
	report, _, err := mgr.CheckPack(mf.ID)
	if err != nil {
		t.Fatalf("CheckPack: %v", err)
	}
	if len(report.Issues) != 1 || report.Issues[0].Target != "rate-calc" {
		t.Fatalf("expected exactly 1 missing dep (rate-calc), got %+v", report.Issues)
	}

	// 4. FixDependencies should install "rate-calc" AND its transitive dep "flib" from portal,
	// while keeping both non-uploaded local mods intact!
	fixRes, err := mgr.FixDependencies(ctx, mf.ID, nil)
	if err != nil {
		t.Fatalf("FixDependencies: %v", err)
	}
	if len(fixRes.Installed) != 2 {
		t.Fatalf("expected 2 installed portal mods (rate-calc, flib), got %+v", fixRes)
	}

	// Re-check pack: should now have ZERO issues!
	report, _, err = mgr.CheckPack(mf.ID)
	if err != nil || len(report.Issues) != 0 {
		t.Fatalf("expected healthy pack after FixDependencies, got issues=%+v err=%v", report.Issues, err)
	}

	// 5. Simulate portal releasing flib 0.15.0 -> UpdateMods should update flib AND safely skip local mods!
	flibLatest = "0.15.0"
	statuses, updated, err := mgr.UpdateMods(ctx, mf.ID, nil)
	if err != nil {
		t.Fatalf("UpdateMods failed (should NEVER break on non-uploaded mods!): %v", err)
	}
	if len(updated) != 1 || updated[0] != "flib: 0.14.0 -> 0.15.0" {
		t.Fatalf("unexpected updates: %+v (statuses: %+v)", updated, statuses)
	}
	localStatusCount := 0
	for _, st := range statuses {
		if st.Status == "local" {
			localStatusCount++
		}
	}
	if localStatusCount != 2 {
		t.Fatalf("expected 2 non-uploaded mods cleanly marked as local, got %d (%+v)", localStatusCount, statuses)
	}

	// 6. Toggle local mod disable/enable and verify mod-list.json stays in lockstep
	enabled, err := mgr.ToggleMod(mf.ID, "my-private-overhaul")
	if err != nil || enabled {
		t.Fatalf("expected ToggleMod to disable my-private-overhaul, got enabled=%v err=%v", enabled, err)
	}
	ml, err := factorio.ReadModList(filepath.Join(mgr.PackModsDir(mf.ID), "mod-list.json"))
	if err != nil {
		t.Fatal(err)
	}
	if ml.EnabledMap()["my-private-overhaul"] {
		t.Fatalf("expected mod-list.json to reflect disabled local mod")
	}

	// 7. Export bundle WITH local mods bundled, then import into a brand new pack!
	bundlePath := filepath.Join(tmp, "shared-pack.fmmpack.zip")
	if err := mgr.ExportBundle(mf.ID, bundlePath, true); err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}
	impSummary, err := mgr.ImportPack(ctx, bundlePath, "Imported Space Pack", true, nil)
	if err != nil {
		t.Fatalf("ImportPack(bundle): %v", err)
	}
	if len(impSummary.Bundled) != 2 {
		t.Fatalf("expected 2 bundled local mods extracted, got %+v", impSummary.Bundled)
	}
	// Verify disabled state of my-private-overhaul was preserved on import!
	impMF, _, err := mgr.LoadAndReconcile(impSummary.Manifest.ID)
	if err != nil {
		t.Fatal(err)
	}
	if impMF.Mods["my-private-overhaul"].Enabled {
		t.Fatalf("expected disabled state preserved on imported pack")
	}
	if !impMF.Mods["flib"].Enabled || impMF.Mods["flib"].Version != "0.15.0" {
		t.Fatalf("expected flib 0.15.0 enabled in imported pack, got %+v", impMF.Mods["flib"])
	}

	// 8. ActivatePack should back up existing ~/.factorio/mods and symlink to pack's mods/
	backupPath, err := mgr.ActivatePack(mf.ID)
	if err != nil {
		t.Fatalf("ActivatePack: %v", err)
	}
	if backupPath == "" {
		t.Fatalf("expected backup path for existing Factorio mods dir")
	}
	if _, err := os.Stat(filepath.Join(backupPath, "existing.txt")); err != nil {
		t.Fatalf("expected original file preserved in backup: %v", err)
	}
	resolvedLink, err := filepath.EvalSymlinks(cfg.FactorioModsDir())
	wantDir, _ := filepath.EvalSymlinks(mgr.PackModsDir(mf.ID))
	if err != nil || resolvedLink != wantDir {
		t.Fatalf("expected link/junction to %s, got %q (err=%v)", wantDir, resolvedLink, err)
	}
}

func TestImportModsDirAutoDetects21AndReusesPoolZeroDownload(t *testing.T) {
	tmp := t.TempDir()
	srcModsDir := filepath.Join(tmp, "existing-factorio-mods")
	if err := os.MkdirAll(srcModsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Two enabled Factorio 2.1 mods and one old disabled 2.0 mod
	modA, modASHA := makeModZip(t, map[string]any{
		"name": "space-helper", "version": "1.2.0", "title": "Space Helper", "author": "Dev",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1"},
	})
	modB, _ := makeModZip(t, map[string]any{
		"name": "belt-turbo", "version": "0.9.0", "title": "Belt Turbo", "author": "Dev",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1"},
	})
	oldMod, _ := makeModZip(t, map[string]any{
		"name": "legacy-mod", "version": "0.1.0", "title": "Legacy", "author": "Dev",
		"factorio_version": "2.0", "dependencies": []string{"base >= 2.0"},
	})
	_ = os.WriteFile(filepath.Join(srcModsDir, "space-helper_1.2.0.zip"), modA, 0o644)
	_ = os.WriteFile(filepath.Join(srcModsDir, "belt-turbo_0.9.0.zip"), modB, 0o644)
	_ = os.WriteFile(filepath.Join(srcModsDir, "legacy-mod_0.1.0.zip"), oldMod, 0o644)
	_ = factorio.WriteModList(filepath.Join(srcModsDir, "mod-list.json"), &factorio.ModList{
		Mods: []factorio.ModListEntry{
			{Name: "base", Enabled: true},
			{Name: "space-helper", Enabled: true},
			{Name: "belt-turbo", Enabled: true},
			{Name: "legacy-mod", Enabled: false},
		},
	})

	// Mock portal where /dl/space-helper FAILS if hit (proving the second pack reuses the Mod Cache Pool with 0 downloads!)
	downloadHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/mods/space-helper", "/api/mods/space-helper/full":
			_ = json.NewEncoder(w).Encode(portal.ModFull{ModSummary: portal.ModSummary{
				Name: "space-helper", Title: "Space Helper",
				Releases: []portal.Release{
					{
						Version: "1.2.0", FileName: "space-helper_1.2.0.zip",
						DownloadURL: "/dl/space-helper", SHA1: modASHA,
						InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1", Dependencies: []string{"base >= 2.1"}},
					},
				},
			}})
		case "/dl/space-helper":
			downloadHits++
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		DataDir:         filepath.Join(tmp, "fmm-data"),
		FactorioDataDir: filepath.Join(tmp, "factorio"),
		FactorioVersion: "2.0", // intentionally 2.0 in config to verify import-dir overrides it from 2.1 mods!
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
	defer cache.Close()

	client := portal.NewClient()
	client.BaseURL = srv.URL
	mgr := NewManager(cfg, portal.NewService(client, cache, time.Hour))

	// 1. Import existing mods dir with empty version -> MUST detect "2.1" from the enabled mods!
	mf, _, err := mgr.ImportModsDir("main", srcModsDir, "")
	if err != nil {
		t.Fatalf("ImportModsDir: %v", err)
	}
	if mf.FactorioVersion != "2.1" {
		t.Fatalf("expected auto-detected FactorioVersion 2.1, got %q", mf.FactorioVersion)
	}
	// Verify pool populated with all 3 zips and pack symlinks to the pool.
	st, err := mgr.Pool.Stats()
	if err != nil || st.Count != 3 {
		t.Fatalf("expected 3 zips in pool, got %+v (err=%v)", st, err)
	}

	// 2. Create a second 2.1 pack and install "space-helper" -> MUST hit Mod Cache Pool with ZERO downloads (even without credentials!).
	mf2, err := mgr.CreatePack("second", "2.1", "", true)
	if err != nil {
		t.Fatal(err)
	}
	instRes, err := mgr.InstallMods(context.Background(), mf2.ID, []string{"space-helper"}, nil, true, nil)
	if err != nil {
		t.Fatalf("InstallMods from pool failed: %v", err)
	}
	if downloadHits != 0 || len(instRes.FromPool) != 1 || len(instRes.Downloaded) != 0 {
		t.Fatalf("expected 1 pool hit and 0 downloads, got hits=%d res=%+v", downloadHits, instRes)
	}

	// 3. Test SetPackVersion
	updatedMF, err := mgr.SetPackVersion(mf2.ID, "2.1.5")
	if err != nil || updatedMF.FactorioVersion != "2.1" {
		t.Fatalf("SetPackVersion failed: mf=%+v err=%v", updatedMF, err)
	}
}

func TestModSettingsIsolationCopyAndCopyModeSyncBack(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{
		DataDir:         filepath.Join(tmp, "fmm-data"),
		FactorioDataDir: filepath.Join(tmp, "factorio"),
		FactorioVersion: "2.1",
		CacheTTLHours:   24,
		LinkMode:        "copy", // specifically test copy-mode sync-back!
		Concurrency:     4,
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FMM_CONFIG", filepath.Join(tmp, "config.json"))

	mgr := NewManager(cfg, nil)
	p1, err := mgr.CreatePack("pack-a", "2.1", "", true)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := mgr.CreatePack("pack-b", "2.1", "", true)
	if err != nil {
		t.Fatal(err)
	}

	// Activate pack-a in copy mode.
	if _, err := mgr.ActivatePack(p1.ID); err != nil {
		t.Fatalf("ActivatePack(pack-a): %v", err)
	}

	// Simulate Factorio writing startup settings into ~/.factorio/mods/mod-settings.dat while playing pack-a!
	liveSettings := factorio.NewModSettingsFile("2.1.0")
	if err := liveSettings.SetSetting(factorio.ScopeStartup, "stack-size-multiplier", "10", "int"); err != nil {
		t.Fatal(err)
	}
	if err := factorio.WriteModSettings(filepath.Join(cfg.FactorioModsDir(), "mod-settings.dat"), liveSettings); err != nil {
		t.Fatal(err)
	}

	// Switch to pack-b -> ActivatePack MUST sync mod-settings.dat back into pack-a first!
	if _, err := mgr.ActivatePack(p2.ID); err != nil {
		t.Fatalf("ActivatePack(pack-b): %v", err)
	}

	// Verify pack-a preserved the in-game startup setting!
	msA, existsA, err := mgr.LoadModSettings(p1.ID)
	if err != nil || !existsA {
		t.Fatalf("expected pack-a to have synced mod-settings.dat, exists=%v err=%v", existsA, err)
	}
	got, ok := msA.GetSetting(factorio.ScopeStartup, "stack-size-multiplier")
	if !ok || got.Value != "10" {
		t.Fatalf("expected synced startup setting 10 in pack-a, got %+v (ok=%v)", got, ok)
	}

	// Verify pack-b is still isolated (does NOT have pack-a's setting).
	_, existsB, err := mgr.LoadModSettings(p2.ID)
	if err != nil || existsB {
		t.Fatalf("expected pack-b to have no settings yet, exists=%v err=%v", existsB, err)
	}

	// Copy settings from pack-a -> pack-b and verify!
	if err := mgr.CopySettings(p1.ID, p2.ID); err != nil {
		t.Fatalf("CopySettings: %v", err)
	}
	msB, existsB, err := mgr.LoadModSettings(p2.ID)
	if err != nil || !existsB {
		t.Fatalf("expected pack-b settings after CopySettings, exists=%v err=%v", existsB, err)
	}
	if gotB, ok := msB.GetSetting(factorio.ScopeStartup, "stack-size-multiplier"); !ok || gotB.Value != "10" {
		t.Fatalf("expected copied setting 10 in pack-b, got %+v (ok=%v)", gotB, ok)
	}
}

func TestInstallResolvesMultiLevelTransitiveDepsViaFullEndpoint(t *testing.T) {
	tmp := t.TempDir()

	// 3-level dependency chain: razi-procoal -> dep-mid -> dep-leaf, plus built-in recycler & + space-age
	topZip, topSHA := makeModZip(t, map[string]any{
		"name": "razi-procoal", "version": "1.0.0", "title": "Razi Procoal", "author": "Dev",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1", "recycler", "+ space-age", "dep-mid >= 1.0.0"},
	})
	midZip, midSHA := makeModZip(t, map[string]any{
		"name": "dep-mid", "version": "1.0.0", "title": "Dep Mid", "author": "Dev",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1", "dep-leaf >= 0.5.0"},
	})
	leafZip, leafSHA := makeModZip(t, map[string]any{
		"name": "dep-leaf", "version": "0.5.0", "title": "Dep Leaf", "author": "Dev",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1"},
	})

	// Mock real Factorio API behavior: short /api/mods/{name} OMITS dependencies; only /full has them!
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/mods/razi-procoal":
			_ = json.NewEncoder(w).Encode(portal.ModSummary{
				Name: "razi-procoal", Title: "Razi Procoal",
				Releases: []portal.Release{{Version: "1.0.0", FileName: "razi-procoal_1.0.0.zip", DownloadURL: "/dl/top", SHA1: topSHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1"}}},
			})
		case "/api/mods/razi-procoal/full":
			_ = json.NewEncoder(w).Encode(portal.ModFull{ModSummary: portal.ModSummary{
				Name: "razi-procoal", Title: "Razi Procoal",
				Releases: []portal.Release{{Version: "1.0.0", FileName: "razi-procoal_1.0.0.zip", DownloadURL: "/dl/top", SHA1: topSHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1", Dependencies: []string{"base >= 2.1", "recycler", "+ space-age", "dep-mid >= 1.0.0"}}}},
			}})
		case "/api/mods/dep-mid":
			_ = json.NewEncoder(w).Encode(portal.ModSummary{
				Name: "dep-mid", Title: "Dep Mid",
				Releases: []portal.Release{{Version: "1.0.0", FileName: "dep-mid_1.0.0.zip", DownloadURL: "/dl/mid", SHA1: midSHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1"}}},
			})
		case "/api/mods/dep-mid/full":
			_ = json.NewEncoder(w).Encode(portal.ModFull{ModSummary: portal.ModSummary{
				Name: "dep-mid", Title: "Dep Mid",
				Releases: []portal.Release{{Version: "1.0.0", FileName: "dep-mid_1.0.0.zip", DownloadURL: "/dl/mid", SHA1: midSHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1", Dependencies: []string{"base >= 2.1", "dep-leaf >= 0.5.0"}}}},
			}})
		case "/api/mods/dep-leaf":
			_ = json.NewEncoder(w).Encode(portal.ModSummary{
				Name: "dep-leaf", Title: "Dep Leaf",
				Releases: []portal.Release{{Version: "0.5.0", FileName: "dep-leaf_0.5.0.zip", DownloadURL: "/dl/leaf", SHA1: leafSHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1"}}},
			})
		case "/api/mods/dep-leaf/full":
			_ = json.NewEncoder(w).Encode(portal.ModFull{ModSummary: portal.ModSummary{
				Name: "dep-leaf", Title: "Dep Leaf",
				Releases: []portal.Release{{Version: "0.5.0", FileName: "dep-leaf_0.5.0.zip", DownloadURL: "/dl/leaf", SHA1: leafSHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1", Dependencies: []string{"base >= 2.1"}}}},
			}})
		case "/dl/top":
			_, _ = w.Write(topZip)
		case "/dl/mid":
			_, _ = w.Write(midZip)
		case "/dl/leaf":
			_, _ = w.Write(leafZip)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		DataDir:         filepath.Join(tmp, "fmm-data"),
		FactorioDataDir: filepath.Join(tmp, "factorio"),
		FactorioVersion: "2.1",
		Username:        "testuser",
		Token:           "testtoken",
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
	defer cache.Close()

	client := portal.NewClient()
	client.BaseURL = srv.URL
	mgr := NewManager(cfg, portal.NewService(client, cache, time.Hour))

	mf, err := mgr.CreatePack("test-deps", "2.1", "", true)
	if err != nil {
		t.Fatal(err)
	}

	// Single InstallMods call MUST install razi-procoal + dep-mid + dep-leaf in one shot with 0 unresolved!
	res, err := mgr.InstallMods(context.Background(), mf.ID, []string{"razi-procoal"}, nil, true, nil)
	if err != nil {
		t.Fatalf("InstallMods: %v", err)
	}
	if len(res.Installed) != 3 || len(res.Unresolved) != 0 {
		t.Fatalf("expected 3 installed and 0 unresolved, got installed=%+v unresolved=%+v", res.Installed, res.Unresolved)
	}

	// Health check immediately after install MUST show 0 issues!
	report, _, err := mgr.CheckPack(mf.ID)
	if err != nil || len(report.Issues) != 0 {
		t.Fatalf("expected 0 health issues after single-shot install, got issues=%+v err=%v", report.Issues, err)
	}
}
