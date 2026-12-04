package pack

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
)

func makeFakeFactorioSave(t *testing.T, savePath string, mods [][4]any) {
	t.Helper()
	var hdr bytes.Buffer
	writeU16 := func(v uint16) { _ = binary.Write(&hdr, binary.LittleEndian, v) }
	writeU32 := func(v uint32) { _ = binary.Write(&hdr, binary.LittleEndian, v) }
	writeStr := func(s string) {
		hdr.WriteByte(byte(len(s)))
		hdr.WriteString(s)
	}

	writeU16(2)
	writeU16(1)
	writeU16(0)
	writeU16(0)
	hdr.WriteByte(0)
	writeStr("")
	writeStr("freeplay")
	writeStr("base")
	hdr.Write([]byte{1, 0, 0})
	writeStr("")
	hdr.Write([]byte{1, 0, 0, 0})
	writeU16(2)
	writeU16(1)
	writeU16(0)
	writeU16(0)
	hdr.WriteByte(1)

	hdr.WriteByte(byte(len(mods)))
	for _, m := range mods {
		writeStr(m[0].(string))
		hdr.Write([]byte{byte(m[1].(int)), byte(m[2].(int)), byte(m[3].(int))})
		writeU32(0x11223344)
	}

	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write(hdr.Bytes())
	_ = zw.Close()

	f, err := os.Create(savePath)
	if err != nil {
		t.Fatal(err)
	}
	zipW := zip.NewWriter(f)
	entry, _ := zipW.Create("mysave/level.dat0")
	_, _ = entry.Write(zbuf.Bytes())
	_ = zipW.Close()
	_ = f.Close()
}

func TestPinningChangelogDiffDepTreeAndSteamSafeIsolatedSaves(t *testing.T) {
	tmp := t.TempDir()

	flib14, flib14SHA := makeModZip(t, map[string]any{
		"name": "flib", "version": "0.14.0", "title": "Factorio Library", "author": "raiguard",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1"},
	})
	flib15, flib15SHA := makeModZip(t, map[string]any{
		"name": "flib", "version": "0.15.0", "title": "Factorio Library", "author": "raiguard",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1"},
	})
	overhaulZip, overhaulSHA := makeModZip(t, map[string]any{
		"name": "mega-overhaul", "version": "1.0.0", "title": "Mega Overhaul", "author": "Author",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1", "flib >= 0.14.0"},
	})
	orphanZip, orphanSHA := makeModZip(t, map[string]any{
		"name": "unused-lib", "version": "1.0.0", "title": "Unused Library", "author": "Author",
		"factorio_version": "2.1", "dependencies": []string{"base >= 2.1"},
	})

	changelogText := strings.Join([]string{
		"---------------------------------------------------------------------------------------------------",
		"Version: 0.15.0",
		"Date: 2026-11-01",
		"  Features:",
		"    - Added Factorio 2.1 helper",
		"---------------------------------------------------------------------------------------------------",
		"Version: 0.14.0",
		"Date: 2026-10-01",
		"  Bugfixes:",
		"    - Old fix",
	}, "\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/mods/flib", "/api/mods/flib/full":
			_ = json.NewEncoder(w).Encode(portal.ModFull{
				ModSummary: portal.ModSummary{
					Name: "flib", Title: "Factorio Library",
					Releases: []portal.Release{
						{Version: "0.14.0", FileName: "flib_0.14.0.zip", DownloadURL: "/dl/flib14", SHA1: flib14SHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1", Dependencies: []string{"base >= 2.1"}}},
						{Version: "0.15.0", FileName: "flib_0.15.0.zip", DownloadURL: "/dl/flib15", SHA1: flib15SHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1", Dependencies: []string{"base >= 2.1"}}},
					},
				},
				Changelog: changelogText,
			})
		case "/api/mods/mega-overhaul", "/api/mods/mega-overhaul/full":
			_ = json.NewEncoder(w).Encode(portal.ModFull{
				ModSummary: portal.ModSummary{
					Name: "mega-overhaul", Title: "Mega Overhaul",
					Releases: []portal.Release{
						{Version: "1.0.0", FileName: "mega-overhaul_1.0.0.zip", DownloadURL: "/dl/overhaul", SHA1: overhaulSHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1", Dependencies: []string{"base >= 2.1", "flib >= 0.14.0"}}},
					},
				},
			})
		case "/api/mods/unused-lib", "/api/mods/unused-lib/full":
			_ = json.NewEncoder(w).Encode(portal.ModFull{
				ModSummary: portal.ModSummary{
					Name: "unused-lib", Title: "Unused Library",
					Releases: []portal.Release{
						{Version: "1.0.0", FileName: "unused-lib_1.0.0.zip", DownloadURL: "/dl/orphan", SHA1: orphanSHA, InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1", Dependencies: []string{"base >= 2.1"}}},
					},
				},
			})
		case "/dl/flib14":
			_, _ = w.Write(flib14)
		case "/dl/flib15":
			_, _ = w.Write(flib15)
		case "/dl/overhaul":
			_, _ = w.Write(overhaulZip)
		case "/dl/orphan":
			_, _ = w.Write(orphanZip)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	facData := filepath.Join(tmp, "factorio")
	_ = os.MkdirAll(filepath.Join(facData, "config"), 0o755)
	_ = os.MkdirAll(filepath.Join(facData, "saves"), 0o755)
	_ = os.WriteFile(filepath.Join(facData, "config", "config.ini"), []byte("[path]\nread-data=__PATH__executable__/../../data\nwrite-data=__PATH__system-write-data__\n[graphics]\nfullscreen=true\n"), 0o644)
	steamSave := filepath.Join(facData, "saves", "steam-cloud-save.zip")
	_ = os.WriteFile(steamSave, []byte("untouched-steam-save"), 0o644)

	cfg := &config.Config{
		DataDir:         filepath.Join(tmp, "fmm-data"),
		FactorioDataDir: facData,
		FactorioVersion: "2.1",
		Username:        "test",
		Token:           "token",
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
	ctx := context.Background()

	mf, err := mgr.CreatePack("alpha", "2.1", "", true)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Install flib@0.14.0 (exact version + auto-pin) + mega-overhaul + unused-lib!
	if _, err := mgr.InstallMods(ctx, mf.ID, []string{"flib@0.14.0", "mega-overhaul", "unused-lib"}, nil, true, nil); err != nil {
		t.Fatalf("InstallMods: %v", err)
	}
	mf, _, err = mgr.LoadAndReconcile(mf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if mf.Mods["flib"].Version != "0.14.0" || !mf.Mods["flib"].Pinned {
		t.Fatalf("expected flib 0.14.0 pinned, got %+v", mf.Mods["flib"])
	}

	// 2. CheckUpdates sees flib as pinned + extracts ONLY 0.15.0 changelog (not 0.14.0)!
	statuses, err := mgr.CheckUpdates(ctx, mf.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	var flibStatus *UpdateStatus
	for i := range statuses {
		if statuses[i].ModName == "flib" {
			flibStatus = &statuses[i]
		}
	}
	if flibStatus == nil || flibStatus.Status != "pinned" || flibStatus.HasUpdate {
		t.Fatalf("expected flib status=pinned HasUpdate=false, got %+v", flibStatus)
	}
	if !strings.Contains(flibStatus.Changelog, "Added Factorio 2.1 helper") || strings.Contains(flibStatus.Changelog, "Old fix") {
		t.Fatalf("expected extracted changelog for 0.15.0 only, got:\n%s", flibStatus.Changelog)
	}

	// UpdateMods must skip pinned flib!
	_, updated, err := mgr.UpdateMods(ctx, mf.ID, nil)
	if err != nil || len(updated) != 0 {
		t.Fatalf("expected pinned flib skipped on UpdateMods, got updated=%v err=%v", updated, err)
	}

	// 3. Dependency tree, standalone/stray/shared detection, DOT/HTML export & WhyMod!
	tree, err := mgr.BuildDepTree(mf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.UnusedLibraries) != 1 || tree.UnusedLibraries[0] != "unused-lib" {
		t.Fatalf("expected unused-lib flagged as unused library, got %v", tree.UnusedLibraries)
	}
	dot := ExportDepGraphDOT(tree, true)
	if !strings.Contains(dot, `"mega-overhaul" -> "flib"`) || !strings.Contains(dot, `unused-lib`) {
		t.Fatalf("unexpected DOT export:\n%s", dot)
	}
	htmlDoc := ExportDepGraphHTML(tree, true)
	if !strings.Contains(htmlDoc, "FMM Dependency Explorer") || !strings.Contains(htmlDoc, "mega-overhaul") {
		t.Fatalf("unexpected HTML export (%d bytes)", len(htmlDoc))
	}
	why, err := mgr.WhyMod(mf.ID, "flib")
	if err != nil {
		t.Fatal(err)
	}
	if why.IsRoot || len(why.Chains) != 1 || strings.Join(why.Chains[0], "->") != "mega-overhaul->flib" {
		t.Fatalf("expected chain mega-overhaul->flib, got %+v", why)
	}

	// 4. Snapshot + mutate mod-settings + unpin & update flib -> DiffSnapshot catches BOTH mod & settings changes!
	ms := factorio.NewModSettingsFile("2.1.0")
	_ = ms.SetSetting(factorio.ScopeStartup, "stack-size", "50", "int")
	if err := mgr.SaveModSettings(mf.ID, ms); err != nil {
		t.Fatal(err)
	}
	snap, err := mgr.CreateSnapshot(mf.ID, "before")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := mgr.SetModPinned(mf.ID, "flib", false); err != nil {
		t.Fatal(err)
	}
	_, updated, err = mgr.UpdateMods(ctx, mf.ID, nil)
	if err != nil || len(updated) != 1 {
		t.Fatalf("expected unpinned flib to update, got updated=%v err=%v", updated, err)
	}
	_ = ms.SetSetting(factorio.ScopeStartup, "stack-size", "200", "int")
	_ = mgr.SaveModSettings(mf.ID, ms)

	diffRep, err := mgr.DiffSnapshot(mf.ID, snap.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	foundModDiff := false
	for _, d := range diffRep.ModDiffs {
		if d.Name == "flib" && d.LeftVersion == "0.14.0" && d.RightVersion == "0.15.0" {
			foundModDiff = true
		}
	}
	if !foundModDiff {
		t.Fatalf("expected flib 0.14.0->0.15.0 in DiffSnapshot, got %+v", diffRep.ModDiffs)
	}
	if len(diffRep.SettingDiffs) != 1 || diffRep.SettingDiffs[0].Name != "stack-size" || diffRep.SettingDiffs[0].RightValue != "200" {
		t.Fatalf("expected stack-size setting diff, got %+v", diffRep.SettingDiffs)
	}

	// 5. Steam Cloud-safe per-pack isolated saves!
	if _, err := mgr.SetIsolatedSaves(mf.ID, true); err != nil {
		t.Fatalf("SetIsolatedSaves: %v", err)
	}
	cfgIniBytes, err := os.ReadFile(mgr.PackInstanceConfigPath(mf.ID))
	if err != nil {
		t.Fatal(err)
	}
	cfgIniStr := string(cfgIniBytes)
	if !strings.Contains(cfgIniStr, "fullscreen=true") || !strings.Contains(cfgIniStr, filepath.ToSlash(mgr.PackInstanceDir(mf.ID))) {
		t.Fatalf("isolated config.ini missing preserved settings or write-data:\n%s", cfgIniStr)
	}
	// Verify Steam Cloud's ~/.factorio/saves was NEVER touched or symlinked!
	fi, err := os.Lstat(filepath.Join(facData, "saves"))
	if err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("Factorio default saves dir must NEVER be symlinked or removed!")
	}
	if raw, err := os.ReadFile(steamSave); err != nil || string(raw) != "untouched-steam-save" {
		t.Fatalf("Steam Cloud save was unexpectedly modified: %v", err)
	}
	// Verify ListPackSaves lists isolated saves cleanly.
	_ = os.WriteFile(filepath.Join(mgr.PackSavesDir(mf.ID), "factory-run.zip"), []byte("save"), 0o644)
	saves, isolated, err := mgr.ListPackSaves(mf.ID)
	if err != nil || !isolated || len(saves) != 1 || saves[0].Name != "factory-run.zip" {
		t.Fatalf("ListPackSaves: saves=%+v isolated=%v err=%v", saves, isolated, err)
	}

	// 6. SyncPackToSave: sync pack to a save that only uses base + flib 0.14.0!
	syncSavePath := filepath.Join(tmp, "coop-save.zip")
	makeFakeFactorioSave(t, syncSavePath, [][4]any{
		{"base", 2, 1, 0},
		{"flib", 0, 14, 0},
	})
	syncRes, err := mgr.SyncPackToSave(ctx, mf.ID, syncSavePath, SyncSaveOptions{
		ExactVersions:   true,
		DownloadMissing: true,
		PinMatched:      true,
	}, nil)
	if err != nil {
		t.Fatalf("SyncPackToSave: %v", err)
	}
	if len(syncRes.Disabled) == 0 {
		t.Fatalf("expected mods absent from save to be disabled, got %+v", syncRes)
	}
	mfSynced, _, err := mgr.LoadAndReconcile(mf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !mfSynced.Mods["flib"].Enabled || mfSynced.Mods["flib"].Version != "0.14.0" || !mfSynced.Mods["flib"].Pinned {
		t.Fatalf("expected flib 0.14.0 enabled+pinned after sync-save, got %+v", mfSynced.Mods["flib"])
	}
	if mfSynced.Mods["unused-lib"].Enabled {
		t.Fatalf("expected unused-lib disabled after sync-save")
	}

	// 7. Two-way mod-list.json sync:
	//    (a) If Factorio modifies mod-list.json externally (newer mtime), LoadAndReconcile absorbs it.
	mlPath := filepath.Join(mgr.PackModsDir(mf.ID), "mod-list.json")
	ml, err := factorio.ReadModList(mlPath)
	if err != nil {
		t.Fatal(err)
	}
	for i := range ml.Mods {
		if ml.Mods[i].Name == "flib" {
			ml.Mods[i].Enabled = false
		}
	}
	if err := factorio.WriteModList(mlPath, ml); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(5 * time.Second)
	_ = os.Chtimes(mlPath, future, future)

	mfAbsorbed, _, err := mgr.LoadAndReconcile(mf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if mfAbsorbed.Mods["flib"].Enabled {
		t.Fatalf("expected LoadAndReconcile to absorb external mod-list.json disable")
	}

	//    (b) If mod-list.json is older/drifted vs pack.json, LoadAndReconcile rewrites mod-list.json to match pack.json.
	if _, err := mgr.SetModsEnabled(mf.ID, []string{"flib"}, true); err != nil {
		t.Fatal(err)
	}
	// Simulate stale mod-list.json with older mtime saying flib=false.
	for i := range ml.Mods {
		if ml.Mods[i].Name == "flib" {
			ml.Mods[i].Enabled = false
		}
	}
	if err := factorio.WriteModList(mlPath, ml); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-10 * time.Second)
	_ = os.Chtimes(mlPath, past, past)
	if _, _, err := mgr.LoadAndReconcile(mf.ID); err != nil {
		t.Fatal(err)
	}
	mlRepaired, err := factorio.ReadModList(mlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !mlRepaired.EnabledMap()["flib"] {
		t.Fatalf("expected LoadAndReconcile to repair drifted mod-list.json back to flib=true")
	}
}
