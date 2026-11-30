package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectFactorioVersionFromBaseInfoJSON(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "Factorio", "bin", "x64")
	baseDir := filepath.Join(tmp, "Factorio", "data", "base")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(binDir, "factorio")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "info.json"), []byte(`{"name":"base","version":"2.1.12"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	recyclerDir := filepath.Join(tmp, "Factorio", "data", "recycler")
	if err := os.MkdirAll(recyclerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(recyclerDir, "info.json"), []byte(`{"name":"recycler","title":"Recycler","version":"2.1.12"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	ver, src := DetectFactorioVersion(binPath, "")
	if ver != "2.1" {
		t.Fatalf("expected detected version 2.1, got %q (src=%q)", ver, src)
	}

	builtins := DetectBuiltinMods(binPath)
	foundRecycler := false
	for _, b := range builtins {
		if b.Name == "recycler" {
			foundRecycler = true
		}
	}
	if !foundRecycler || len(builtins) < 2 {
		t.Fatalf("expected DetectBuiltinMods to discover recycler and base, got %+v", builtins)
	}
}

func TestDetectFactorioVersionFromCurrentLog(t *testing.T) {
	tmp := t.TempDir()
	logContent := "   0.000 2026-11-29 17:00:00; Factorio 2.1.7 (build 84210, linux64, steam)\n"
	if err := os.WriteFile(filepath.Join(tmp, "factorio-current.log"), []byte(logContent), 0o644); err != nil {
		t.Fatal(err)
	}

	ver, src := DetectFactorioVersion("", tmp)
	if ver != "2.1" {
		t.Fatalf("expected detected version 2.1 from log, got %q (src=%q)", ver, src)
	}
}

func TestKeybindsCustomConfigAndRuntimeStateSeparation(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	dataDir := filepath.Join(tmp, "data")
	t.Setenv("FMM_CONFIG", cfgPath)
	t.Setenv("FMM_DATA_DIR", dataDir)

	// Write a partial user config (like Home Manager or a hand-edited ~/.config/fmm/config.json).
	raw := `{
		"factorio_version": "2.1",
		"link_mode": "reflink",
		"retention": { "enabled": true, "days": 14, "max_versions_per_mod": 3 },
		"keybinds": { "launch_pack": ["P", "ctrl+l"], "toggle_mod": ["space"] }
	}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o444); err != nil { // read-only like /nix/store!
		t.Fatal(err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LinkMode != "reflink" || cfg.Retention.EffectiveDays() != 14 || cfg.Retention.EffectiveMaxVersions() != 3 {
		t.Fatalf("unexpected loaded config: link=%s retention=%+v", cfg.LinkMode, cfg.Retention)
	}
	if !MatchesKey("P", cfg.Keybinds.LaunchPack) || !MatchesKey(" ", cfg.Keybinds.ToggleMod) {
		t.Fatalf("expected custom keybinds loaded, got launch=%v toggle=%v", cfg.Keybinds.LaunchPack, cfg.Keybinds.ToggleMod)
	}
	// Unspecified keybinds must merge defaults!
	if !MatchesKey("q", cfg.Keybinds.Quit) || !MatchesKey("b", cfg.Keybinds.RollbackMod) {
		t.Fatalf("expected default keybinds merged, got quit=%v rollback=%v", cfg.Keybinds.Quit, cfg.Keybinds.RollbackMod)
	}

	// Saving active pack writes to state.json, NEVER failing on read-only config.json!
	if err := cfg.SaveActivePack("main"); err != nil {
		t.Fatalf("SaveActivePack failed with read-only config.json: %v", err)
	}
	cfg2, err := Load()
	if err != nil {
		t.Fatalf("reload Load: %v", err)
	}
	if cfg2.ActivePack != "main" {
		t.Fatalf("expected ActivePack=main from state.json, got %q", cfg2.ActivePack)
	}
}

func TestDetectMacOSAppBundleVersionAndBuiltins(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "factorio.app", "Contents", "MacOS")
	baseDir := filepath.Join(tmp, "factorio.app", "Contents", "data", "base")
	recyclerDir := filepath.Join(tmp, "factorio.app", "Contents", "data", "recycler")
	for _, d := range []string{binDir, baseDir, recyclerDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	binPath := filepath.Join(binDir, "factorio")
	_ = os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755)
	_ = os.WriteFile(filepath.Join(baseDir, "info.json"), []byte(`{"name":"base","version":"2.1.15"}`), 0o644)
	_ = os.WriteFile(filepath.Join(recyclerDir, "info.json"), []byte(`{"name":"recycler","title":"Recycler","version":"2.1.15"}`), 0o644)

	ver, _ := DetectFactorioVersion(binPath, "")
	if ver != "2.1" {
		t.Fatalf("expected macOS .app version 2.1, got %q", ver)
	}
	builtins := DetectBuiltinMods(binPath)
	if len(builtins) != 2 {
		t.Fatalf("expected 2 built-ins from macOS .app bundle, got %+v", builtins)
	}
}
