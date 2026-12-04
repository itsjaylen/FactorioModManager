package cli

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
)

func warnIfFactorioRunning() {
	if running, pid := factorio.IsFactorioRunning(); running {
		fmt.Printf("⚠ Warning: Factorio is currently running (PID %d)! Close Factorio first or it may overwrite mod-list.json when it exits.\n", pid)
	}
}

func newDiagnoseCmd() *cobra.Command {
	var logPath string
	cmd := &cobra.Command{
		Use:               "diagnose [pack]",
		Aliases:           []string{"diag", "logs"},
		Short:             "Analyze Factorio's log to pinpoint crashing mods, rollback options, and next-step fixes",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			packID := app.cfg.ActivePack
			if len(args) == 1 {
				packID = args[0]
			}
			rep, err := app.mgr.DiagnoseLog(packID, logPath)
			if err != nil {
				return err
			}
			printDiagnoseReport(rep)
			return nil
		},
	}
	cmd.Flags().StringVar(&logPath, "log", "", "Custom path to a Factorio log file (default: factorio-current.log)")
	return cmd
}

func printDiagnoseReport(rep *pack.DiagnoseReport) {
	fmt.Printf("Log File: %s\n", rep.LogPath)
	if rep.FactorioHeader != "" {
		fmt.Printf("Session:  %s\n", rep.FactorioHeader)
	}
	if rep.PackID != "" {
		fmt.Printf("Pack:     %s\n", rep.PackID)
	}
	if len(rep.ErrorLines) == 0 && len(rep.ImplicatedMods) == 0 {
		if rep.CleanShutdown {
			fmt.Println("\n✓ Last Factorio session shut down cleanly with no mod load errors.")
		} else {
			fmt.Println("\nNo mod crash or startup load error lines were found in this log.")
		}
		return
	}

	if rep.ErrorSummary != "" {
		fmt.Printf("\nError: %s\n", rep.ErrorSummary)
	}
	if len(rep.ErrorLines) > 1 {
		fmt.Println("\nRelevant log excerpt:")
		limit := min(10, len(rep.ErrorLines))
		for _, l := range rep.ErrorLines[:limit] {
			fmt.Printf("  %s\n", l)
		}
	}
	if len(rep.ImplicatedMods) > 0 {
		fmt.Printf("\nImplicated Mod(s) (%d):\n", len(rep.ImplicatedMods))
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "MOD\tVERSION\tSOURCE\tROLLBACK\tREQUIRED BY")
		for _, dm := range rep.ImplicatedMods {
			ver := dm.Version
			if ver == "" {
				ver = "-"
			}
			src := string(dm.Source)
			if !dm.InPack {
				src = "not-in-pack"
			}
			rb := "-"
			if dm.CanRollback {
				rb = "-> " + dm.RollbackVer
			}
			req := "-"
			if len(dm.RequiredBy) > 0 {
				req = strings.Join(dm.RequiredBy, ", ")
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", dm.Name, ver, src, rb, req)
		}
		_ = tw.Flush()
	}
	if len(rep.Suggestions) > 0 {
		fmt.Println("\nSuggested next steps:")
		for _, s := range rep.Suggestions {
			fmt.Printf("  %s\n", s)
		}
	}
}

func newBisectCmd() *cobra.Command {
	bisectCmd := &cobra.Command{
		Use:   "bisect",
		Short: "Binary-search a large modpack (git bisect-style) to isolate a crashing mod in ~9 launches",
	}

	var keepList []string
	startCmd := &cobra.Command{
		Use:               "start <pack>",
		Short:             "Auto-snapshot the pack and enable the first half of suspect mods for testing",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			warnIfFactorioRunning()
			st, err := app.mgr.BisectStart(args[0], keepList)
			if err != nil {
				return err
			}
			fmt.Printf("Started bisect on pack %q (saved pre-bisect snapshot: %s)\n", st.PackID, st.SnapshotID)
			printBisectState(st)
			return nil
		},
	}
	startCmd.Flags().StringSliceVar(&keepList, "keep", nil, "Comma-separated mod names to keep enabled throughout bisect")

	goodCmd := &cobra.Command{
		Use:               "good <pack>",
		Short:             "Mark the current bisect step as GOOD (Factorio loaded cleanly) and test the other half",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			warnIfFactorioRunning()
			st, err := app.mgr.BisectStep(args[0], "good")
			if err != nil {
				return err
			}
			printBisectState(st)
			return nil
		},
	}

	badCmd := &cobra.Command{
		Use:               "bad <pack>",
		Short:             "Mark the current bisect step as BAD (crash reproduced) and narrow down this half",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			warnIfFactorioRunning()
			st, err := app.mgr.BisectStep(args[0], "bad")
			if err != nil {
				return err
			}
			printBisectState(st)
			return nil
		},
	}

	statusCmd := &cobra.Command{
		Use:               "status <pack>",
		Short:             "Show the current mod bisect progress",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			st, err := app.mgr.BisectStatus(args[0])
			if err != nil {
				return err
			}
			if st == nil {
				fmt.Printf("No active bisect session for pack %q.\n", args[0])
				return nil
			}
			printBisectState(st)
			return nil
		},
	}

	resetCmd := &cobra.Command{
		Use:               "reset <pack>",
		Short:             "End bisect and restore the pack's original enabled mods",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			warnIfFactorioRunning()
			mf, err := app.mgr.BisectReset(args[0])
			if err != nil {
				return err
			}
			fmt.Printf("Bisect reset! Restored original enabled mods for pack %q (%s).\n", mf.Name, mf.ID)
			return nil
		},
	}

	bisectCmd.AddCommand(startCmd, goodCmd, badCmd, statusCmd, resetCmd)
	return bisectCmd
}

func printBisectState(st *pack.BisectState) {
	if st.FoundCulprit != "" {
		fmt.Printf("\n🎯 Culprit isolated in %d step(s): %s\n", st.Step, st.FoundCulprit)
		fmt.Printf("\nNext steps:\n")
		fmt.Printf("  fmm pack bisect reset %s\n", st.PackID)
		fmt.Printf("  fmm mod disable %s %s --cascade\n", st.PackID, st.FoundCulprit)
		return
	}
	fmt.Printf("Bisect Step %d: %d suspect mod(s) remaining (~%d test launch(es) left)\n",
		st.Step, len(st.Suspects), st.EstimatedStepsRemaining())
	fmt.Printf("Currently enabled for testing: %d suspect(s) (+ required dependencies)\n", len(st.CurrentTesting))
	fmt.Printf("Launch Factorio, then run:\n")
	fmt.Printf("  fmm pack bisect good %s   # if Factorio loaded cleanly\n", st.PackID)
	fmt.Printf("  fmm pack bisect bad  %s   # if the crash/error still happened\n", st.PackID)
}

func newPresetCmd() *cobra.Command {
	presetCmd := &cobra.Command{
		Use:     "preset",
		Aliases: []string{"presets"},
		Short:   "Save and switch lightweight named mod toggle presets inside a pack (zero file duplication)",
	}

	var presetDesc string
	saveCmd := &cobra.Command{
		Use:               "save <pack> <preset-name>",
		Short:             "Save the pack's current enabled/disabled mod toggles as a named preset",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			p, err := app.mgr.SavePreset(args[0], args[1], presetDesc)
			if err != nil {
				return err
			}
			en := 0
			for _, v := range p.Enabled {
				if v {
					en++
				}
			}
			fmt.Printf("Saved preset %q in pack %q (%d/%d mods enabled).\n", p.Name, args[0], en, len(p.Enabled))
			return nil
		},
	}
	saveCmd.Flags().StringVar(&presetDesc, "desc", "", "Optional description for this preset")

	listCmd := &cobra.Command{
		Use:               "list <pack>",
		Aliases:           []string{"ls"},
		Short:             "List saved toggle presets in a pack",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			presets, err := app.mgr.ListPresets(args[0])
			if err != nil {
				return err
			}
			if len(presets) == 0 {
				fmt.Printf("No presets saved in pack %q. Create one with `fmm pack preset save %s <name>`.\n", args[0], args[0])
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "PRESET\tENABLED\tUPDATED\tDESCRIPTION")
			for _, p := range presets {
				en := 0
				for _, v := range p.Enabled {
					if v {
						en++
					}
				}
				desc := p.Description
				if desc == "" {
					desc = "-"
				}
				fmt.Fprintf(tw, "%s\t%d/%d\t%s\t%s\n", p.Name, en, len(p.Enabled), p.UpdatedAt.Local().Format("2006-01-02 15:04"), desc)
			}
			return tw.Flush()
		},
	}

	applyCmd := &cobra.Command{
		Use:               "apply <pack> <preset-name>",
		Short:             "Switch a pack's enabled/disabled mods to match a saved preset instantaneously",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenPresets,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			warnIfFactorioRunning()
			en, dis, err := app.mgr.ApplyPreset(args[0], args[1])
			if err != nil {
				return err
			}
			fmt.Printf("Applied preset %q to pack %q (+%d enabled, -%d disabled).\n", args[1], args[0], len(en), len(dis))
			if len(en) > 0 && len(en) <= 15 {
				fmt.Printf("  Enabled:  %s\n", strings.Join(en, ", "))
			}
			if len(dis) > 0 && len(dis) <= 15 {
				fmt.Printf("  Disabled: %s\n", strings.Join(dis, ", "))
			}
			return nil
		},
	}

	deleteCmd := &cobra.Command{
		Use:               "delete <pack> <preset-name>",
		Aliases:           []string{"rm"},
		Short:             "Delete a saved toggle preset from a pack",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completePackThenPresets,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if err := app.mgr.DeletePreset(args[0], args[1]); err != nil {
				return err
			}
			fmt.Printf("Deleted preset %q from pack %q.\n", args[1], args[0])
			return nil
		},
	}

	presetCmd.AddCommand(saveCmd, listCmd, applyCmd, deleteCmd)
	return presetCmd
}

func newPruneOrphansCmd() *cobra.Command {
	var removeFiles, dryRun bool
	cmd := &cobra.Command{
		Use:               "prune-orphans <pack>",
		Short:             "Disable (or --remove) stray/unused library & graphics mods nothing in the pack requires",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeSinglePack,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()
			if !dryRun {
				warnIfFactorioRunning()
			}
			orphans, err := app.mgr.PruneOrphanMods(args[0], removeFiles, dryRun)
			if err != nil {
				return err
			}
			if len(orphans) == 0 {
				fmt.Printf("No stray/unused library mods found in pack %q.\n", args[0])
				return nil
			}
			verb := "Disabled"
			if dryRun {
				verb = "Would disable"
				if removeFiles {
					verb = "Would remove"
				}
			} else if removeFiles {
				verb = "Removed"
			}
			fmt.Printf("%s %d stray library mod(s) in pack %q:\n", verb, len(orphans), args[0])
			for _, o := range orphans {
				fmt.Printf("  - %s\n", o)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&removeFiles, "remove", false, "Remove orphan mods from the pack (pooled zips stay cached in pool/)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Preview stray library mods without modifying the pack")
	return cmd
}
