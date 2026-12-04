package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
)

func TestPortalTabWithManyInstalledModsNeverOverflowsOrHidesSearchBar(t *testing.T) {
	tmp := t.TempDir()
	cfg := &config.Config{
		DataDir:         filepath.Join(tmp, "fmm"),
		FactorioDataDir: filepath.Join(tmp, "factorio"),
		FactorioVersion: "2.1",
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

	svc := portal.NewService(portal.NewClient(), cache, 0)
	mgr := pack.NewManager(cfg, svc)
	mf, err := mgr.CreatePack("main", "2.1", "", true)
	if err != nil {
		t.Fatal(err)
	}

	// Populate 30 portal mods that are ALL installed in `mf`, including long Unicode titles and multiline summaries.
	var portalMods []portal.ModSummary
	for i := 0; i < 30; i++ {
		name := fmt.Sprintf("popular-mod-%02d", i)
		mf.Mods[name] = pack.ModEntry{
			Name:    name,
			Title:   fmt.Sprintf("Popular Factorio Overhaul — Edition %02d ★", i),
			Version: "1.2.3",
			Enabled: true,
			Source:  pack.SourcePortal,
		}
		portalMods = append(portalMods, portal.ModSummary{
			Name:           name,
			Title:          fmt.Sprintf("Popular Factorio Overhaul — Edition %02d ★", i),
			Owner:          "very-long-author-name",
			Summary:        "Line one of summary\nLine two that should not break layout",
			DownloadsCount: 500000 - i*1000,
			Category:       "overhaul",
			LatestRelease: &portal.Release{
				Version:  "1.2.3",
				InfoJSON: portal.ReleaseInfoJSON{FactorioVersion: "2.1"},
			},
		})
	}

	m := NewModel(mgr)
	m.currentMF = mf
	m.focus = focusRight
	m.tab = tabPortal
	m.cacheStats.CatalogCount = len(portalMods)
	m.portalMods = portalMods
	m.portalTotal = len(portalMods)

	for _, sz := range [][2]int{{80, 24}, {110, 34}, {140, 40}} {
		m.width = sz[0]
		m.height = sz[1]
		view := m.View()
		lineCount := strings.Count(view, "\n") + 1
		if lineCount > sz[1] {
			t.Fatalf("terminal %dx%d overflowed vertically: got %d lines (max %d)", sz[0], sz[1], lineCount, sz[1])
		}
		if !strings.Contains(view, "Search:") {
			t.Fatalf("terminal %dx%d missing Search bar in Portal tab!\n%s", sz[0], sz[1], view)
		}
		if !strings.Contains(view, "2 Portal") {
			t.Fatalf("terminal %dx%d missing '2 Portal' tab header!", sz[0], sz[1])
		}
		if !strings.Contains(view, "[✓]") {
			t.Fatalf("terminal %dx%d missing installed indicator [✓]!", sz[0], sz[1])
		}
	}

	// Verify busy progress bar renders cleanly in the status bar without overflowing.
	m.busy = true
	m.busyLabel = "Creating CoW snapshot..."
	m.progressDone = 15
	m.progressTotal = 30
	m.progressItem = "space-exploration_0.7.0.zip"
	for _, sz := range [][2]int{{80, 24}, {110, 34}, {140, 40}} {
		m.width = sz[0]
		m.height = sz[1]
		view := m.View()
		lineCount := strings.Count(view, "\n") + 1
		if lineCount > sz[1] {
			t.Fatalf("busy view at %dx%d overflowed vertically: got %d lines (max %d)", sz[0], sz[1], lineCount, sz[1])
		}
		if !strings.Contains(view, "50% (15/30)") {
			t.Fatalf("busy view at %dx%d missing progress percentage/counts!\n%s", sz[0], sz[1], view)
		}
	}

	// Verify 5 Deps interactive explorer handles 400 mods cleanly without overflowing.
	for i := 0; i < 400; i++ {
		name := fmt.Sprintf("pack-mod-%03d", i)
		deps := []string{"base >= 2.1"}
		if i > 0 && i%3 == 0 {
			deps = append(deps, "pack-mod-000 >= 1.0.0")
		}
		mf.Mods[name] = pack.ModEntry{
			Name:         name,
			Title:        fmt.Sprintf("Mod %03d", i),
			Version:      "1.0.0",
			Enabled:      true,
			Source:       pack.SourcePortal,
			Dependencies: deps,
		}
	}
	m.busy = false
	m.tab = tabDeps
	m.reloadDepTree()
	for _, sz := range [][2]int{{80, 24}, {110, 34}} {
		m.width = sz[0]
		m.height = sz[1]
		view := m.View()
		lineCount := strings.Count(view, "\n") + 1
		if lineCount > sz[1] {
			t.Fatalf("deps tab at %dx%d overflowed vertically: got %d lines (max %d)", sz[0], sz[1], lineCount, sz[1])
		}
		if !strings.Contains(view, "5 Deps") {
			t.Fatalf("deps tab at %dx%d missing '5 Deps' header", sz[0], sz[1])
		}
	}
	// Test drill-down into pack-mod-000 (which has ~133 dependents).
	m.focusDepMod("pack-mod-000", false)
	m.width = 110
	m.height = 34
	drillView := m.View()
	if strings.Count(drillView, "\n")+1 > 34 || !strings.Contains(drillView, "Explorer:") {
		t.Fatalf("deps drill-down view invalid:\n%s", drillView)
	}
}
