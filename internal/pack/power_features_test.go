package pack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
)

func TestDiagnoseBisectCascadeOrphansAndPresets(t *testing.T) {
	tmp := t.TempDir()
	facData := filepath.Join(tmp, "factorio")
	_ = os.MkdirAll(facData, 0o755)

	cfg := &config.Config{
		DataDir:         filepath.Join(tmp, "fmm-data"),
		FactorioDataDir: facData,
		FactorioVersion: "2.1",
		CacheTTLHours:   24,
		LinkMode:        "symlink",
		Concurrency:     4,
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FMM_CONFIG", filepath.Join(tmp, "config.json"))

	mgr := NewManager(cfg, nil)
	mf, err := mgr.CreatePack("power", "2.1", "", true)
	if err != nil {
		t.Fatal(err)
	}

	// Add 10 local mods: flib (library), mega-overhaul (depends on flib), stray-lib (unused library), and mod-01..mod-07.
	addLocal := func(name, title string, deps []string) {
		t.Helper()
		b, _ := makeModZip(t, map[string]any{
			"name": name, "version": "1.0.0", "title": title, "author": "Test",
			"factorio_version": "2.1", "dependencies": deps,
		})
		z := filepath.Join(tmp, name+"_1.0.0.zip")
		_ = os.WriteFile(z, b, 0o644)
		if _, err := mgr.AddLocalMod(mf.ID, z, false); err != nil {
			t.Fatalf("AddLocalMod %s: %v", name, err)
		}
	}
	addLocal("flib", "Factorio Library", []string{"base >= 2.1"})
	addLocal("mega-overhaul", "Mega Overhaul", []string{"base >= 2.1", "flib >= 1.0.0"})
	addLocal("stray-lib", "Stray Library", []string{"base >= 2.1"})
	for _, n := range []string{"mod-01", "mod-02", "mod-03", "mod-04", "mod-05", "mod-06", "mod-07"} {
		addLocal(n, n, []string{"base >= 2.1"})
	}

	// 1. Live Factorio process check runs cleanly without error.
	_, _ = factorio.IsFactorioRunning()

	// 2. Crash Log Analyzer (DiagnoseLog).
	fakeLog := filepath.Join(facData, "factorio-current.log")
	logText := strings.Join([]string{
		"   0.000 2026-12-03 22:00:00; Factorio 2.1.26 (build 88119, linux64, steam, space-age)",
		"  14.210 Error ModManager.cpp:1733: Failed to load mods: __mod-07__/data-final-fixes.lua:42: attempt to index field 'recipe' (a nil value)",
		"  14.211 Mods to be disabled:",
		"• mod-07 (1.0.0)",
	}, "\n")
	_ = os.WriteFile(fakeLog, []byte(logText), 0o644)

	diag, err := mgr.DiagnoseLog(mf.ID, "")
	if err != nil {
		t.Fatalf("DiagnoseLog: %v", err)
	}
	if len(diag.ImplicatedMods) == 0 || diag.ImplicatedMods[0].Name != "mod-07" {
		t.Fatalf("expected mod-07 implicated first, got %+v", diag.ImplicatedMods)
	}
	if len(diag.Suggestions) == 0 || !strings.Contains(diag.Suggestions[0], "mod-07") {
		t.Fatalf("expected actionable suggestion for mod-07, got %v", diag.Suggestions)
	}

	// 3. Lightweight Toggle Presets (Save / List / Apply / Delete).
	if _, err := mgr.SavePreset(mf.ID, "all-on", "All mods enabled"); err != nil {
		t.Fatalf("SavePreset all-on: %v", err)
	}
	if _, err := mgr.SetModsEnabled(mf.ID, []string{"mod-01", "mod-02", "mod-03"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.SavePreset(mf.ID, "trimmed", "Without 1-3"); err != nil {
		t.Fatalf("SavePreset trimmed: %v", err)
	}
	presets, err := mgr.ListPresets(mf.ID)
	if err != nil || len(presets) != 2 {
		t.Fatalf("expected 2 presets, got %+v (err=%v)", presets, err)
	}
	en, dis, err := mgr.ApplyPreset(mf.ID, "all-on")
	if err != nil || len(en) != 3 || len(dis) != 0 {
		t.Fatalf("ApplyPreset all-on: en=%v dis=%v err=%v", en, dis, err)
	}
	if err := mgr.DeletePreset(mf.ID, "trimmed"); err != nil {
		t.Fatalf("DeletePreset: %v", err)
	}

	// 4. Mod Crash Bisector: simulate mod-07 crashing Factorio until isolated!
	st, err := mgr.BisectStart(mf.ID, []string{"flib"})
	if err != nil {
		t.Fatalf("BisectStart: %v", err)
	}
	if st.SnapshotID == "" {
		t.Fatalf("expected pre-bisect snapshot to be created")
	}
	for guard := 0; guard < 12 && st.FoundCulprit == ""; guard++ {
		mfNow, err := mgr.LoadManifest(mf.ID)
		if err != nil {
			t.Fatal(err)
		}
		verdict := "good"
		if mfNow.Mods["mod-07"].Enabled {
			verdict = "bad"
		}
		st, err = mgr.BisectStep(mf.ID, verdict)
		if err != nil {
			t.Fatalf("BisectStep(%s): %v", verdict, err)
		}
	}
	if st.FoundCulprit != "mod-07" {
		t.Fatalf("expected bisect to isolate mod-07, got %q (suspects=%v)", st.FoundCulprit, st.Suspects)
	}
	restoredMF, err := mgr.BisectReset(mf.ID)
	if err != nil {
		t.Fatalf("BisectReset: %v", err)
	}
	if !restoredMF.Mods["mod-07"].Enabled || !restoredMF.Mods["mega-overhaul"].Enabled {
		t.Fatalf("expected BisectReset to restore all original enabled mods")
	}

	// 5. Cascade Disable (--cascade & --with-orphans) + PruneOrphanMods!
	cascRes, err := mgr.DisableModsCascade(mf.ID, []string{"flib"}, false)
	if err != nil {
		t.Fatalf("DisableModsCascade(flib): %v", err)
	}
	if len(cascRes.CascadeDependents) != 1 || cascRes.CascadeDependents[0] != "mega-overhaul" {
		t.Fatalf("expected mega-overhaul cascade-disabled when disabling flib, got %+v", cascRes)
	}

	// Re-enable both, then disable mega-overhaul with alsoDisableOrphans=true -> flib becomes newly orphaned and disabled!
	_, _ = mgr.SetModsEnabled(mf.ID, []string{"flib", "mega-overhaul"}, true)
	cascOrph, err := mgr.DisableModsCascade(mf.ID, []string{"mega-overhaul"}, true)
	if err != nil {
		t.Fatalf("DisableModsCascade(mega-overhaul, withOrphans): %v", err)
	}
	if len(cascOrph.OrphanedLibs) != 1 || cascOrph.OrphanedLibs[0] != "flib" {
		t.Fatalf("expected flib auto-disabled as newly orphaned lib, got %+v", cascOrph)
	}

	// PruneOrphanMods should detect stray-lib and disable it.
	pruned, err := mgr.PruneOrphanMods(mf.ID, false, false)
	if err != nil {
		t.Fatalf("PruneOrphanMods: %v", err)
	}
	if len(pruned) != 1 || pruned[0] != "stray-lib" {
		t.Fatalf("expected stray-lib disabled by PruneOrphanMods, got %v", pruned)
	}
}
