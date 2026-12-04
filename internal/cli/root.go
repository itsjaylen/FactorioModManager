package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
	"github.com/jaylen/factorio-modpackmanager/internal/resolver"
	"github.com/jaylen/factorio-modpackmanager/internal/tui"
)

type appContext struct {
	cfg    *config.Config
	cache  *portal.Cache
	portal *portal.Service
	mgr    *pack.Manager
}

func initApp() (*appContext, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	cache, err := portal.OpenCache(cfg.CacheDBPath())
	if err != nil {
		return nil, err
	}
	client := portal.NewClient()
	svc := portal.NewService(client, cache, time.Duration(cfg.CacheTTLHours)*time.Hour)
	mgr := pack.NewManager(cfg, svc)
	return &appContext{
		cfg:    cfg,
		cache:  cache,
		portal: svc,
		mgr:    mgr,
	}, nil
}

func (a *appContext) Close() {
	if a != nil && a.cache != nil {
		_ = a.cache.Close()
	}
}

// Execute builds and runs the root Cobra CLI command.
func Execute() error {
	rootCmd := NewRootCommand()
	return rootCmd.Execute()
}

// Version, Commit, and BuildDate are stamped at build time via -ldflags by the release workflow.
var (
	Version   = "dev"
	Commit    = "none"
	BuildDate = "unknown"
)

// NewRootCommand constructs the root Cobra command tree.
func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "fmm",
		Short:         "Factorio ModPack Manager — Prism-style isolated modpacks, cached Mod Portal API & local mod support",
		Version:       fmt.Sprintf("%s (commit %s, built %s)", Version, Commit, BuildDate),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			return tui.Run(app.mgr)
		},
	}

	root.AddCommand(
		newTUICmd(),
		newPackCmd(),
		newModCmd(),
		newSnapshotCmd(),
		newSettingsCmd(),
		newPortalCmd(),
		newPoolCmd(),
		newCacheCmd(),
		newConfigCmd(),
	)
	if webCmd := newWebCmd(); webCmd != nil {
		root.AddCommand(webCmd)
	}
	return root
}

func newTUICmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "Launch the interactive Prism-style terminal UI",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			return tui.Run(app.mgr)
		},
	}
}

// --- pack commands ---

func newPackCmd() *cobra.Command {
	packCmd := &cobra.Command{
		Use:     "pack",
		Aliases: []string{"packs", "p"},
		Short:   "Manage isolated Factorio modpacks",
	}

	// pack create
	var createVer, createDesc string
	var createSpaceAge, createIsolatedSaves bool
	createCmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a new isolated modpack",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			mf, err := app.mgr.CreatePack(args[0], createVer, createDesc, createSpaceAge)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("isolated-saves") {
				mf, err = app.mgr.SetIsolatedSaves(mf.ID, createIsolatedSaves)
				if err != nil {
					return err
				}
			}
			fmt.Printf("Created modpack %q (id: %s, Factorio %s)\n", mf.Name, mf.ID, mf.FactorioVersion)
			fmt.Printf("Mods directory: %s\n", app.mgr.PackModsDir(mf.ID))
			if mf.IsolatedSaves {
				fmt.Printf("Saves directory: %s (isolated — Steam Cloud-safe via `fmm pack launch %s`)\n", app.mgr.PackSavesDir(mf.ID), mf.ID)
			}
			return nil
		},
	}
	createCmd.Flags().StringVar(&createVer, "version", "", "Target Factorio version (default from config, e.g. 2.0)")
	createCmd.Flags().StringVar(&createDesc, "desc", "", "Optional modpack description")
	createCmd.Flags().BoolVar(&createSpaceAge, "space-age", true, "Enable Space Age DLC built-ins (space-age, quality, elevated-rails)")
	createCmd.Flags().BoolVar(&createIsolatedSaves, "isolated-saves", false, "Give this pack its own saves/ directory (Steam Cloud-safe via --config on launch)")

	// pack list
	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List all modpacks",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			packs, err := app.mgr.ListPacks()
			if err != nil {
				return err
			}
			if len(packs) == 0 {
				fmt.Println("No modpacks found. Create one with `fmm pack create <name>` or import your existing Factorio mods with `fmm pack import-dir <name>`.")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ACTIVE\tID\tNAME\tFACTORIO\tMODS (EN/TOT)\tLOCAL\tSAVES\tSETTINGS\tMODS DIR")
			for _, p := range packs {
				act := ""
				if p.IsActive {
					act = "★"
				}
				savesMode := "shared"
				if p.IsolatedSaves {
					savesMode = "isolated"
				}
				cfgStatus := "-"
				if p.HasSettings {
					cfgStatus = formatBytes(p.SettingsSize)
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d/%d\t%d\t%s\t%s\t%s\n",
					act, p.ID, p.Name, p.FactorioVersion, p.EnabledMods, p.TotalMods, p.LocalMods, savesMode, cfgStatus, p.ModsDir)
			}
			return tw.Flush()
		},
	}

	// pack info
	infoCmd := &cobra.Command{
		Use:               "info <pack>",
		Short:             "Show details and mods in a modpack",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			mf, warns, err := app.mgr.LoadAndReconcile(args[0])
			if err != nil {
				return err
			}
			fmt.Printf("Pack:     %s (%s)\n", mf.Name, mf.ID)
			fmt.Printf("Factorio: %s\n", mf.FactorioVersion)
			if mf.Description != "" {
				fmt.Printf("Desc:     %s\n", mf.Description)
			}
			fmt.Printf("Mods Dir: %s\n", app.mgr.PackModsDir(mf.ID))
			if mf.IsolatedSaves {
				fmt.Printf("Saves:    isolated (%s — Steam Cloud-safe via `fmm pack launch %s`)\n", app.mgr.PackSavesDir(mf.ID), mf.ID)
			} else {
				fmt.Printf("Saves:    shared (Factorio default / Steam Cloud)\n")
			}
			if ms, exists, err := app.mgr.LoadModSettings(mf.ID); err == nil && exists {
				all := ms.ListSettings("")
				startup := ms.ListSettings("startup")
				fmt.Printf("Settings: mod-settings.dat (%d total, %d startup — Factorio %s)\n", len(all), len(startup), ms.VersionString())
			} else if err != nil {
				fmt.Printf("Settings: mod-settings.dat present (unparsed: %v)\n", err)
			} else {
				fmt.Printf("Settings: none yet (Factorio creates mod-settings.dat on first launch or via `fmm settings set`)\n")
			}
			fmt.Printf("Active:   %v\n\n", app.cfg.ActivePack == mf.ID)
			printModsTable(mf)
			for _, w := range warns {
				fmt.Printf("Warning: %s\n", w)
			}
			return nil
		},
	}

	// pack clone
	cloneCmd := &cobra.Command{
		Use:               "clone <source-pack> <new-name>",
		Short:             "Clone an existing modpack (including local mods and mod-settings.dat)",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			mf, err := app.mgr.ClonePack(args[0], args[1])
			if err != nil {
				return err
			}
			fmt.Printf("Cloned %q -> %q (%s)\n", args[0], mf.Name, mf.ID)
			return nil
		},
	}

	// pack delete
	deleteCmd := &cobra.Command{
		Use:               "delete <pack>",
		Aliases:           []string{"rm"},
		Short:             "Delete a modpack permanently",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if err := app.mgr.DeletePack(args[0]); err != nil {
				return err
			}
			fmt.Printf("Deleted modpack %q.\n", args[0])
			return nil
		},
	}

	// pack activate
	activateCmd := &cobra.Command{
		Use:               "activate <pack>",
		Short:             "Activate a modpack as Factorio's live mods/ directory (safely backs up existing mods/)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			warnIfFactorioRunning()
			backup, err := app.mgr.ActivatePack(args[0])
			if err != nil {
				return err
			}
			if backup != "" {
				fmt.Printf("Backed up previous Factorio mods directory to: %s\n", backup)
			}
			fmt.Printf("Activated modpack %q -> %s\n", args[0], app.cfg.FactorioModsDir())
			return nil
		},
	}

	// pack launch
	var launchVia string
	launchCmd := &cobra.Command{
		Use:               "launch <pack> [--via auto|steam|direct|steam-run] [-- factorio-args...]",
		Short:             "Launch Factorio with --mod-directory pointing at this pack",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			c, err := app.mgr.LaunchPackWithWrapper(args[0], launchVia, args[1:])
			if err != nil {
				return err
			}
			viaLabel := strings.TrimSpace(launchVia)
			if viaLabel == "" {
				viaLabel = strings.TrimSpace(app.cfg.LaunchWrapper)
			}
			if viaLabel == "" {
				viaLabel = "auto"
			}
			fmt.Printf("Launched Factorio (PID %d, via %s) with --mod-directory %s\n", c.Process.Pid, viaLabel, app.mgr.PackModsDir(args[0]))
			return nil
		},
	}
	launchCmd.Flags().StringVar(&launchVia, "via", "", "Override launch_wrapper for this launch: auto, steam, direct, steam-run, or a custom wrapper")
	_ = launchCmd.RegisterFlagCompletionFunc("via", completeLaunchWrapper)

	// pack import-dir
	var importDirVer string
	importDirCmd := &cobra.Command{
		Use:   "import-dir <pack-name> [source-mods-dir]",
		Short: "Import an existing Factorio mods/ directory (defaults to ~/.factorio/mods), preserving local & unpacked mods",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			srcDir := app.cfg.FactorioModsDir()
			if len(args) == 2 {
				srcDir = args[1]
			}
			prog, finish := makeItemProgress("Importing")
			mf, warns, err := app.mgr.ImportModsDirWithProgress(args[0], srcDir, importDirVer, prog)
			finish()
			if err != nil {
				return err
			}
			fmt.Printf("Imported %d entries from %s into pack %q (%s, Factorio %s — zips pooled in %s)\n",
				len(mf.Mods), srcDir, mf.Name, mf.ID, mf.FactorioVersion, app.cfg.PoolDir())
			for _, w := range warns {
				fmt.Printf("Warning: %s\n", w)
			}
			return nil
		},
	}
	importDirCmd.Flags().StringVar(&importDirVer, "version", "", "Factorio version for the imported pack")

	// pack import
	var importName string
	var importNoDownload bool
	importCmd := &cobra.Command{
		Use:   "import <file>",
		Short: "Import a modpack from .fmmpack.json, .fmmpack.zip bundle, Factorio mod-list.json, or a Factorio save .zip",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			summary, err := app.mgr.ImportPack(context.Background(), args[0], importName, !importNoDownload, printProgress)
			if err != nil {
				return err
			}
			fmt.Printf("\nImported pack %q (%s) from %s\n", summary.Manifest.Name, summary.Manifest.ID, summary.SourceType)
			if len(summary.Bundled) > 0 {
				fmt.Printf("  Extracted local mods: %s\n", strings.Join(summary.Bundled, ", "))
			}
			if len(summary.Installed) > 0 {
				fmt.Printf("  Downloaded portal mods: %d\n", len(summary.Installed))
			}
			if len(summary.Skipped) > 0 {
				fmt.Printf("  Manifest-only (not downloaded): %d\n", len(summary.Skipped))
			}
			for _, u := range summary.Unresolved {
				fmt.Printf("  Unresolved: %s\n", u)
			}
			for _, w := range summary.Warnings {
				fmt.Printf("  Warning: %s\n", w)
			}
			return nil
		},
	}
	importCmd.Flags().StringVar(&importName, "name", "", "Override imported modpack name")
	importCmd.Flags().BoolVar(&importNoDownload, "no-download", false, "Only import the manifest without downloading portal mods")

	// pack export
	var exportIncludeLocal bool
	exportCmd := &cobra.Command{
		Use:               "export <pack> <output-file>",
		Short:             "Export a modpack as .json manifest or .zip bundle (optionally bundling local non-uploaded mods)",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenFile,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			out := args[1]
			if strings.HasSuffix(strings.ToLower(out), ".json") {
				if err := app.mgr.ExportJSON(args[0], out); err != nil {
					return err
				}
			} else {
				if err := app.mgr.ExportBundle(args[0], out, exportIncludeLocal); err != nil {
					return err
				}
			}
			fmt.Printf("Exported pack %q to %s\n", args[0], out)
			return nil
		},
	}
	exportCmd.Flags().BoolVar(&exportIncludeLocal, "include-local", true, "Bundle non-uploaded local mods inside .zip exports")

	// pack check
	checkCmd := &cobra.Command{
		Use:               "check <pack>",
		Short:             "Check enabled mods (builtin, portal, and local) for missing deps and conflicts",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			report, warns, err := app.mgr.CheckPack(args[0])
			if err != nil {
				return err
			}
			for _, w := range warns {
				fmt.Printf("WARN (disk): %s\n", w)
			}
			if len(report.Issues) == 0 {
				fmt.Printf("Pack %q is healthy: all enabled dependencies are satisfied and no conflicts found!\n", args[0])
				return nil
			}
			for _, iss := range report.Issues {
				prefix := "ERROR"
				if iss.Severity == resolver.SeverityWarning {
					prefix = "WARN "
				}
				fmt.Printf("[%s] %s\n", prefix, iss.Message)
			}
			if report.HasErrors() {
				fmt.Printf("\nRun `fmm pack fix-deps %s` to auto-enable disabled deps and download missing portal deps.\n", args[0])
			}
			return nil
		},
	}

	// pack fix-deps
	fixDepsCmd := &cobra.Command{
		Use:               "fix-deps <pack>",
		Short:             "Enable disabled required deps and download missing portal deps (gracefully skips non-uploaded mods)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			res, err := app.mgr.FixDependencies(context.Background(), args[0], printProgress)
			printInstallResult(res)
			return err
		},
	}

	// pack update
	var checkOnly, showChangelog bool
	updateCmd := &cobra.Command{
		Use:               "update <pack>",
		Short:             "Check for or install portal updates (skips pinned & local mods; pass --changelog to preview notes)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if checkOnly {
				statuses, err := app.mgr.CheckUpdates(context.Background(), args[0], true)
				if err != nil {
					return err
				}
				printUpdateStatuses(statuses)
				if showChangelog {
					printUpdateChangelogs(statuses)
				}
				return nil
			}
			statuses, updated, err := app.mgr.UpdateMods(context.Background(), args[0], printProgress)
			printUpdateStatuses(statuses)
			if showChangelog {
				printUpdateChangelogs(statuses)
			}
			if len(updated) > 0 {
				fmt.Printf("\nUpdated %d mod(s):\n", len(updated))
				for _, u := range updated {
					fmt.Printf("  ✓ %s\n", u)
				}
			} else if err == nil {
				fmt.Println("\nAll unpinned portal mods are already up to date.")
			}
			return err
		},
	}
	updateCmd.Flags().BoolVar(&checkOnly, "check", false, "Only check for updates without downloading")
	updateCmd.Flags().BoolVar(&showChangelog, "changelog", false, "Display Mod Portal changelogs for available updates")

	// pack set-version
	setVersionCmd := &cobra.Command{
		Use:               "set-version <pack> <factorio-version>",
		Short:             "Change a modpack's target Factorio version (e.g. 2.1)",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			mf, err := app.mgr.SetPackVersion(args[0], args[1])
			if err != nil {
				return err
			}
			fmt.Printf("Updated pack %q (%s) target Factorio version to %s.\n", mf.Name, mf.ID, mf.FactorioVersion)
			return nil
		},
	}

	// pack copy-settings
	copySettingsCmd := &cobra.Command{
		Use:               "copy-settings <from-pack> <to-pack>",
		Short:             "Copy mod-settings.dat (startup & runtime mod configs) from one pack to another",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeTwoPacks,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if err := app.mgr.CopySettings(args[0], args[1]); err != nil {
				return err
			}
			fmt.Printf("Copied mod-settings.dat from %q -> %q.\n", args[0], args[1])
			return nil
		},
	}

	// pack diff
	diffCmd := &cobra.Command{
		Use:               "diff <pack-a> <pack-b>",
		Short:             "Compare mods and mod-settings.dat between two modpacks",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeTwoPacks,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			rep, err := app.mgr.DiffPacks(args[0], args[1])
			if err != nil {
				return err
			}
			printDiffReport(rep)
			return nil
		},
	}

	// pack sync-save
	var syncExact, syncNoDownload, syncPin bool
	syncSaveCmd := &cobra.Command{
		Use:               "sync-save <pack> <save.zip>",
		Short:             "Sync an existing modpack's mods & versions to match a Factorio save .zip (auto-snapshots first)",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenFile,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			res, err := app.mgr.SyncPackToSave(context.Background(), args[0], args[1], pack.SyncSaveOptions{
				ExactVersions:   syncExact,
				DownloadMissing: !syncNoDownload,
				PinMatched:      syncPin,
			}, printProgress)
			if res != nil {
				fmt.Printf("\nSynced pack %q to save %s (%d mod(s) in save):\n", args[0], args[1], res.SaveModCount)
				if len(res.Enabled) > 0 {
					fmt.Printf("  Enabled:   %s\n", strings.Join(res.Enabled, ", "))
				}
				if len(res.Disabled) > 0 {
					fmt.Printf("  Disabled:  %s\n", strings.Join(res.Disabled, ", "))
				}
				if len(res.Installed) > 0 {
					fmt.Printf("  Installed: %s\n", strings.Join(res.Installed, ", "))
				}
				if len(res.VersionChanged) > 0 {
					fmt.Printf("  Switched:  %s\n", strings.Join(res.VersionChanged, ", "))
				}
				for _, u := range res.Unresolved {
					fmt.Printf("  Unresolved: %s\n", u)
				}
				for _, w := range res.Warnings {
					fmt.Printf("  Warning:   %s\n", w)
				}
			}
			return err
		},
	}
	syncSaveCmd.Flags().BoolVar(&syncExact, "exact", true, "Match exact mod versions recorded in the save")
	syncSaveCmd.Flags().BoolVar(&syncNoDownload, "no-download", false, "Only enable/disable already-installed mods without downloading")
	syncSaveCmd.Flags().BoolVar(&syncPin, "pin", false, "Pin synced mods to the save's exact versions")

	// pack set-isolated-saves
	setIsolatedSavesCmd := &cobra.Command{
		Use:               "set-isolated-saves <pack> <true|false>",
		Short:             "Toggle Steam Cloud-safe per-pack isolated saves (uses --config on launch; never touches ~/.factorio/saves)",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenBool,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			b, err := strconv.ParseBool(args[1])
			if err != nil {
				return fmt.Errorf("expected true or false, got %q", args[1])
			}
			mf, err := app.mgr.SetIsolatedSaves(args[0], b)
			if err != nil {
				return err
			}
			if mf.IsolatedSaves {
				fmt.Printf("Enabled isolated saves for pack %q -> %s\n", mf.ID, app.mgr.PackSavesDir(mf.ID))
				fmt.Printf("Launch via `fmm pack launch %s` (or TUI `L`) to use isolated saves safely without affecting Steam Cloud.\n", mf.ID)
			} else {
				fmt.Printf("Disabled isolated saves for pack %q (will use Factorio's default Steam-synced saves directory).\n", mf.ID)
			}
			return nil
		},
	}

	// pack saves
	savesCmd := &cobra.Command{
		Use:               "saves <pack>",
		Short:             "List saves stored in a pack's isolated saves directory",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			saves, isolated, err := app.mgr.ListPackSaves(args[0])
			if err != nil {
				return err
			}
			if !isolated {
				fmt.Printf("Pack %q uses Factorio's shared default saves directory (Steam Cloud-synced).\n", args[0])
				fmt.Printf("Run `fmm pack set-isolated-saves %s true` to isolate its saves safely.\n", args[0])
				return nil
			}
			if len(saves) == 0 {
				fmt.Printf("No saves yet in %s\n", app.mgr.PackSavesDir(args[0]))
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "SAVE\tSIZE\tMODIFIED")
			for _, s := range saves {
				fmt.Fprintf(tw, "%s\t%s\t%s\n", s.Name, formatBytes(s.Size), s.ModTime.Local().Format("2006-01-02 15:04"))
			}
			return tw.Flush()
		},
	}

	packCmd.AddCommand(
		createCmd, listCmd, infoCmd, cloneCmd, deleteCmd, setVersionCmd, copySettingsCmd,
		activateCmd, launchCmd, importDirCmd, importCmd, exportCmd,
		checkCmd, fixDepsCmd, updateCmd, diffCmd, syncSaveCmd, setIsolatedSavesCmd, savesCmd,
		newDiagnoseCmd(), newBisectCmd(), newPresetCmd(),
	)
	return packCmd
}

// --- settings commands ---

func newSettingsCmd() *cobra.Command {
	settingsCmd := &cobra.Command{
		Use:     "settings",
		Aliases: []string{"setting", "cfg"},
		Short:   "Inspect, edit, copy, or export Factorio mod-settings.dat (startup & runtime settings) externally",
	}

	// settings list
	var listScope, listFilter string
	listCmd := &cobra.Command{
		Use:               "list <pack>",
		Aliases:           []string{"ls"},
		Short:             "List mod settings saved inside a pack's mod-settings.dat",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			ms, exists, err := app.mgr.LoadModSettings(args[0])
			if err != nil {
				return err
			}
			if !exists {
				fmt.Printf("Pack %q has no mod-settings.dat yet.\n", args[0])
				return nil
			}
			entries := ms.ListSettings(listScope)
			flt := strings.ToLower(strings.TrimSpace(listFilter))
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "SCOPE\tSETTING\tTYPE\tVALUE")
			shown := 0
			for _, e := range entries {
				if flt != "" && !strings.Contains(strings.ToLower(e.Name), flt) && !strings.Contains(strings.ToLower(e.Value), flt) {
					continue
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", e.Scope, e.Name, e.TypeName, e.Value)
				shown++
			}
			_ = tw.Flush()
			fmt.Printf("\nShowing %d setting(s) from %s (Factorio %s)\n", shown, app.mgr.ModSettingsPath(args[0]), ms.VersionString())
			return nil
		},
	}
	listCmd.Flags().StringVar(&listScope, "scope", "", "Filter by scope: startup, runtime-global, or runtime-per-user")
	listCmd.Flags().StringVar(&listFilter, "filter", "", "Filter settings containing substring")
	_ = listCmd.RegisterFlagCompletionFunc("scope", completeSettingScope)

	// settings set
	var setScope, setType string
	setCmd := &cobra.Command{
		Use:               "set <pack> <setting-name> <value>",
		Short:             "Edit (or add) a mod setting in a pack's mod-settings.dat (auto-backs up mod-settings.dat.bak)",
		Args:              cobra.ExactArgs(3),
		ValidArgsFunction: completePackThenSettings,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			ms, _, err := app.mgr.LoadModSettings(args[0])
			if err != nil {
				return err
			}
			if err := ms.SetSetting(setScope, args[1], args[2], setType); err != nil {
				return err
			}
			if err := app.mgr.SaveModSettings(args[0], ms); err != nil {
				return err
			}
			entry, _ := ms.GetSetting(setScope, args[1])
			fmt.Printf("Saved [%s] %s = %s (%s) to %s\n", entry.Scope, entry.Name, entry.Value, entry.TypeName, app.mgr.ModSettingsPath(args[0]))
			return nil
		},
	}
	setCmd.Flags().StringVar(&setScope, "scope", "startup", "Setting scope: startup, runtime-global, or runtime-per-user")
	setCmd.Flags().StringVar(&setType, "type", "auto", "Value type: auto (preserves existing type), bool, int, uint, double, string, color")
	_ = setCmd.RegisterFlagCompletionFunc("scope", completeSettingScope)
	_ = setCmd.RegisterFlagCompletionFunc("type", completeSettingType)

	// settings delete
	var delScope string
	delCmd := &cobra.Command{
		Use:               "delete <pack> <setting-name>",
		Aliases:           []string{"rm", "reset"},
		Short:             "Remove a setting from mod-settings.dat so Factorio resets it to the mod default",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenSettings,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			ms, exists, err := app.mgr.LoadModSettings(args[0])
			if err != nil {
				return err
			}
			if !exists {
				return fmt.Errorf("pack %q has no mod-settings.dat", args[0])
			}
			if !ms.DeleteSetting(delScope, args[1]) {
				return fmt.Errorf("setting %q not found in scope %q", args[1], delScope)
			}
			if err := app.mgr.SaveModSettings(args[0], ms); err != nil {
				return err
			}
			fmt.Printf("Removed [%s] %s from %s (mod will use default).\n", delScope, args[1], app.mgr.ModSettingsPath(args[0]))
			return nil
		},
	}
	delCmd.Flags().StringVar(&delScope, "scope", "startup", "Setting scope: startup, runtime-global, or runtime-per-user")
	_ = delCmd.RegisterFlagCompletionFunc("scope", completeSettingScope)

	// settings copy
	copyCmd := &cobra.Command{
		Use:               "copy <from-pack> <to-pack>",
		Short:             "Copy mod-settings.dat from one pack to another",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeTwoPacks,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if err := app.mgr.CopySettings(args[0], args[1]); err != nil {
				return err
			}
			fmt.Printf("Copied mod-settings.dat from %q -> %q.\n", args[0], args[1])
			return nil
		},
	}

	// settings export
	exportCmd := &cobra.Command{
		Use:               "export <pack> <output.json>",
		Short:             "Export decoded mod-settings.dat to human-readable JSON",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenFile,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			ms, exists, err := app.mgr.LoadModSettings(args[0])
			if err != nil {
				return err
			}
			if !exists {
				return fmt.Errorf("pack %q has no mod-settings.dat", args[0])
			}
			raw, err := ms.ExportJSON()
			if err != nil {
				return err
			}
			if err := os.WriteFile(args[1], raw, 0o644); err != nil {
				return err
			}
			fmt.Printf("Exported decoded mod-settings.dat for %q to %s\n", args[0], args[1])
			return nil
		},
	}

	settingsCmd.AddCommand(listCmd, setCmd, delCmd, copyCmd, exportCmd)
	return settingsCmd
}

// --- mod commands ---

func newModCmd() *cobra.Command {
	modCmd := &cobra.Command{
		Use:     "mod",
		Aliases: []string{"mods", "m"},
		Short:   "Enable, disable, install, add local, or remove mods inside a modpack",
	}

	listCmd := &cobra.Command{
		Use:               "list <pack>",
		Aliases:           []string{"ls"},
		Short:             "List all mods in a modpack",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			mf, warns, err := app.mgr.LoadAndReconcile(args[0])
			if err != nil {
				return err
			}
			printModsTable(mf)
			for _, w := range warns {
				fmt.Printf("Warning: %s\n", w)
			}
			return nil
		},
	}

	enableCmd := &cobra.Command{
		Use:               "enable <pack> <mod...>",
		Short:             "Enable one or more mods in a modpack",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completePackThenMods("disabled", true),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			warnIfFactorioRunning()
			if _, err := app.mgr.SetModsEnabled(args[0], args[1:], true); err != nil {
				return err
			}
			fmt.Printf("Enabled %s in pack %q.\n", strings.Join(args[1:], ", "), args[0])
			return nil
		},
	}

	var disableCascade, disableWithOrphans bool
	disableCmd := &cobra.Command{
		Use:               "disable <pack> <mod...>",
		Short:             "Disable one or more mods in a modpack (pass --cascade to also disable dependent mods)",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completePackThenMods("enabled", true),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			warnIfFactorioRunning()
			if disableCascade || disableWithOrphans {
				res, err := app.mgr.DisableModsCascade(args[0], args[1:], disableWithOrphans)
				if err != nil {
					return err
				}
				fmt.Printf("Disabled %s in pack %q.\n", strings.Join(res.Requested, ", "), args[0])
				if len(res.CascadeDependents) > 0 {
					fmt.Printf("  Cascade-disabled %d dependent mod(s): %s\n", len(res.CascadeDependents), strings.Join(res.CascadeDependents, ", "))
				}
				if len(res.OrphanedLibs) > 0 {
					fmt.Printf("  Disabled %d newly orphaned library mod(s): %s\n", len(res.OrphanedLibs), strings.Join(res.OrphanedLibs, ", "))
				}
				return nil
			}
			if _, err := app.mgr.SetModsEnabled(args[0], args[1:], false); err != nil {
				return err
			}
			fmt.Printf("Disabled %s in pack %q.\n", strings.Join(args[1:], ", "), args[0])
			return nil
		},
	}
	disableCmd.Flags().BoolVar(&disableCascade, "cascade", false, "Also disable all enabled mods that transitively depend on the target mod(s)")
	disableCmd.Flags().BoolVar(&disableWithOrphans, "with-orphans", false, "Also disable library/graphics mods that become unused orphans")

	toggleCmd := &cobra.Command{
		Use:               "toggle <pack> <mod>",
		Short:             "Toggle a mod's enabled state",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenMods("all", false),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			warnIfFactorioRunning()
			enabled, err := app.mgr.ToggleMod(args[0], args[1])
			if err != nil {
				return err
			}
			state := "disabled"
			if enabled {
				state = "enabled"
			}
			fmt.Printf("%s is now %s in pack %q.\n", args[1], state, args[0])
			return nil
		},
	}

	var noDeps bool
	installCmd := &cobra.Command{
		Use:               "install <pack> <mod...>",
		Aliases:           []string{"add"},
		Short:             "Download and install mod(s) from the Factorio Mod Portal with automatic dependency resolution",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			res, err := app.mgr.InstallMods(context.Background(), args[0], args[1:], nil, !noDeps, printProgress)
			printInstallResult(res)
			return err
		},
	}
	installCmd.Flags().BoolVar(&noDeps, "no-deps", false, "Skip automatic dependency resolution")

	var localSymlink bool
	addLocalCmd := &cobra.Command{
		Use:               "add-local <pack> <path-to-zip-or-dir>",
		Short:             "Add a non-uploaded local mod (.zip archive or unpacked directory) to a modpack",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenFile,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			entry, err := app.mgr.AddLocalMod(args[0], args[1], localSymlink)
			if err != nil {
				return err
			}
			kind := "zip"
			if entry.IsDir {
				kind = "unpacked directory"
			}
			fmt.Printf("Added local mod %s (%s) [%s] to pack %q.\n", entry.Name, entry.Version, kind, args[0])
			if report, _, err := app.mgr.CheckPack(args[0]); err == nil && len(report.Issues) > 0 {
				fmt.Println("Dependency notices:")
				for _, iss := range report.Issues {
					if iss.Mod == entry.Name || iss.Target == entry.Name {
						fmt.Printf("  - %s\n", iss.Message)
					}
				}
			}
			return nil
		},
	}
	addLocalCmd.Flags().BoolVar(&localSymlink, "symlink", false, "Symlink instead of copying (ideal for active local mod development)")

	removeCmd := &cobra.Command{
		Use:               "remove <pack> <mod>",
		Aliases:           []string{"rm"},
		Short:             "Remove a mod from a modpack",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenMods("non-builtin", false),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if err := app.mgr.RemoveMod(args[0], args[1]); err != nil {
				return err
			}
			fmt.Printf("Removed %q from pack %q.\n", args[1], args[0])
			return nil
		},
	}

	historyCmd := &cobra.Command{
		Use:               "history <pack> [mod]",
		Short:             "Show retained previous mod versions available for rollback",
		Args:              cobra.RangeArgs(1, 2),
		ValidArgsFunction: completePackThenMods("non-builtin", false),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			mf, _, err := app.mgr.LoadAndReconcile(args[0])
			if err != nil {
				return err
			}
			var modNames []string
			if len(args) == 2 {
				modNames = []string{args[1]}
			} else {
				for name, mod := range mf.Mods {
					if mod.Source != pack.SourceBuiltin {
						modNames = append(modNames, name)
					}
				}
				sort.Strings(modNames)
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "MOD\tCURRENT\tROLLBACK VERSION\tREPLACED AT\tRETAIN UNTIL")
			found := 0
			for _, name := range modNames {
				cands, err := app.mgr.ModRollbackCandidates(mf.ID, name)
				if err != nil || len(cands) == 0 {
					continue
				}
				curVer := mf.Mods[name].Version
				for _, c := range cands {
					repStr := "-"
					if !c.ReplacedAt.IsZero() {
						repStr = c.ReplacedAt.Local().Format("2006-01-02 15:04")
					}
					retStr := "-"
					if !c.RetainUntil.IsZero() {
						retStr = c.RetainUntil.Local().Format("2006-01-02")
					}
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", name, curVer, c.Version, repStr, retStr)
					found++
				}
			}
			_ = tw.Flush()
			if found == 0 {
				fmt.Println("No retained previous versions found in the Mod Cache Pool.")
			}
			return nil
		},
	}

	rollbackCmd := &cobra.Command{
		Use:               "rollback <pack> <mod> [version]",
		Short:             "Roll back a mod to its previous (or specified) retained version from the Mod Cache Pool",
		Args:              cobra.RangeArgs(2, 3),
		ValidArgsFunction: completePackThenMods("rollback", false),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			targetVer := ""
			if len(args) == 3 {
				targetVer = args[2]
			}
			fromV, toV, err := app.mgr.RollbackMod(args[0], args[1], targetVer)
			if err != nil {
				return err
			}
			fmt.Printf("Rolled back %s in pack %q: %s -> %s (instant from Mod Cache Pool)\n", args[1], args[0], fromV, toV)
			return nil
		},
	}

	pinCmd := &cobra.Command{
		Use:               "pin <pack> <mod> [version]",
		Short:             "Pin a mod at its current (or specified) version so `pack update` skips it",
		Args:              cobra.RangeArgs(2, 3),
		ValidArgsFunction: completePackThenMods("non-builtin", false),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if len(args) == 3 {
				res, err := app.mgr.InstallMods(context.Background(), args[0], []string{args[1] + "@" + args[2]}, nil, false, printProgress)
				printInstallResult(res)
				if err != nil {
					return err
				}
				fmt.Printf("Pinned %s at version %s in pack %q.\n", args[1], args[2], args[0])
				return nil
			}
			e, err := app.mgr.SetModPinned(args[0], args[1], true)
			if err != nil {
				return err
			}
			fmt.Printf("Pinned %s at version %s in pack %q (will be skipped by `pack update`).\n", e.Name, e.Version, args[0])
			return nil
		},
	}

	unpinCmd := &cobra.Command{
		Use:               "unpin <pack> <mod>",
		Short:             "Unpin a mod so `pack update` can update it again",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenMods("non-builtin", false),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			e, err := app.mgr.SetModPinned(args[0], args[1], false)
			if err != nil {
				return err
			}
			fmt.Printf("Unpinned %s in pack %q.\n", e.Name, args[0])
			return nil
		},
	}

	var treeOrphans, treeStandalone, treeRoots, treeShared, treeSummary, treeNoOptional bool
	var treeDepth int
	var treeDotOut, treeHTMLOut string
	treeCmd := &cobra.Command{
		Use:               "tree <pack> [mod]",
		Aliases:           []string{"why", "deps"},
		Short:             "Explore mod dependencies: --orphans, --standalone, --roots, --shared, --html interactive graph, --dot, or single-mod why",
		Args:              cobra.RangeArgs(1, 2),
		ValidArgsFunction: completePackThenMods("all", false),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if len(args) == 2 {
				why, err := app.mgr.WhyMod(args[0], args[1])
				if err != nil {
					return err
				}
				printWhyMod(why)
				return nil
			}
			tree, err := app.mgr.BuildDepTree(args[0])
			if err != nil {
				return err
			}
			includeOpt := !treeNoOptional

			if treeHTMLOut != "" {
				doc := pack.ExportDepGraphHTML(tree, includeOpt)
				if err := os.WriteFile(treeHTMLOut, []byte(doc), 0o644); err != nil {
					return err
				}
				fmt.Printf("Wrote interactive dependency graph explorer (%d mods) -> %s\n", len(tree.EnabledMods), treeHTMLOut)
				fmt.Printf("Open %s in your browser to search, filter (Roots/Standalone/Stray/Shared), and click nodes.\n", treeHTMLOut)
				return nil
			}
			if treeDotOut != "" {
				dot := pack.ExportDepGraphDOT(tree, includeOpt)
				if treeDotOut == "-" {
					fmt.Print(dot)
					return nil
				}
				if err := os.WriteFile(treeDotOut, []byte(dot), 0o644); err != nil {
					return err
				}
				fmt.Printf("Wrote Graphviz DOT graph (%d mods) -> %s (render with: dot -Tsvg %s -o deps.svg)\n", len(tree.EnabledMods), treeDotOut, treeDotOut)
				return nil
			}
			if treeOrphans {
				printDepListTable(fmt.Sprintf("Suspected Stray / Unused Library Mods in %q (%d)", tree.PackID, len(tree.UnusedLibraries)), tree, tree.UnusedLibraries)
				return nil
			}
			if treeStandalone {
				printDepListTable(fmt.Sprintf("Standalone Mods in %q (0 deps, 0 dependents — %d)", tree.PackID, len(tree.Standalone)), tree, tree.Standalone)
				return nil
			}
			if treeRoots {
				printDepListTable(fmt.Sprintf("Top-Level Root Mods in %q (%d)", tree.PackID, len(tree.Roots)), tree, tree.Roots)
				return nil
			}
			if treeShared {
				printDepListTable(fmt.Sprintf("Shared Library Mods in %q (required by >=2 mods — %d)", tree.PackID, len(tree.SharedLibs)), tree, tree.SharedLibs)
				return nil
			}
			// Auto-switch to compact summary for large packs (>40 enabled mods) unless --depth was explicitly requested.
			if treeSummary || (len(tree.EnabledMods) > 40 && !cmd.Flags().Changed("depth")) {
				printDepSummary(tree)
				return nil
			}
			printDepTree(tree, treeDepth, includeOpt)
			return nil
		},
	}
	treeCmd.Flags().BoolVar(&treeOrphans, "orphans", false, "List suspected stray/unused library or graphics mods nothing requires")
	treeCmd.Flags().BoolVar(&treeOrphans, "stray", false, "Alias for --orphans")
	treeCmd.Flags().BoolVar(&treeStandalone, "standalone", false, "List standalone mods (0 non-builtin deps and 0 dependents)")
	treeCmd.Flags().BoolVar(&treeRoots, "roots", false, "List top-level root mods nothing depends on")
	treeCmd.Flags().BoolVar(&treeShared, "shared", false, "List shared libraries sorted by how many mods depend on them")
	treeCmd.Flags().BoolVar(&treeSummary, "summary", false, "Print a compact overview instead of an expanded ASCII tree")
	treeCmd.Flags().IntVar(&treeDepth, "depth", 0, "Max tree depth (0 = full; collapses repeated subtrees automatically)")
	treeCmd.Flags().BoolVar(&treeNoOptional, "no-optional", false, "Hide optional dependencies in tree/graph output")
	treeCmd.Flags().StringVar(&treeDotOut, "dot", "", "Export Graphviz DOT graph to file (or '-' for stdout)")
	treeCmd.Flags().StringVar(&treeHTMLOut, "html", "", "Export self-contained interactive browser HTML dependency explorer")

	modCmd.AddCommand(listCmd, enableCmd, disableCmd, toggleCmd, installCmd, addLocalCmd, removeCmd, historyCmd, rollbackCmd, pinCmd, unpinCmd, treeCmd, newPruneOrphansCmd())
	return modCmd
}

// --- snapshot commands ---

func newSnapshotCmd() *cobra.Command {
	snapCmd := &cobra.Command{
		Use:     "snapshot",
		Aliases: []string{"snapshots", "snap"},
		Short:   "Create, list, restore, or delete Copy-on-Write deduplicated modpack snapshots",
	}

	var snapLabel string
	createCmd := &cobra.Command{
		Use:               "create <pack>",
		Short:             "Create a deduplicated CoW snapshot of a modpack (mods, versions, mod-list.json, mod-settings.dat)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			prog, finish := makeItemProgress("Snapshotting")
			snap, err := app.mgr.CreateSnapshotWithProgress(args[0], snapLabel, prog)
			finish()
			if err != nil {
				return err
			}
			fmt.Printf("Created snapshot %s for pack %q (%d mods, settings=%v, CoW reflinks=%d, copied=%d)\n",
				snap.ID, snap.PackID, snap.ModCount, snap.HasSettings, snap.CoWFiles, snap.RegularFiles)
			return nil
		},
	}
	createCmd.Flags().StringVar(&snapLabel, "label", "", "Optional label for the snapshot (e.g. before-update)")

	listCmd := &cobra.Command{
		Use:               "list <pack>",
		Aliases:           []string{"ls"},
		Short:             "List snapshots for a modpack",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			snaps, err := app.mgr.ListSnapshots(args[0])
			if err != nil {
				return err
			}
			if len(snaps) == 0 {
				fmt.Printf("No snapshots found for pack %q. Create one with `fmm snapshot create %s`.\n", args[0], args[0])
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tLABEL\tCREATED\tMODS (EN/TOT)\tSETTINGS\tCOW FILES")
			for _, s := range snaps {
				lbl := s.Label
				if lbl == "" {
					lbl = "-"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%d/%d\t%v\t%d\n",
					s.ID, lbl, s.CreatedAt.Local().Format("2006-01-02 15:04:05"), s.EnabledCount, s.ModCount, s.HasSettings, s.CoWFiles)
			}
			return tw.Flush()
		},
	}

	restoreCmd := &cobra.Command{
		Use:               "restore <pack> <snapshot-id>",
		Short:             "Restore an entire modpack (all mod versions, mod-list.json, mod-settings.dat) from a snapshot",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenSnapshots,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			prog, finish := makeItemProgress("Restoring")
			mf, warns, err := app.mgr.RestoreSnapshotWithProgress(args[0], args[1], prog)
			finish()
			if err != nil {
				return err
			}
			fmt.Printf("Restored pack %q (%s) to snapshot %s!\n", mf.Name, mf.ID, args[1])
			for _, w := range warns {
				fmt.Printf("  Warning: %s\n", w)
			}
			return nil
		},
	}

	deleteCmd := &cobra.Command{
		Use:               "delete <pack> <snapshot-id>",
		Aliases:           []string{"rm"},
		Short:             "Delete a modpack snapshot",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenSnapshots,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if err := app.mgr.DeleteSnapshot(args[0], args[1]); err != nil {
				return err
			}
			fmt.Printf("Deleted snapshot %s from pack %q.\n", args[1], args[0])
			return nil
		},
	}

	diffCmd := &cobra.Command{
		Use:               "diff <pack> <snapshot-id> [snapshot-id-2]",
		Short:             "Diff mods and mod-settings.dat between a snapshot and current pack (or between two snapshots)",
		Args:              cobra.RangeArgs(2, 3),
		ValidArgsFunction: completePackThenTwoSnapshots,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			snap2 := ""
			if len(args) == 3 {
				snap2 = args[2]
			}
			rep, err := app.mgr.DiffSnapshot(args[0], args[1], snap2)
			if err != nil {
				return err
			}
			printDiffReport(rep)
			return nil
		},
	}

	snapCmd.AddCommand(createCmd, listCmd, restoreCmd, diffCmd, deleteCmd)
	return snapCmd
}

// --- portal commands ---

func newPortalCmd() *cobra.Command {
	portalCmd := &cobra.Command{
		Use:   "portal",
		Short: "Sync, search, and inspect mods on the Factorio Mod Portal (cached locally in SQLite)",
	}

	var syncVer string
	var syncForce bool
	syncCmd := &cobra.Command{
		Use:   "sync",
		Short: "Fetch and cache the Factorio Mod Portal catalog in SQLite",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if syncVer == "" {
				syncVer = app.cfg.FactorioVersion
			}
			fmt.Printf("Syncing Factorio %s Mod Portal catalog...\n", syncVer)
			count, fetched, err := app.portal.SyncCatalog(context.Background(), syncVer, syncForce)
			if err != nil {
				return err
			}
			if fetched {
				fmt.Printf("Cached %d mods into %s\n", count, app.cfg.CacheDBPath())
			} else {
				fmt.Printf("Local cache is already fresh (%d mods). Pass --force to refresh.\n", count)
			}
			return nil
		},
	}
	syncCmd.Flags().StringVar(&syncVer, "version", "", "Factorio version filter (default from config, e.g. 2.0)")
	syncCmd.Flags().BoolVar(&syncForce, "force", false, "Force refresh even if cache TTL has not expired")

	var searchVer, searchSort string
	var searchLimit int
	searchCmd := &cobra.Command{
		Use:   "search [query]",
		Short: "Search the locally cached Factorio Mod Portal catalog",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			q := ""
			if len(args) == 1 {
				q = args[0]
			}
			stats, _ := app.cache.Stats(context.Background())
			if stats.CatalogCount == 0 {
				fmt.Println("Cache is empty; syncing Factorio Mod Portal catalog first...")
				fv := searchVer
				if fv == "" {
					fv = app.cfg.FactorioVersion
				}
				if _, _, err := app.portal.SyncCatalog(context.Background(), fv, true); err != nil {
					return err
				}
			}
			mods, total, err := app.portal.Search(context.Background(), portal.SearchOptions{
				Query:           q,
				FactorioVersion: searchVer,
				SortBy:          searchSort,
				Limit:           searchLimit,
			})
			if err != nil {
				return err
			}
			fmt.Printf("Showing %d of %d matches:\n\n", len(mods), total)
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tTITLE\tVERSION\tDOWNLOADS\tOWNER")
			for _, m := range mods {
				ver := "-"
				if m.LatestRelease != nil {
					ver = m.LatestRelease.Version
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\n", m.Name, m.Title, ver, m.DownloadsCount, m.Owner)
			}
			return tw.Flush()
		},
	}
	searchCmd.Flags().StringVar(&searchVer, "version", "", "Filter by Factorio version (e.g. 2.0)")
	searchCmd.Flags().StringVar(&searchSort, "sort", "downloads", "Sort order: downloads, updated, score, name")
	searchCmd.Flags().IntVar(&searchLimit, "limit", 25, "Maximum number of results to display")
	_ = searchCmd.RegisterFlagCompletionFunc("sort", completePortalSort)

	var infoRefresh bool
	infoCmd := &cobra.Command{
		Use:   "info <mod-name>",
		Short: "Show detailed Mod Portal information for a mod (cached)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			mod, err := app.portal.GetModFull(context.Background(), args[0], infoRefresh)
			if err != nil {
				if errors.Is(err, portal.ErrModNotFound) {
					fmt.Printf("Mod %q was not found on the Factorio Mod Portal (it may be a local/non-uploaded mod).\n", args[0])
					return nil
				}
				return err
			}
			fmt.Printf("Name:      %s\n", mod.Name)
			fmt.Printf("Title:     %s\n", mod.Title)
			fmt.Printf("Owner:     %s\n", mod.Owner)
			fmt.Printf("Category:  %s\n", mod.Category)
			fmt.Printf("Downloads: %d\n", mod.DownloadsCount)
			if mod.Homepage != "" {
				fmt.Printf("Homepage:  %s\n", mod.Homepage)
			}
			if mod.Summary != "" {
				fmt.Printf("Summary:   %s\n", mod.Summary)
			}
			fmt.Printf("\nRecent Releases (%d total):\n", len(mod.Releases))
			start := max(0, len(mod.Releases)-5)
			for i := len(mod.Releases) - 1; i >= start; i-- {
				r := mod.Releases[i]
				fmt.Printf("  - %s (Factorio %s) [%s] deps: %s\n",
					r.Version, r.InfoJSON.FactorioVersion, r.ReleasedAt, strings.Join(r.InfoJSON.Dependencies, ", "))
			}
			return nil
		},
	}
	infoCmd.Flags().BoolVar(&infoRefresh, "refresh", false, "Bypass cache and fetch fresh details from Factorio API")

	var chgSince string
	var chgLimit int
	var chgRefresh bool
	changelogCmd := &cobra.Command{
		Use:   "changelog <mod-name>",
		Short: "Display the Factorio Mod Portal changelog for a mod",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			mod, err := app.portal.GetModFull(context.Background(), args[0], chgRefresh)
			if err != nil {
				if errors.Is(err, portal.ErrModNotFound) {
					fmt.Printf("Mod %q was not found on the Factorio Mod Portal.\n", args[0])
					return nil
				}
				return err
			}
			excerpt := portal.ExtractChangelogSince(mod.Changelog, chgSince, chgLimit)
			if excerpt == "" {
				fmt.Printf("No changelog entries found for %s.\n", mod.Name)
				return nil
			}
			fmt.Printf("=== Changelog: %s (%s) ===\n%s\n", mod.Title, mod.Name, excerpt)
			return nil
		},
	}
	changelogCmd.Flags().StringVar(&chgSince, "since", "", "Show only versions strictly newer than this version")
	changelogCmd.Flags().IntVar(&chgLimit, "limit", 5, "Maximum number of release sections to show")
	changelogCmd.Flags().BoolVar(&chgRefresh, "refresh", false, "Bypass cache and fetch fresh changelog from Mod Portal")

	portalCmd.AddCommand(syncCmd, searchCmd, infoCmd, changelogCmd)
	return portalCmd
}

// --- pool commands ---

func newPoolCmd() *cobra.Command {
	poolCmd := &cobra.Command{
		Use:   "pool",
		Short: "Inspect, populate, or prune the deduplicated local Mod Cache Pool",
	}

	statsCmd := &cobra.Command{
		Use:   "stats",
		Short: "Show Mod Cache Pool location, archive count, and disk usage",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			st, err := app.mgr.Pool.Stats()
			if err != nil {
				return err
			}
			fmt.Printf("Pool Dir:            %s\n", st.Dir)
			fmt.Printf("Cached Zips:         %d\n", st.Count)
			fmt.Printf("Cold Deduped:        %d\n", st.ColdCount)
			fmt.Printf("Retained (Rollback): %d\n", st.RetainedCount)
			fmt.Printf("Optimized Zips:      %d\n", st.OptimizedCount)
			fmt.Printf("Total Size:          %s", formatBytes(st.TotalBytes))
			if st.BlobBytes > 0 {
				fmt.Printf(" (cold blobs: %s)", formatBytes(st.BlobBytes))
			}
			fmt.Println()
			if st.SavedBytes > 0 {
				fmt.Printf("Space Saved:         %s (lossless optimization + cold dedup)\n", formatBytes(st.SavedBytes))
			}
			return nil
		},
	}

	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List all mod archives stored in the local Mod Cache Pool",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			entries, err := app.mgr.Pool.List()
			if err != nil {
				return err
			}
			if len(entries) == 0 {
				fmt.Println("Mod Cache Pool is empty. Import a mods folder or install mods to populate it.")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "MOD\tVERSION\tSIZE\tSTATE\tFILE")
			for _, e := range entries {
				st := "zip"
				if e.Cold {
					st = "cold-dedup"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.ModName, e.Version, formatBytes(e.Size), st, e.FileName)
			}
			return tw.Flush()
		},
	}

	ingestCmd := &cobra.Command{
		Use:   "ingest [dir]",
		Short: "Concurrently ingest all mod .zip archives from a directory into the Mod Cache Pool (defaults to ~/.factorio/mods)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			src := app.cfg.FactorioModsDir()
			if len(args) == 1 {
				src = args[0]
			}
			added, reused, warns, err := app.mgr.Pool.IngestDir(src, app.cfg.WorkerCount())
			if err != nil {
				return err
			}
			fmt.Printf("Ingested from %s -> pool: %d added, %d already pooled.\n", src, added, reused)
			for _, w := range warns {
				fmt.Printf("Warning: %s\n", w)
			}
			return nil
		},
	}

	var forcePrune bool
	pruneCmd := &cobra.Command{
		Use:   "prune",
		Short: "Remove unreferenced pooled mod .zip files (respecting retention policy unless --force is passed)",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			removed, keptRetained, freed, err := app.mgr.PrunePool(forcePrune)
			if err != nil {
				return err
			}
			fmt.Printf("Pruned %d unreferenced mod archive(s) from pool (%s freed).\n", removed, formatBytes(freed))
			if keptRetained > 0 {
				fmt.Printf("Kept %d superseded archive(s) under retention policy (%d days). Pass --force to purge them.\n",
					keptRetained, app.cfg.Retention.EffectiveDays())
			}
			return nil
		},
	}
	pruneCmd.Flags().BoolVar(&forcePrune, "force", false, "Delete unreferenced zips even if still inside the retention window")

	var optMode string
	var optLevel int
	var optForce, optDryRun, optDedup, optNoDedup, optDedupAll bool
	optimizeCmd := &cobra.Command{
		Use:     "optimize",
		Aliases: []string{"compress", "dedup"},
		Short:   "Smart lossless compression (oxipng + DEFLATE-9) and file-level cold deduplication for the Mod Cache Pool",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()

			opts := app.mgr.DefaultOptimizeOptions()
			if optMode != "" {
				opts.Mode = optMode
			}
			if optLevel > 0 {
				opts.Level = optLevel
			}
			opts.Force = optForce
			opts.DryRun = optDryRun
			if optDedup {
				opts.ColdDedup = true
			}
			if optNoDedup {
				opts.ColdDedup = false
			}
			if optDedupAll {
				opts.ColdDedup = true
				opts.ForceColdDedupAll = true
			}

			prog, finish := makeItemProgress("Optimizing")
			res, err := app.mgr.OptimizePool(opts, prog)
			finish()
			if err != nil {
				return err
			}

			action := "Optimized"
			if optDryRun {
				action = "Would optimize"
			}
			engine := res.EffectiveMode
			if res.OxipngUsed {
				engine = fmt.Sprintf("oxipng (-o%d) + DEFLATE-9", opts.Level)
			} else if engine == "zip" {
				engine = "DEFLATE-9 (pure Go; install oxipng for 15-35% extra PNG savings)"
			}
			fmt.Printf("Compression engine: %s\n", engine)
			fmt.Printf("%s %d of %d pooled zip(s) (skipped=%d, no-gain=%d, PNGs=%d)\n",
				action, res.Optimized, res.Scanned, res.Skipped, res.NoGain, res.PNGsOptimized)
			if res.BytesBefore > res.BytesAfter {
				saved := res.BytesBefore - res.BytesAfter
				pct := float64(saved) * 100.0 / float64(res.BytesBefore)
				fmt.Printf("Archive savings:    %s -> %s (%s saved, %.1f%%)\n",
					formatBytes(res.BytesBefore), formatBytes(res.BytesAfter), formatBytes(saved), pct)
			}
			if res.ColdDeduped > 0 {
				fmt.Printf("Cold deduped:       %d inactive version(s) (%s saved via pool/blobs/)\n",
					res.ColdDeduped, formatBytes(res.ColdSavedBytes))
			}
			if res.BytesSaved() == 0 {
				fmt.Println("Pool is already well-optimized (0 additional bytes saved).")
			}
			for _, w := range res.Warnings {
				fmt.Printf("Warning: %s\n", w)
			}
			return nil
		},
	}
	optimizeCmd.Flags().StringVar(&optMode, "mode", "", "Override mode: auto, zip, oxipng, or off")
	optimizeCmd.Flags().IntVar(&optLevel, "level", 0, "Override oxipng effort level (1-6)")
	optimizeCmd.Flags().BoolVar(&optForce, "force", false, "Re-check already-optimized archives and small zips")
	optimizeCmd.Flags().BoolVar(&optDryRun, "dry-run", false, "Preview savings without modifying files")
	optimizeCmd.Flags().BoolVar(&optDedup, "dedup", false, "Run cold file-level dedup on inactive/retained versions")
	optimizeCmd.Flags().BoolVar(&optNoDedup, "no-dedup", false, "Skip cold file-level dedup")
	optimizeCmd.Flags().BoolVar(&optDedupAll, "dedup-all", false, "Cold-deduplicate even single inactive versions")
	_ = optimizeCmd.RegisterFlagCompletionFunc("mode", completeCompressionMode)

	poolCmd.AddCommand(statsCmd, listCmd, ingestCmd, optimizeCmd, pruneCmd)
	return poolCmd
}

// --- cache commands ---

func newCacheCmd() *cobra.Command {
	cacheCmd := &cobra.Command{
		Use:   "cache",
		Short: "Inspect or clear the local SQLite Factorio API cache",
	}

	statsCmd := &cobra.Command{
		Use:   "stats",
		Short: "Display SQLite cache statistics",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			st, err := app.cache.Stats(context.Background())
			if err != nil {
				return err
			}
			fmt.Printf("Cache DB:          %s\n", app.cfg.CacheDBPath())
			fmt.Printf("Cached Catalog:    %d mods\n", st.CatalogCount)
			fmt.Printf("Cached Details:    %d mods\n", st.DetailCount)
			fmt.Printf("Negative (Local):  %d mods\n", st.NotFoundCount)
			fmt.Printf("Catalog Version:   %s\n", st.CatalogVersion)
			if !st.LastCatalogSync.IsZero() {
				fmt.Printf("Last Sync:         %s (%s ago)\n", st.LastCatalogSync.Format(time.RFC3339), time.Since(st.LastCatalogSync).Round(time.Second))
			} else {
				fmt.Printf("Last Sync:         never\n")
			}
			printThumbnailCacheStats(app.cfg)
			return nil
		},
	}

	var clearThumbsOnly, clearAll bool
	clearCmd := &cobra.Command{
		Use:   "clear",
		Short: "Clear cached Factorio Mod Portal API metadata (and optionally cached thumbnails)",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if !clearThumbsOnly {
				if err := app.cache.Clear(context.Background()); err != nil {
					return err
				}
				fmt.Println("Cleared SQLite API cache.")
			}
			if clearThumbsOnly || (clearAll && webUIIncluded) {
				rem, freed, err := clearThumbnailCache(app.cfg)
				if err != nil {
					return err
				}
				fmt.Printf("Cleared %d cached thumbnail image(s) (%s freed).\n", rem, formatBytes(freed))
			}
			return nil
		},
	}
	clearCmd.Flags().BoolVar(&clearThumbsOnly, "thumbnails", false, "Clear only the local Web UI Mod Portal thumbnail image cache")
	clearCmd.Flags().BoolVar(&clearAll, "all", false, "Clear both SQLite API metadata and cached Mod Portal thumbnail images")

	cacheCmd.AddCommand(statsCmd, clearCmd)
	return cacheCmd
}

// --- config commands ---

func newConfigCmd() *cobra.Command {
	cfgCmd := &cobra.Command{
		Use:   "config",
		Short: "View, initialize, or update FMM configuration, retention policy, and TUI keybinds",
	}

	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Write a complete default ~/.config/fmm/config.json (including all options & keybinds) for direct editing",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if err := cfg.Save(); err != nil {
				return err
			}
			p, _ := config.ConfigFilePath()
			fmt.Printf("Wrote full configuration (with all options, retention policy & keybinds) to %s\n", p)
			return nil
		},
	}

	showCmd := &cobra.Command{
		Use:   "show",
		Short: "Show current configuration, retention policy, and detected Factorio credentials",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			cfgPath, _ := config.ConfigFilePath()
			creds := app.cfg.ResolveCredentials()
			detVer, detSrc := config.DetectFactorioVersion(app.cfg.FactorioBinary, app.cfg.FactorioDataDir)
			fmt.Printf("Config File:             %s\n", cfgPath)
			fmt.Printf("Runtime State File:      %s\n", app.cfg.StateFilePath())
			fmt.Printf("Data Dir:                %s\n", app.cfg.DataDir)
			fmt.Printf("Mod Pool Dir:            %s\n", app.cfg.PoolDir())
			fmt.Printf("Factorio Data Dir:       %s\n", app.cfg.FactorioDataDir)
			fmt.Printf("Factorio Binary:         %s\n", app.cfg.FactorioBinary)
			lw := app.cfg.LaunchWrapper
			if lw == "" {
				lw = "auto (steam-run on NixOS when available)"
			}
			fmt.Printf("Launch Wrapper:          %s\n", lw)
			fmt.Printf("Factorio Version:        %s", app.cfg.FactorioVersion)
			if detVer != "" {
				fmt.Printf(" (detected %s from %s)", detVer, detSrc)
			}
			fmt.Println()
			fmt.Printf("Cache TTL (hours):       %d\n", app.cfg.CacheTTLHours)
			if app.cfg.AutoSyncIntervalHours > 0 {
				fmt.Printf("Auto Sync Catalog:       %v (startup + every %dh)\n", app.cfg.IsAutoSyncCatalog(), app.cfg.AutoSyncIntervalHours)
			} else {
				fmt.Printf("Auto Sync Catalog:       %v (startup check against %dh TTL)\n", app.cfg.IsAutoSyncCatalog(), app.cfg.CacheTTLHours)
			}
			fmt.Printf("Link Mode:               %s (auto|symlink|hardlink|reflink|copy)\n", app.cfg.LinkMode)
			fmt.Printf("Workers:                 %d\n", app.cfg.WorkerCount())
			fmt.Printf("Auto Backup on Activate: %v\n", app.cfg.IsAutoBackupOnActivate())
			fmt.Printf("Auto Sync Settings Back: %v\n", app.cfg.IsAutoSyncSettingsBack())
			fmt.Printf("Default Space Age:       %v\n", app.cfg.IsDefaultSpaceAge())
			fmt.Printf("Default Isolated Saves:  %v (Steam Cloud-safe via --config)\n", app.cfg.IsDefaultIsolatedSaves())
			fmt.Printf("Default Portal Sort:     %s\n", app.cfg.DefaultPortalSort)
			fmt.Printf("Auto Resolve Deps:       %v\n", app.cfg.IsAutoResolveDeps())
			fmt.Printf("Retention Enabled:       %v\n", app.cfg.Retention.IsEnabled())
			fmt.Printf("Retention Days:          %d\n", app.cfg.Retention.EffectiveDays())
			fmt.Printf("Retention Max Versions:  %d per mod\n", app.cfg.Retention.EffectiveMaxVersions())
			fmt.Printf("Retention Max Snapshots: %d per pack\n", app.cfg.Retention.EffectiveMaxSnapshots())
			fmt.Printf("Auto Snapshot on Update: %v\n", app.cfg.Retention.IsAutoSnapshotOnUpdate())
			fmt.Printf("Auto Prune Pool:         %v\n", app.cfg.Retention.IsAutoPrune())
			oxi := app.cfg.Compression.ResolveOxipng()
			if oxi == "" {
				oxi = "not found (using pure-Go DEFLATE-9)"
			}
			fmt.Printf("Compression Enabled:     %v\n", app.cfg.Compression.IsEnabled())
			fmt.Printf("Compression Mode:        %s (auto|zip|oxipng|off)\n", app.cfg.Compression.EffectiveMode())
			fmt.Printf("Compression Level:       %d (1-6)\n", app.cfg.Compression.EffectiveLevel())
			fmt.Printf("Compression Min Size:    %d MiB\n", app.cfg.Compression.EffectiveMinSizeMB())
			fmt.Printf("Compression Min Savings: %d%%\n", app.cfg.Compression.EffectiveMinSavingsPercent())
			fmt.Printf("Auto Optimize on Ingest: %v\n", app.cfg.Compression.IsAutoOptimizeOnIngest())
			fmt.Printf("Cold Version Dedup:      %v (auto after update: %v)\n", app.cfg.Compression.IsColdDedupEnabled(), app.cfg.Compression.IsAutoColdDedup())
			fmt.Printf("Oxipng Binary:           %s\n", oxi)
			fmt.Printf("Web UI Addr:             %s (open browser: %v)\n", app.cfg.Web.EffectiveAddr(), app.cfg.Web.IsOpenBrowser())
			fmt.Printf("Web Show Thumbnails:     %v (compact: %v, ui_scale: %d%%, theme: %s)\n",
				app.cfg.Web.IsShowThumbnails(), app.cfg.Web.IsCompact(), app.cfg.Web.EffectiveUIScale(), app.cfg.Web.EffectiveTheme())
			fmt.Printf("Web Cache Thumbnails:    %v (cap: %d MiB, dir: %s)\n",
				app.cfg.Web.IsCacheThumbnails(), app.cfg.Web.EffectiveThumbnailCacheMB(), app.cfg.ThumbnailsDir())
			fmt.Printf("Desktop Window:          %dx%d (%s, frameless: %v, dmabuf_off: %v, clear_wayland_hints: %v)\n",
				app.cfg.Desktop.EffectiveWidth(), app.cfg.Desktop.EffectiveHeight(),
				app.cfg.Desktop.EffectiveStartState(), app.cfg.Desktop.IsFrameless(),
				app.cfg.Desktop.IsDisableDMABUF(), app.cfg.Desktop.IsClearWaylandHints())
			fmt.Printf("Active Pack:             %s\n", app.cfg.ActivePack)
			if creds.Username != "" {
				fmt.Printf("Credentials:             %s (from %s)\n", creds.Username, creds.Source)
			} else {
				fmt.Printf("Credentials:             not configured (set FACTORIO_USERNAME/FACTORIO_TOKEN or log in via Factorio)\n")
			}
			return nil
		},
	}

	setCmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set any FMM config or retention option",
		Long: strings.TrimSpace(`
Available keys:
  factorio-data-dir        Factorio user data directory
  factorio-binary          Path to Factorio executable
  launch-wrapper           auto, direct, steam, or custom wrapper (e.g. "gamemoderun steam-run")
  factorio-version         Default target Factorio version (e.g. 2.1)
  data-dir                 FMM data directory (packs, pool, cache.db)
  username / token         Factorio Mod Portal credentials
  cache-ttl-hours          API cache TTL in hours
  auto-sync-catalog        true/false: auto-sync Mod Portal catalog on startup when empty/stale
  auto-sync-interval-hours periodic background sync interval in hours for web/desktop (0 = startup only)
  link-mode                auto, symlink, hardlink, reflink, or copy
  workers                  Concurrent worker count (1-32)
  auto-backup              true/false: back up existing Factorio mods/ on first activate
  auto-sync-settings       true/false: sync mod-settings.dat back in copy mode
  default-space-age        true/false: enable Space Age DLCs by default on new packs
  default-isolated-saves   true/false: give new packs isolated saves/ (Steam Cloud-safe)
  default-portal-sort      downloads, updated, score, or name
  auto-resolve-deps        true/false: auto-resolve dependencies on install
  retention-enabled        true/false: retain superseded mod versions for rollback
  retention-days           Days to keep superseded versions before pool prune
  retention-max-versions   Max previous versions tracked per mod
  retention-max-snapshots  Max CoW snapshots kept per pack
  retention-auto-snapshot  true/false: auto-snapshot pack before 'pack update'
  retention-auto-prune     true/false: auto-prune expired zips after updates
  compression-enabled      true/false: enable smart lossless compression & dedup
  compression-mode         auto (oxipng if installed, else deflate-9), zip, oxipng, or off
  compression-level        oxipng effort level (1-6, default 2)
  compression-min-size-mb  skip optimizing zips smaller than this MiB threshold (default 1)
  compression-min-savings  minimum % savings required to replace a zip (default 2)
  compression-auto-optimize true/false: auto-optimize newly downloaded zips on ingest
  compression-cold-dedup   true/false: file-level dedup for inactive/retained versions
  compression-auto-dedup   true/false: auto cold-dedup superseded versions after updates
  compression-oxipng-path  optional custom path to oxipng binary
  web-addr                 default listen address for ` + "`fmm web`" + ` (default 127.0.0.1:4777)
  web-open-browser         true/false: auto-open browser when starting ` + "`fmm web`" + `
  web-cache-thumbnails     true/false: cache Mod Portal thumbnail images locally on disk
  web-show-thumbnails      true/false: show Mod Portal thumbnail images in the Web UI
  web-thumbnail-cache-mb   soft disk budget for cached thumbnails in MiB (default 150)
  web-compact              true/false: compact mod row density in Web/Desktop UI
  web-ui-scale             UI scale percentage 75-130 (default 100)
  web-theme                UI theme preset (prism, catppuccin-mocha, gruvbox, nord, tokyo-night, factorio, oled)
  desktop-width            initial desktop window width in px (default 1120)
  desktop-height           initial desktop window height in px (default 720)
  desktop-start-state      normal, maximised, or fullscreen (default normal)
  desktop-frameless        true/false: hide desktop window titlebar/borders
  desktop-disable-dmabuf   true/false: set WEBKIT_DISABLE_DMABUF_RENDERER=1 on Wayland
  desktop-clear-wayland-hints true/false: clear GTK max-size hints for tiling/fullscreen
  desktop-debug-inspector  true/false: open WebKit DevTools inspector on desktop startup
`),
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeConfigSet,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			parseBool := func(v string) (*bool, error) {
				b, err := strconv.ParseBool(v)
				if err != nil {
					return nil, fmt.Errorf("expected true or false, got %q", v)
				}
				return &b, nil
			}
			key, val := strings.ToLower(args[0]), args[1]
			switch key {
			case "data-dir":
				cfg.DataDir = val
			case "factorio-data-dir":
				cfg.FactorioDataDir = val
			case "factorio-binary":
				cfg.FactorioBinary = val
			case "launch-wrapper":
				if strings.EqualFold(strings.TrimSpace(val), "auto") {
					cfg.LaunchWrapper = ""
				} else {
					cfg.LaunchWrapper = strings.TrimSpace(val)
				}
			case "factorio-version":
				cfg.FactorioVersion = val
			case "username":
				cfg.Username = val
			case "token":
				cfg.Token = val
			case "cache-ttl-hours":
				n, err := strconv.Atoi(val)
				if err != nil || n <= 0 {
					return fmt.Errorf("cache-ttl-hours must be a positive integer")
				}
				cfg.CacheTTLHours = n
			case "auto-sync-catalog":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.AutoSyncCatalog = b
			case "auto-sync-interval-hours":
				n, err := strconv.Atoi(val)
				if err != nil || n < 0 {
					return fmt.Errorf("auto-sync-interval-hours must be 0 (startup only) or a positive integer")
				}
				cfg.AutoSyncIntervalHours = n
			case "link-mode":
				switch val {
				case "auto", "symlink", "hardlink", "reflink", "copy":
					cfg.LinkMode = val
				default:
					return fmt.Errorf("link-mode must be one of: auto, symlink, hardlink, reflink, copy")
				}
			case "workers", "concurrency":
				n, err := strconv.Atoi(val)
				if err != nil || n <= 0 || n > 32 {
					return fmt.Errorf("workers must be between 1 and 32")
				}
				cfg.Concurrency = n
			case "auto-backup", "auto-backup-on-activate":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.AutoBackupOnActivate = b
			case "auto-sync-settings", "auto-sync-settings-back":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.AutoSyncSettingsBack = b
			case "default-space-age":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.DefaultSpaceAge = b
			case "default-isolated-saves":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.DefaultIsolatedSaves = b
			case "default-portal-sort":
				switch val {
				case "downloads", "updated", "score", "name":
					cfg.DefaultPortalSort = val
				default:
					return fmt.Errorf("default-portal-sort must be one of: downloads, updated, score, name")
				}
			case "auto-resolve-deps":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.AutoResolveDeps = b
			case "retention-enabled":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Retention.Enabled = b
			case "retention-days":
				n, err := strconv.Atoi(val)
				if err != nil || n <= 0 {
					return fmt.Errorf("retention-days must be a positive integer")
				}
				cfg.Retention.Days = n
			case "retention-max-versions":
				n, err := strconv.Atoi(val)
				if err != nil || n <= 0 {
					return fmt.Errorf("retention-max-versions must be a positive integer")
				}
				cfg.Retention.MaxVersionsPerMod = n
			case "retention-max-snapshots":
				n, err := strconv.Atoi(val)
				if err != nil || n <= 0 {
					return fmt.Errorf("retention-max-snapshots must be a positive integer")
				}
				cfg.Retention.MaxSnapshots = n
			case "retention-auto-snapshot":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Retention.AutoSnapshotOnUpdate = b
			case "retention-auto-prune":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Retention.AutoPrune = b
			case "compression-enabled":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Compression.Enabled = b
			case "compression-mode":
				switch strings.ToLower(val) {
				case "auto", "zip", "oxipng", "off":
					cfg.Compression.Mode = strings.ToLower(val)
				default:
					return fmt.Errorf("compression-mode must be one of: auto, zip, oxipng, off")
				}
			case "compression-level":
				n, err := strconv.Atoi(val)
				if err != nil || n < 1 || n > 6 {
					return fmt.Errorf("compression-level must be between 1 and 6")
				}
				cfg.Compression.Level = n
			case "compression-min-size-mb":
				n, err := strconv.Atoi(val)
				if err != nil || n <= 0 {
					return fmt.Errorf("compression-min-size-mb must be a positive integer")
				}
				cfg.Compression.MinSizeMB = n
			case "compression-min-savings":
				n, err := strconv.Atoi(val)
				if err != nil || n < 1 || n > 90 {
					return fmt.Errorf("compression-min-savings must be between 1 and 90")
				}
				cfg.Compression.MinSavingsPercent = n
			case "compression-auto-optimize":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Compression.AutoOptimizeOnIngest = b
			case "compression-cold-dedup":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Compression.ColdDedup = b
			case "compression-auto-dedup":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Compression.AutoColdDedup = b
			case "compression-oxipng-path":
				cfg.Compression.OxipngPath = val
			case "web-addr":
				cfg.Web.Addr = val
			case "web-open-browser":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Web.OpenBrowser = b
			case "web-cache-thumbnails":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Web.CacheThumbnails = b
			case "web-show-thumbnails":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Web.ShowThumbnails = b
			case "web-thumbnail-cache-mb":
				n, err := strconv.Atoi(val)
				if err != nil || n <= 0 {
					return fmt.Errorf("web-thumbnail-cache-mb must be a positive integer")
				}
				cfg.Web.ThumbnailCacheMB = n
			case "web-compact":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Web.Compact = b
			case "web-ui-scale":
				n, err := strconv.Atoi(val)
				if err != nil || n < 75 || n > 130 {
					return fmt.Errorf("web-ui-scale must be between 75 and 130")
				}
				cfg.Web.UIScale = n
			case "web-theme":
				cfg.Web.Theme = strings.ToLower(strings.TrimSpace(val))
			case "desktop-width":
				n, err := strconv.Atoi(val)
				if err != nil || n < 400 {
					return fmt.Errorf("desktop-width must be >= 400")
				}
				cfg.Desktop.Width = n
			case "desktop-height":
				n, err := strconv.Atoi(val)
				if err != nil || n < 300 {
					return fmt.Errorf("desktop-height must be >= 300")
				}
				cfg.Desktop.Height = n
			case "desktop-start-state":
				switch strings.ToLower(val) {
				case "normal", "maximised", "maximized", "fullscreen":
					cfg.Desktop.StartState = strings.ToLower(val)
				default:
					return fmt.Errorf("desktop-start-state must be one of: normal, maximised, fullscreen")
				}
			case "desktop-frameless":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Desktop.Frameless = b
			case "desktop-disable-dmabuf":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Desktop.DisableDMABUF = b
			case "desktop-clear-wayland-hints":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Desktop.ClearWaylandHints = b
			case "desktop-debug-inspector":
				b, err := parseBool(val)
				if err != nil {
					return err
				}
				cfg.Desktop.DebugInspector = b
			default:
				return fmt.Errorf("unknown config key %q (run `fmm config set --help` to list all keys)", key)
			}
			if err := cfg.Save(); err != nil {
				return err
			}
			fmt.Printf("Updated %s = %s.\n", key, val)
			return nil
		},
	}

	keybindsCmd := &cobra.Command{
		Use:   "keybinds",
		Short: "List all active TUI keybindings",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ACTION\tKEYS")
			for _, pair := range cfg.Keybinds.All() {
				fmt.Fprintf(tw, "%s\t%s\n", pair[0], pair[1])
			}
			return tw.Flush()
		},
	}

	setKeybindCmd := &cobra.Command{
		Use:               "set-keybind <action> <key...>",
		Short:             "Customize a TUI keybinding in ~/.config/fmm/config.json (e.g. `fmm config set-keybind launch_pack P ctrl+l`)",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completeKeybindAction,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if err := cfg.Keybinds.SetByName(args[0], args[1:]); err != nil {
				return err
			}
			if err := cfg.Save(); err != nil {
				return err
			}
			fmt.Printf("Updated keybind %s -> %s.\n", args[0], config.FormatKeys(args[1:]))
			return nil
		},
	}

	resetKeybindsCmd := &cobra.Command{
		Use:   "reset-keybinds",
		Short: "Reset all TUI keybindings back to defaults",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			cfg.Keybinds = config.DefaultKeybinds()
			if err := cfg.Save(); err != nil {
				return err
			}
			fmt.Println("Reset all keybinds to defaults.")
			return nil
		},
	}

	cfgCmd.AddCommand(initCmd, showCmd, setCmd, keybindsCmd, setKeybindCmd, resetKeybindsCmd)
	return cfgCmd
}

// --- output helpers ---

func printModsTable(mf *pack.Manifest) {
	mods := make([]pack.ModEntry, 0, len(mf.Mods))
	for _, m := range mf.Mods {
		mods = append(mods, m)
	}
	sort.Slice(mods, func(i, j int) bool {
		if (mods[i].Source == pack.SourceBuiltin) != (mods[j].Source == pack.SourceBuiltin) {
			return mods[i].Source == pack.SourceBuiltin
		}
		return strings.ToLower(mods[i].Name) < strings.ToLower(mods[j].Name)
	})
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "STATE\tNAME\tVERSION\tSOURCE\tFILE")
	for _, m := range mods {
		st := "[ ]"
		if m.Enabled {
			st = "[x]"
		}
		src := string(m.Source)
		if m.IsDir {
			src += "/dir"
		}
		if m.Pinned {
			src += " [PIN]"
		}
		if m.MissingFile {
			src += " (missing)"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", st, m.Name, m.Version, src, m.FileName)
	}
	_ = tw.Flush()
}

func printUpdateChangelogs(statuses []pack.UpdateStatus) {
	printed := 0
	for _, st := range statuses {
		if (!st.HasUpdate && !st.Pinned) || st.Changelog == "" {
			continue
		}
		if printed == 0 {
			fmt.Println("\n--- Changelogs ---")
		}
		printed++
		tag := ""
		if st.Pinned {
			tag = " [PINNED]"
		}
		fmt.Printf("\n[%s: %s -> %s%s]\n%s\n", st.ModName, st.CurrentVersion, st.LatestVersion, tag, st.Changelog)
	}
}

func printDiffReport(rep *pack.DiffReport) {
	fmt.Printf("Diff: %s  -->  %s\n\n", rep.LeftLabel, rep.RightLabel)
	if rep.IsEmpty() {
		fmt.Println("No differences found (mods and mod-settings.dat are identical).")
		return
	}
	if len(rep.ModDiffs) > 0 {
		fmt.Printf("Mods (%d change(s)):\n", len(rep.ModDiffs))
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "CHANGE\tMOD\tBEFORE\tAFTER")
		for _, d := range rep.ModDiffs {
			fmtState := func(ver string, en, pin bool) string {
				if ver == "" && !en {
					return "-"
				}
				st := "off"
				if en {
					st = "on"
				}
				if pin {
					st += ",PIN"
				}
				return fmt.Sprintf("%s (%s)", ver, st)
			}
			prefix := "~"
			switch d.Kind {
			case "added":
				prefix = "+"
			case "removed":
				prefix = "-"
			}
			before := "-"
			if d.Kind != "added" {
				before = fmtState(d.LeftVersion, d.LeftEnabled, d.LeftPinned)
			}
			after := "-"
			if d.Kind != "removed" {
				after = fmtState(d.RightVersion, d.RightEnabled, d.RightPinned)
			}
			fmt.Fprintf(tw, "%s %s\t%s\t%s\t%s\n", prefix, d.Kind, d.Name, before, after)
		}
		_ = tw.Flush()
	}
	if len(rep.SettingDiffs) > 0 {
		if len(rep.ModDiffs) > 0 {
			fmt.Println()
		}
		fmt.Printf("mod-settings.dat (%d change(s)):\n", len(rep.SettingDiffs))
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "CHANGE\tSCOPE\tSETTING\tBEFORE\tAFTER")
		for _, s := range rep.SettingDiffs {
			prefix := "~"
			if s.Kind == "added" {
				prefix = "+"
			} else if s.Kind == "removed" {
				prefix = "-"
			}
			l, r := s.LeftValue, s.RightValue
			if l == "" {
				l = "-"
			}
			if r == "" {
				r = "-"
			}
			fmt.Fprintf(tw, "%s %s\t%s\t%s\t%s\t%s\n", prefix, s.Kind, s.Scope, s.Name, l, r)
		}
		_ = tw.Flush()
	}
}

func printDepListTable(title string, tree *pack.DepTreeReport, names []string) {
	fmt.Printf("%s\n\n", title)
	if len(names) == 0 {
		fmt.Println("  (none)")
		return
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "MOD\tVERSION\tROLE\tREQ-BY\tDEPS\tTITLE")
	for _, name := range names {
		mod := tree.Mods[name]
		role := tree.ModRole(name)
		reqBy := len(tree.RequiredBy[name])
		deps := len(tree.NonBuiltinDeps(name, false))
		titleStr := mod.Title
		if len(titleStr) > 42 {
			titleStr = titleStr[:41] + "…"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t↑%d\t↓%d\t%s\n", name, mod.Version, role, reqBy, deps, titleStr)
	}
	_ = tw.Flush()
}

func printDepSummary(tree *pack.DepTreeReport) {
	fmt.Printf("Dependency Summary for pack %q (%d enabled non-builtin mods):\n", tree.PackID, len(tree.EnabledMods))
	fmt.Printf("  Top-level roots:      %d  (fmm mod tree %s --roots)\n", len(tree.Roots), tree.PackID)
	fmt.Printf("  Standalone mods:      %d  (fmm mod tree %s --standalone)\n", len(tree.Standalone), tree.PackID)
	fmt.Printf("  Shared libraries:     %d  (fmm mod tree %s --shared)\n", len(tree.SharedLibs), tree.PackID)
	fmt.Printf("  Suspected stray libs: %d  (fmm mod tree %s --orphans)\n", len(tree.UnusedLibraries), tree.PackID)

	if len(tree.UnusedLibraries) > 0 {
		fmt.Println("\nSuspected stray/unused libraries (nothing requires them):")
		for _, u := range tree.UnusedLibraries {
			fmt.Printf("  - %s (%s)\n", u, tree.Mods[u].Version)
		}
	}
	if len(tree.SharedLibs) > 0 {
		limit := min(10, len(tree.SharedLibs))
		fmt.Printf("\nTop %d most-depended-on libraries:\n", limit)
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "MOD\tVERSION\tREQUIRED BY")
		for _, lib := range tree.SharedLibs[:limit] {
			fmt.Fprintf(tw, "%s\t%s\t↑%d mods\n", lib, tree.Mods[lib].Version, len(tree.RequiredBy[lib]))
		}
		_ = tw.Flush()
	}
	fmt.Printf("\nTip for large packs: open TUI tab '5 Deps' (`fmm`), export an interactive browser graph\n")
	fmt.Printf("(`fmm mod tree %s --html deps.html`), or pass `--depth 2` for a compact tree.\n", tree.PackID)
}

func printDepTree(tree *pack.DepTreeReport, maxDepth int, includeOptional bool) {
	fmt.Printf("Dependency Tree for pack %q (%d top-level root mod(s), %d enabled total):\n\n",
		tree.PackID, len(tree.Roots), len(tree.EnabledMods))
	if len(tree.Roots) == 0 {
		fmt.Println("  (no enabled non-builtin mods)")
		return
	}
	expanded := make(map[string]bool)
	var walk func(name, indent string, depth int, visited map[string]bool)
	walk = func(name, indent string, depth int, visited map[string]bool) {
		if maxDepth > 0 && depth >= maxDepth {
			return
		}
		filtered := tree.NonBuiltinDeps(name, includeOptional)
		for i, e := range filtered {
			branch := "├─ "
			childIndent := indent + "│  "
			if i == len(filtered)-1 {
				branch = "└─ "
				childIndent = indent + "   "
			}
			optTag := ""
			if e.Optional {
				optTag = " (optional)"
			}
			mod, exists := tree.Mods[e.Target]
			status := ""
			if !exists {
				status = " [MISSING]"
			} else if !mod.Enabled {
				status = " [DISABLED]"
			} else {
				status = fmt.Sprintf(" %s", mod.Version)
			}
			note := ""
			if visited[e.Target] {
				note = " (cycle)"
			} else if expanded[e.Target] && len(tree.NonBuiltinDeps(e.Target, includeOptional)) > 0 {
				note = " (*)"
			}
			fmt.Printf("%s%s%s%s%s%s\n", indent, branch, e.Target, status, optTag, note)
			if exists && mod.Enabled && !visited[e.Target] && !expanded[e.Target] && mod.Source != pack.SourceBuiltin {
				expanded[e.Target] = true
				visited[e.Target] = true
				walk(e.Target, childIndent, depth+1, visited)
				delete(visited, e.Target)
			}
		}
	}
	for _, root := range tree.Roots {
		mod := tree.Mods[root]
		pin := ""
		if mod.Pinned {
			pin = " [PIN]"
		}
		fmt.Printf("%s %s%s\n", root, mod.Version, pin)
		walk(root, "", 0, map[string]bool{root: true})
	}
	if len(tree.UnusedLibraries) > 0 {
		fmt.Printf("\nPossible unused library/graphics mods (nothing currently requires them):\n")
		for _, u := range tree.UnusedLibraries {
			fmt.Printf("  - %s (%s)\n", u, tree.Mods[u].Version)
		}
	}
}

func printWhyMod(why *pack.WhyModReport) {
	pin := ""
	if why.Mod.Pinned {
		pin = " [PIN]"
	}
	state := "disabled"
	if why.Mod.Enabled {
		state = "enabled"
	}
	fmt.Printf("Mod:     %s (%s) [%s, %s%s]\n", why.Mod.Name, why.Mod.Version, state, why.Mod.Source, pin)
	if why.IsRoot {
		fmt.Println("Role:    Top-level mod (not required by any other enabled mod)")
	} else {
		fmt.Printf("Required by: %s\n", strings.Join(why.RequiredBy, ", "))
	}
	if len(why.OptionalBy) > 0 {
		fmt.Printf("Optional for: %s\n", strings.Join(why.OptionalBy, ", "))
	}
	if len(why.Chains) > 0 {
		fmt.Println("\nDependency chains:")
		for _, ch := range why.Chains {
			fmt.Printf("  %s\n", strings.Join(ch, " -> "))
		}
	}
	if len(why.DependsOn) > 0 {
		fmt.Println("\nDepends on:")
		for _, d := range why.DependsOn {
			opt := ""
			if d.Optional {
				opt = " (optional)"
			}
			fmt.Printf("  - %s%s\n", d.Raw, opt)
		}
	}
}

func printUpdateStatuses(statuses []pack.UpdateStatus) {
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "MOD\tSOURCE\tCURRENT\tLATEST\tSTATUS")
	for _, st := range statuses {
		latest := st.LatestVersion
		if latest == "" {
			latest = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s (%s)\n", st.ModName, st.Source, st.CurrentVersion, latest, st.Status, st.Message)
	}
	_ = tw.Flush()
}

func printInstallResult(res *pack.InstallResult) {
	if res == nil {
		return
	}
	if len(res.FromPool) > 0 {
		fmt.Printf("\nFrom Pool (cached): %s\n", strings.Join(res.FromPool, ", "))
	}
	if len(res.Downloaded) > 0 {
		fmt.Printf("Downloaded -> Pool: %s\n", strings.Join(res.Downloaded, ", "))
	} else if len(res.Installed) > 0 && len(res.FromPool) == 0 {
		fmt.Printf("\nInstalled: %s\n", strings.Join(res.Installed, ", "))
	}
	if len(res.Enabled) > 0 {
		fmt.Printf("Enabled:   %s\n", strings.Join(res.Enabled, ", "))
	}
	if len(res.Skipped) > 0 {
		fmt.Printf("Already satisfied: %s\n", strings.Join(res.Skipped, ", "))
	}
	for _, u := range res.Unresolved {
		fmt.Printf("Unresolved: %s\n", u)
	}
	for _, c := range res.Conflicts {
		fmt.Printf("Conflict:   %s\n", c)
	}
	for _, w := range res.Warnings {
		fmt.Printf("Warning:    %s\n", w)
	}
}

func formatBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.2f GiB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func renderBar(pct float64, width int) string {
	if pct < 0 {
		pct = 0
	} else if pct > 1 {
		pct = 1
	}
	filled := int(pct * float64(width))
	if filled > width {
		filled = width
	}
	return "[" + strings.Repeat("█", filled) + strings.Repeat("░", width-filled) + "]"
}

func makeItemProgress(label string) (pack.ItemProgressFunc, func()) {
	var mu sync.Mutex
	printed := false
	finished := false
	lastWidth := 0

	cb := func(done, total int, item string) {
		mu.Lock()
		defer mu.Unlock()
		if finished || total <= 0 {
			return
		}
		pct := float64(done) / float64(total)
		if pct > 1 {
			pct = 1
		}
		if len(item) > 48 {
			item = item[:47] + "…"
		}
		line := fmt.Sprintf("%s %s %3.0f%% (%d/%d) %s", label, renderBar(pct, 22), pct*100, done, total, item)
		pad := ""
		if len(line) < lastWidth {
			pad = strings.Repeat(" ", lastWidth-len(line))
		}
		lastWidth = len(line)
		fmt.Printf("\r%s%s", line, pad)
		printed = true
	}

	finish := func() {
		mu.Lock()
		defer mu.Unlock()
		if printed && !finished {
			fmt.Println()
		}
		finished = true
	}

	return cb, finish
}

func printProgress(modName string, downloaded, total int64) {
	if total > 0 {
		pct := float64(downloaded) / float64(total)
		fmt.Printf("\rDownloading %-24s %s %5.1f%% (%d/%d KB)   ", modName, renderBar(pct, 18), pct*100, downloaded/1024, total/1024)
		if downloaded >= total {
			fmt.Println()
		}
	} else {
		fmt.Printf("\rDownloading %-24s %d KB   ", modName, downloaded/1024)
	}
}
