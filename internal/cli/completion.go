package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
)

// completionManager loads config + a lightweight pack.Manager without opening
// the SQLite portal cache, so Tab-completion stays instant and lock-free.
func completionManager() *pack.Manager {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	return pack.NewManager(cfg, nil)
}

func completePackIDs(toComplete string) ([]string, cobra.ShellCompDirective) {
	mgr := completionManager()
	if mgr == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	packs, err := mgr.ListPacks()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []string
	prefix := strings.ToLower(toComplete)
	for _, p := range packs {
		if prefix != "" && !strings.HasPrefix(strings.ToLower(p.ID), prefix) {
			continue
		}
		active := ""
		if p.IsActive {
			active = "★ "
		}
		out = append(out, fmt.Sprintf("%s\t%s%s (Factorio %s, %d/%d mods)",
			p.ID, active, p.Name, p.FactorioVersion, p.EnabledMods, p.TotalMods))
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func completeSinglePack(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) != 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return completePackIDs(toComplete)
}

func completeTwoPacks(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) >= 2 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return completePackIDs(toComplete)
}

func completePackThenFile(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return completePackIDs(toComplete)
	}
	if len(args) == 1 {
		return nil, cobra.ShellCompDirectiveDefault
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}

func completePackThenBool(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return completePackIDs(toComplete)
	}
	if len(args) == 1 {
		return []string{"true", "false"}, cobra.ShellCompDirectiveNoFileComp
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}

func completePackThenTwoSnapshots(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return completePackIDs(toComplete)
	}
	if len(args) <= 2 {
		return completePackThenSnapshots(cmd, []string{args[0]}, toComplete)
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}

func completePackThenPresets(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return completePackIDs(toComplete)
	}
	if len(args) > 1 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	mgr := completionManager()
	if mgr == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	presets, err := mgr.ListPresets(args[0])
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	prefix := strings.ToLower(toComplete)
	var out []string
	for _, p := range presets {
		if prefix != "" && !strings.HasPrefix(strings.ToLower(p.Name), prefix) {
			continue
		}
		desc := p.Description
		if desc == "" {
			desc = fmt.Sprintf("%d mods", len(p.Enabled))
		}
		out = append(out, fmt.Sprintf("%s\t%s", p.Name, desc))
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// completePackThenMods completes pack ID at args[0], then mod names inside that pack.
// mode may be: "all", "enabled", "disabled", "non-builtin", or "rollback".
func completePackThenMods(mode string, multi bool) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) == 0 {
			return completePackIDs(toComplete)
		}
		mgr := completionManager()
		if mgr == nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}

		// For `mod rollback <pack> <mod> [version]`, complete retained versions at args[2].
		if mode == "rollback" && len(args) == 2 {
			cands, err := mgr.ModRollbackCandidates(args[0], args[1])
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			var vers []string
			for _, c := range cands {
				if toComplete != "" && !strings.HasPrefix(c.Version, toComplete) {
					continue
				}
				desc := c.FileName
				if !c.ReplacedAt.IsZero() {
					desc = "replaced " + c.ReplacedAt.Local().Format("2006-01-02 15:04")
				}
				vers = append(vers, fmt.Sprintf("%s\t%s", c.Version, desc))
			}
			return vers, cobra.ShellCompDirectiveNoFileComp
		}

		if !multi && len(args) >= 2 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}

		mf, err := mgr.LoadManifest(args[0])
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}

		already := make(map[string]bool, len(args)-1)
		for _, a := range args[1:] {
			already[a] = true
		}

		names := make([]string, 0, len(mf.Mods))
		for name := range mf.Mods {
			names = append(names, name)
		}
		sort.Strings(names)

		prefix := strings.ToLower(toComplete)
		var out []string
		for _, name := range names {
			if already[name] {
				continue
			}
			if prefix != "" && !strings.HasPrefix(strings.ToLower(name), prefix) {
				continue
			}
			mod := mf.Mods[name]
			switch mode {
			case "disabled":
				if mod.Enabled {
					continue
				}
			case "enabled":
				if !mod.Enabled {
					continue
				}
			case "non-builtin", "rollback":
				if mod.Source == pack.SourceBuiltin {
					continue
				}
			}
			state := "disabled"
			if mod.Enabled {
				state = "enabled"
			}
			out = append(out, fmt.Sprintf("%s\t%s (%s, %s)", mod.Name, mod.Version, state, mod.Source))
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

func completePackThenSnapshots(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return completePackIDs(toComplete)
	}
	if len(args) > 1 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	mgr := completionManager()
	if mgr == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	snaps, err := mgr.ListSnapshots(args[0])
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	prefix := strings.ToLower(toComplete)
	var out []string
	for _, s := range snaps {
		if prefix != "" && !strings.HasPrefix(strings.ToLower(s.ID), prefix) {
			continue
		}
		lbl := s.Label
		if lbl == "" {
			lbl = "snapshot"
		}
		out = append(out, fmt.Sprintf("%s\t%s (%s, %d/%d mods)",
			s.ID, lbl, s.CreatedAt.Local().Format("2006-01-02 15:04"), s.EnabledCount, s.ModCount))
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func completePackThenSettings(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return completePackIDs(toComplete)
	}
	if len(args) > 1 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	mgr := completionManager()
	if mgr == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	ms, exists, err := mgr.LoadModSettings(args[0])
	if err != nil || !exists {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	scope, _ := cmd.Flags().GetString("scope")
	entries := ms.ListSettings(scope)
	prefix := strings.ToLower(toComplete)
	var out []string
	for _, e := range entries {
		if prefix != "" && !strings.HasPrefix(strings.ToLower(e.Name), prefix) {
			continue
		}
		out = append(out, fmt.Sprintf("%s\t[%s] %s = %s", e.Name, e.Scope, e.TypeName, e.Value))
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

var configKeyCompletions = []string{
	"factorio-data-dir\tFactorio user data directory",
	"factorio-binary\tPath to Factorio executable",
	"launch-wrapper\tauto, direct, steam, or custom wrapper (e.g. gamemoderun steam-run)",
	"factorio-version\tDefault target Factorio version (e.g. 2.1)",
	"data-dir\tFMM data directory (packs, pool, cache.db)",
	"username\tFactorio Mod Portal username",
	"token\tFactorio Mod Portal auth token",
	"cache-ttl-hours\tAPI cache TTL in hours",
	"auto-sync-catalog\tAuto-sync Mod Portal catalog on startup when empty/stale",
	"auto-sync-interval-hours\tPeriodic background sync interval in hours (0 = startup only)",
	"link-mode\tLink strategy: auto, symlink, hardlink, reflink, copy",
	"workers\tConcurrent worker count (1-32)",
	"auto-backup\tBack up existing Factorio mods/ on first activate",
	"auto-sync-settings\tSync mod-settings.dat back in copy mode",
	"default-space-age\tEnable Space Age DLCs by default on new packs",
	"default-isolated-saves\tGive new packs isolated saves/ (Steam Cloud-safe via --config)",
	"default-portal-sort\tPortal sort: downloads, updated, score, name",
	"auto-resolve-deps\tAuto-resolve dependencies on install",
	"retention-enabled\tRetain superseded mod versions for rollback",
	"retention-days\tDays to keep superseded versions before pool prune",
	"retention-max-versions\tMax previous versions tracked per mod",
	"retention-max-snapshots\tMax CoW snapshots kept per pack",
	"retention-auto-snapshot\tAuto-snapshot pack before 'pack update'",
	"retention-auto-prune\tAuto-prune expired zips after updates",
	"compression-enabled\tEnable smart lossless compression & cold dedup",
	"compression-mode\tMode: auto (oxipng if available, else deflate-9), zip, oxipng, off",
	"compression-level\tCompression effort level (1-6, default 2)",
	"compression-min-size-mb\tSkip optimizing archives smaller than this MiB threshold",
	"compression-min-savings\tMinimum % savings required to replace a zip (1-90)",
	"compression-auto-optimize\tAuto-optimize newly downloaded zips on ingest",
	"compression-cold-dedup\tEnable file-level dedup for inactive/retained versions",
	"compression-auto-dedup\tAuto cold-dedup superseded versions after pack updates",
	"compression-oxipng-path\tOptional custom path to oxipng binary",
	"web-addr\tDefault listen address for fmm web (default 127.0.0.1:4777)",
	"web-open-browser\tAuto-open browser when starting fmm web",
	"web-cache-thumbnails\tCache Mod Portal thumbnail images locally on disk",
	"web-show-thumbnails\tShow Mod Portal thumbnail images in the Web UI",
	"web-thumbnail-cache-mb\tSoft disk budget for cached thumbnails in MiB (default 150)",
	"web-compact\tCompact mod list row density in Web/Desktop UI",
	"web-ui-scale\tUI scale percentage 75-130 (default 100)",
	"web-theme\tUI theme preset: prism, catppuccin-mocha, gruvbox, nord, tokyo-night, factorio, oled",
	"desktop-width\tInitial desktop window width in px (default 1120)",
	"desktop-height\tInitial desktop window height in px (default 720)",
	"desktop-start-state\tInitial desktop state: normal, maximised, fullscreen",
	"desktop-frameless\tHide OS window titlebar/borders in desktop app",
	"desktop-disable-dmabuf\tDisable WebKitGTK DMABUF renderer on Linux Wayland",
	"desktop-clear-wayland-hints\tClear GTK max-size hints for Wayland tiling/fullscreen",
	"desktop-debug-inspector\tOpen WebKit DevTools inspector on desktop startup",
}

func completeConfigSet(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return configKeyCompletions, cobra.ShellCompDirectiveNoFileComp
	}
	if len(args) == 1 {
		switch strings.ToLower(args[0]) {
		case "data-dir", "factorio-data-dir":
			return nil, cobra.ShellCompDirectiveFilterDirs
		case "factorio-binary", "compression-oxipng-path":
			return nil, cobra.ShellCompDirectiveDefault
		case "launch-wrapper":
			return completeLaunchWrapper(nil, nil, toComplete)
		case "compression-mode":
			return completeCompressionMode(nil, nil, toComplete)
		case "compression-level":
			return []string{"1\tFastest", "2\tBalanced (default)", "3\tBetter", "4\tThorough", "5\tVery thorough", "6\tMax effort"}, cobra.ShellCompDirectiveNoFileComp
		case "link-mode":
			return []string{
				"auto\tBest strategy for OS/filesystem",
				"reflink\tCopy-on-Write reflink (Btrfs/XFS/APFS)",
				"hardlink\tZero-copy hardlink",
				"symlink\tSymbolic link to pool",
				"copy\tIndependent file copy",
			}, cobra.ShellCompDirectiveNoFileComp
		case "default-portal-sort":
			return []string{"downloads", "updated", "score", "name"}, cobra.ShellCompDirectiveNoFileComp
		case "desktop-start-state":
			return []string{"normal", "maximised", "fullscreen"}, cobra.ShellCompDirectiveNoFileComp
		case "web-theme":
			return []string{
				"prism\tWarm charcoal + green (default)",
				"catppuccin-mocha\tCatppuccin Mocha",
				"gruvbox\tGruvbox Dark",
				"nord\tNord Polar Night",
				"tokyo-night\tTokyo Night",
				"factorio\tFactorio Industrial Amber",
				"oled\tPure OLED Black",
			}, cobra.ShellCompDirectiveNoFileComp
		case "auto-backup", "auto-backup-on-activate",
			"auto-sync-settings", "auto-sync-settings-back",
			"default-space-age", "default-isolated-saves", "auto-resolve-deps", "auto-sync-catalog",
			"retention-enabled", "retention-auto-snapshot", "retention-auto-prune",
			"compression-enabled", "compression-auto-optimize", "compression-cold-dedup", "compression-auto-dedup",
			"web-open-browser", "web-cache-thumbnails", "web-show-thumbnails", "web-compact",
			"desktop-frameless", "desktop-disable-dmabuf", "desktop-clear-wayland-hints", "desktop-debug-inspector":
			return []string{"true", "false"}, cobra.ShellCompDirectiveNoFileComp
		}
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}

func completeKeybindAction(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) != 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	kb := config.DefaultKeybinds()
	prefix := strings.ToLower(toComplete)
	var out []string
	for _, pair := range kb.All() {
		if prefix != "" && !strings.HasPrefix(strings.ToLower(pair[0]), prefix) {
			continue
		}
		out = append(out, fmt.Sprintf("%s\tdefault: %s", pair[0], pair[1]))
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func completeSettingScope(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return []string{
		"startup\tApplied when Factorio launches",
		"runtime-global\tMap-wide runtime settings",
		"runtime-per-user\tPer-player runtime settings",
	}, cobra.ShellCompDirectiveNoFileComp
}

func completeSettingType(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return []string{"auto", "bool", "int", "uint", "double", "string", "color"}, cobra.ShellCompDirectiveNoFileComp
}

func completePortalSort(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return []string{"downloads", "updated", "score", "name"}, cobra.ShellCompDirectiveNoFileComp
}

func completeCompressionMode(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return []string{
		"auto\tUse oxipng lossless PNG optimization if installed, else pure-Go DEFLATE-9",
		"zip\tPure-Go DEFLATE-9 repack only (byte-identical inner files)",
		"oxipng\tRequire oxipng lossless PNG optimization + DEFLATE-9",
		"off\tDisable archive recompression",
	}, cobra.ShellCompDirectiveNoFileComp
}

func completeLaunchWrapper(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return []string{
		"auto\tAuto-detect (uses steam-run on NixOS when available; instant, no Steam popup)",
		"steam\tLaunch through Steam (-applaunch 427520; overlay, Cloud sync & Steam Launch Options)",
		"direct\tRun native Factorio binary directly without wrapper/container",
		"steam-run\tExplicitly wrap with steam-run FHS environment",
	}, cobra.ShellCompDirectiveNoFileComp
}
