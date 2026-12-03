package pack

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
)

func TestRetentionRollbackAndCoWSnapshotRestore(t *testing.T) {
	tmp := t.TempDir()

	flib14, flib14SHA := makeModZip(t, map[string]any{
		"name": "flib", "version": "0.14.0", "title": "Factorio Library", "author": "raiguard",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1"},
	})
	flib15, flib15SHA := makeModZip(t, map[string]any{
		"name": "flib", "version": "0.15.0", "title": "Factorio Library", "author": "raiguard",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1"},
	})

	latest := "0.14.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rels := []portal.Release{
			{Version: "0.14.0", FileName: "flib_0.14.0.zip", DownloadURL: "/dl/14", SHA1: flib14SHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1", Dependencies: []string{"base >= 2.1"}}},
		}
		if latest == "0.15.0" {
			rels = append(rels, portal.Release{Version: "0.15.0", FileName: "flib_0.15.0.zip", DownloadURL: "/dl/15", SHA1: flib15SHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1", Dependencies: []string{"base >= 2.1"}}})
		}
		switch r.URL.Path {
		case "/api/mods/flib", "/api/mods/flib/full":
			_ = json.NewEncoder(w).Encode(portal.ModFull{ModSummary: portal.ModSummary{Name: "flib", Title: "Factorio Library", Releases: rels}})
		case "/dl/14":
			_, _ = w.Write(flib14)
		case "/dl/15":
			_, _ = w.Write(flib15)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		DataDir:         filepath.Join(tmp, "fmm-data"),
		FactorioDataDir: filepath.Join(tmp, "factorio"),
		FactorioVersion: "2.1",
		Username:        "test",
		Token:           "token",
		CacheTTLHours:   24,
		LinkMode:        "reflink",
		Concurrency:     4,
		Retention: config.RetentionConfig{
			Days:              30,
			MaxVersionsPerMod: 5,
			MaxSnapshots:      10,
		},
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

	ctx := context.Background()
	mf, err := mgr.CreatePack("factory", "2.1", "", true)
	if err != nil {
		t.Fatal(err)
	}

	// Install flib 0.14.0 + unpacked local mod + startup setting.
	if _, err := mgr.InstallMods(ctx, mf.ID, []string{"flib"}, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	localDir := filepath.Join(tmp, "my-wip")
	_ = os.MkdirAll(localDir, 0o755)
	_ = os.WriteFile(filepath.Join(localDir, "info.json"), []byte(`{"name":"my-wip","version":"0.1.0","title":"WIP","author":"Me","factorio_version":"2.1"}`), 0o644)
	_ = os.WriteFile(filepath.Join(localDir, "data.lua"), []byte("-- v1"), 0o644)
	if _, err := mgr.AddLocalMod(mf.ID, localDir, false); err != nil {
		t.Fatal(err)
	}

	ms := factorio.NewModSettingsFile("2.1.0")
	_ = ms.SetSetting(factorio.ScopeStartup, "belt-speed", "45", "int")
	if err := mgr.SaveModSettings(mf.ID, ms); err != nil {
		t.Fatal(err)
	}

	// Update flib 0.14.0 -> 0.15.0: MUST auto-create a pre-update snapshot AND retain flib 0.14.0!
	latest = "0.15.0"
	_, updated, err := mgr.UpdateMods(ctx, mf.ID, nil)
	if err != nil || len(updated) != 1 {
		t.Fatalf("UpdateMods: updated=%v err=%v", updated, err)
	}

	snaps, err := mgr.ListSnapshots(mf.ID)
	if err != nil || len(snaps) != 1 || snaps[0].Label != "pre-update" {
		t.Fatalf("expected 1 auto pre-update snapshot, got %+v (err=%v)", snaps, err)
	}

	// PrunePool(false) MUST keep flib_0.14.0.zip (protected by retention + snapshot!).
	removed, _, _, err := mgr.PrunePool(false)
	if err != nil || removed != 0 {
		t.Fatalf("expected 0 pruned while inside retention window & snapshot, got removed=%d err=%v", removed, err)
	}

	// Rollback single mod flib from 0.15.0 -> 0.14.0 instantaneously from pool!
	fromV, toV, err := mgr.RollbackMod(mf.ID, "flib", "")
	if err != nil || fromV != "0.15.0" || toV != "0.14.0" {
		t.Fatalf("RollbackMod = (%q, %q, %v), want (0.15.0, 0.14.0, nil)", fromV, toV, err)
	}

	// Now mutate mod-settings.dat, unpacked mod, and disable flib, then RestoreSnapshot to recover everything!
	_ = ms.SetSetting(factorio.ScopeStartup, "belt-speed", "999", "int")
	_ = mgr.SaveModSettings(mf.ID, ms)
	_ = os.WriteFile(filepath.Join(mgr.PackModsDir(mf.ID), "my-wip", "data.lua"), []byte("-- broken"), 0o644)
	_, _ = mgr.SetModsEnabled(mf.ID, []string{"flib"}, false)

	restoredMF, warns, err := mgr.RestoreSnapshot(mf.ID, snaps[0].ID)
	if err != nil || len(warns) != 0 {
		t.Fatalf("RestoreSnapshot: warns=%v err=%v", warns, err)
	}
	if !restoredMF.Mods["flib"].Enabled || restoredMF.Mods["flib"].Version != "0.14.0" {
		t.Fatalf("expected flib 0.14.0 enabled after restore, got %+v", restoredMF.Mods["flib"])
	}
	restoredMS, exists, err := mgr.LoadModSettings(mf.ID)
	if err != nil || !exists {
		t.Fatalf("LoadModSettings after restore: exists=%v err=%v", exists, err)
	}
	if got, ok := restoredMS.GetSetting(factorio.ScopeStartup, "belt-speed"); !ok || got.Value != "45" {
		t.Fatalf("expected belt-speed=45 restored, got %+v", got)
	}
	luaBytes, err := os.ReadFile(filepath.Join(mgr.PackModsDir(mf.ID), "my-wip", "data.lua"))
	if err != nil || string(luaBytes) != "-- v1" {
		t.Fatalf("expected unpacked mod data.lua restored to '-- v1', got %q (err=%v)", string(luaBytes), err)
	}

	// Verify CreateSnapshotWithProgress and RestoreSnapshotWithProgress emit thread-safe progress reaching done==total.
	var mu sync.Mutex
	var createCalls, restoreCalls int
	var createMaxDone, createTotal int
	var restoreMaxDone, restoreTotal int

	snap2, err := mgr.CreateSnapshotWithProgress(mf.ID, "progress-check", func(done, total int, item string) {
		mu.Lock()
		defer mu.Unlock()
		createCalls++
		if done > createMaxDone {
			createMaxDone = done
		}
		createTotal = total
	})
	if err != nil {
		t.Fatalf("CreateSnapshotWithProgress: %v", err)
	}
	if createCalls == 0 || createTotal == 0 || createMaxDone != createTotal {
		t.Fatalf("expected create progress to reach done==total (>0), got calls=%d done=%d total=%d", createCalls, createMaxDone, createTotal)
	}

	if _, warns, err := mgr.RestoreSnapshotWithProgress(mf.ID, snap2.ID, func(done, total int, item string) {
		mu.Lock()
		defer mu.Unlock()
		restoreCalls++
		if done > restoreMaxDone {
			restoreMaxDone = done
		}
		restoreTotal = total
	}); err != nil || len(warns) != 0 {
		t.Fatalf("RestoreSnapshotWithProgress: warns=%v err=%v", warns, err)
	}
	if restoreCalls == 0 || restoreTotal == 0 || restoreMaxDone != restoreTotal {
		t.Fatalf("expected restore progress to reach done==total (>0), got calls=%d done=%d total=%d", restoreCalls, restoreMaxDone, restoreTotal)
	}
}
