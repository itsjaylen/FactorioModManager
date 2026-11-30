package pack

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
)

// ImportSummary describes the outcome of importing a pack from JSON, bundle zip, mod-list.json, or Factorio save.
type ImportSummary struct {
	Manifest   *Manifest
	SourceType string // "fmmpack-json", "fmmpack-zip", "mod-list-json", "factorio-save"
	Bundled    []string
	Installed  []string
	Skipped    []string
	Unresolved []string
	Warnings   []string
}

// BuildExportManifest constructs a portable ExportManifest from a pack.
func (m *Manager) BuildExportManifest(packID string, bundleLocal bool) (*ExportManifest, *Manifest, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, nil, err
	}

	exp := &ExportManifest{
		FormatVersion:   1,
		ExportedAt:      time.Now().UTC(),
		Name:            mf.Name,
		Description:     mf.Description,
		FactorioVersion: mf.FactorioVersion,
		Mods:            make([]ExportModEntry, 0, len(mf.Mods)),
	}

	names := make([]string, 0, len(mf.Mods))
	for name := range mf.Mods {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		mod := mf.Mods[name]
		bundled := bundleLocal && mod.Source == SourceLocal && mod.FileName != "" && !mod.MissingFile
		exp.Mods = append(exp.Mods, ExportModEntry{
			Name:       mod.Name,
			Version:    mod.Version,
			Enabled:    mod.Enabled,
			Source:     mod.Source,
			FileName:   mod.FileName,
			Bundled:    bundled,
			BundledDir: bundled && mod.IsDir,
		})
	}
	return exp, mf, nil
}

// ExportJSON writes a portable JSON manifest for a modpack.
func (m *Manager) ExportJSON(packID, outPath string) error {
	exp, _, err := m.BuildExportManifest(packID, false)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(exp, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(outPath, data, 0o644)
}

// ExportBundle creates a portable .zip archive containing fmmpack.json, mod-list.json,
// optional mod-settings.dat, and optionally any non-uploaded local mods.
func (m *Manager) ExportBundle(packID, outZipPath string, includeLocal bool) error {
	exp, mf, err := m.BuildExportManifest(packID, includeLocal)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outZipPath), 0o755); err != nil {
		return err
	}

	outFile, err := os.Create(outZipPath)
	if err != nil {
		return err
	}
	defer outFile.Close()

	zw := zip.NewWriter(outFile)
	defer zw.Close()

	// 1. fmmpack.json
	manifestBytes, err := json.MarshalIndent(exp, "", "  ")
	if err != nil {
		return err
	}
	if err := writeZipBytes(zw, "fmmpack.json", append(manifestBytes, '\n')); err != nil {
		return err
	}

	// 2. mod-list.json
	modListBytes, err := json.MarshalIndent(mf.ToFactorioModList(), "", "  ")
	if err != nil {
		return err
	}
	if err := writeZipBytes(zw, "mod-list.json", append(modListBytes, '\n')); err != nil {
		return err
	}

	// 3. mod-settings.dat if present
	settingsPath := filepath.Join(m.PackModsDir(mf.ID), "mod-settings.dat")
	if _, err := os.Stat(settingsPath); err == nil {
		if err := addFileToZip(zw, settingsPath, "mod-settings.dat"); err != nil {
			return err
		}
	}

	// 4. Bundle non-uploaded local mods if requested
	if includeLocal {
		modsDir := m.PackModsDir(mf.ID)
		for _, mod := range exp.Mods {
			if !mod.Bundled || mod.FileName == "" {
				continue
			}
			srcPath := filepath.Join(modsDir, mod.FileName)
			zipPrefix := path.Join("local_mods", mod.FileName)
			if mod.BundledDir {
				if err := addDirToZip(zw, srcPath, zipPrefix); err != nil {
					return err
				}
			} else {
				if err := addFileToZip(zw, srcPath, zipPrefix); err != nil {
					return err
				}
			}
		}
	}

	return zw.Close()
}

// ImportPack auto-detects and imports a modpack from:
//   - FMM export JSON (.fmmpack.json)
//   - FMM bundle ZIP (.fmmpack.zip, including bundled local mods)
//   - Standard Factorio mod-list.json
//   - Factorio Save archive (.zip containing level.dat0 / level-init.dat)
func (m *Manager) ImportPack(
	ctx context.Context,
	srcPath string,
	packNameOverride string,
	downloadPortal bool,
	onProgress func(modName string, downloaded, total int64),
) (*ImportSummary, error) {
	if _, err := os.Stat(srcPath); err != nil {
		return nil, err
	}

	if strings.HasSuffix(strings.ToLower(srcPath), ".zip") {
		if isFMMBundleZip(srcPath) {
			return m.importFMMBundleZip(ctx, srcPath, packNameOverride, downloadPortal, onProgress)
		}
		return m.importFactorioSave(ctx, srcPath, packNameOverride, downloadPortal, onProgress)
	}

	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, err
	}

	// Distinguish FMM ExportManifest (has format_version) from plain Factorio mod-list.json.
	var probe struct {
		FormatVersion int `json:"format_version"`
	}
	if err := json.Unmarshal(raw, &probe); err == nil && probe.FormatVersion > 0 {
		var exp ExportManifest
		if err := json.Unmarshal(raw, &exp); err != nil {
			return nil, fmt.Errorf("parse FMM export manifest: %w", err)
		}
		return m.importExportManifest(ctx, &exp, "fmmpack-json", packNameOverride, downloadPortal, onProgress)
	}

	var ml factorio.ModList
	if err := json.Unmarshal(raw, &ml); err != nil || len(ml.Mods) == 0 {
		return nil, fmt.Errorf("unrecognized JSON import format in %q (expected FMM pack export or Factorio mod-list.json)", srcPath)
	}

	name := packNameOverride
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(srcPath), filepath.Ext(srcPath))
		if name == "mod-list" {
			name = "imported-mod-list"
		}
	}
	exp := &ExportManifest{
		FormatVersion:   1,
		Name:            name,
		Description:     fmt.Sprintf("Imported from %s", filepath.Base(srcPath)),
		FactorioVersion: m.Config.FactorioVersion,
	}
	for _, entry := range ml.Mods {
		src := SourcePortal
		if factorio.IsBuiltinMod(entry.Name) {
			src = SourceBuiltin
		}
		exp.Mods = append(exp.Mods, ExportModEntry{
			Name:    entry.Name,
			Version: entry.Version,
			Enabled: entry.Enabled,
			Source:  src,
		})
	}
	return m.importExportManifest(ctx, exp, "mod-list-json", packNameOverride, downloadPortal, onProgress)
}

func isFMMBundleZip(zipPath string) bool {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return false
	}
	defer zr.Close()
	for _, f := range zr.File {
		if path.Clean(f.Name) == "fmmpack.json" {
			return true
		}
	}
	return false
}

func (m *Manager) importFMMBundleZip(
	ctx context.Context,
	zipPath string,
	packNameOverride string,
	downloadPortal bool,
	onProgress func(modName string, downloaded, total int64),
) (*ImportSummary, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	var exp ExportManifest
	foundManifest := false
	for _, f := range zr.File {
		if path.Clean(f.Name) == "fmmpack.json" {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			err = json.NewDecoder(rc).Decode(&exp)
			_ = rc.Close()
			if err != nil {
				return nil, fmt.Errorf("parse fmmpack.json in bundle: %w", err)
			}
			foundManifest = true
			break
		}
	}
	if !foundManifest {
		return nil, fmt.Errorf("bundle missing fmmpack.json")
	}

	name := exp.Name
	if packNameOverride != "" {
		name = packNameOverride
	}
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(zipPath), ".zip")
	}
	mf, err := m.CreatePack(name, exp.FactorioVersion, exp.Description, false)
	if err != nil {
		return nil, err
	}

	summary := &ImportSummary{
		Manifest:   mf,
		SourceType: "fmmpack-zip",
	}

	modsDir := m.PackModsDir(mf.ID)
	extractedLocal := make(map[string]bool)

	for _, f := range zr.File {
		clean := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if strings.HasPrefix(clean, "..") || strings.HasPrefix(clean, "/") {
			continue
		}
		if clean == "mod-settings.dat" {
			_ = extractZipFile(f, filepath.Join(modsDir, "mod-settings.dat"))
			continue
		}
		if strings.HasPrefix(clean, "local_mods/") {
			rel := strings.TrimPrefix(clean, "local_mods/")
			if rel == "" || rel == "." {
				continue
			}
			dest := filepath.Join(modsDir, filepath.FromSlash(rel))
			// Guard against zip slip.
			if !strings.HasPrefix(filepath.Clean(dest), filepath.Clean(modsDir)+string(os.PathSeparator)) {
				continue
			}
			if f.FileInfo().IsDir() {
				_ = os.MkdirAll(dest, 0o755)
				continue
			}
			if err := extractZipFile(f, dest); err != nil {
				summary.Warnings = append(summary.Warnings, fmt.Sprintf("extract %s: %v", rel, err))
				continue
			}
			top := strings.Split(rel, "/")[0]
			extractedLocal[top] = true
		}
	}

	for top := range extractedLocal {
		summary.Bundled = append(summary.Bundled, top)
	}
	sort.Strings(summary.Bundled)

	// Reconcile extracted local mods immediately so their metadata & info.json are indexed.
	mf, warns, err := m.LoadAndReconcile(mf.ID)
	if err != nil {
		return summary, err
	}
	summary.Warnings = append(summary.Warnings, warns...)
	summary.Manifest = mf

	return m.applyExportEntries(ctx, mf, &exp, summary, downloadPortal, onProgress)
}

func (m *Manager) importFactorioSave(
	ctx context.Context,
	savePath string,
	packNameOverride string,
	downloadPortal bool,
	onProgress func(modName string, downloaded, total int64),
) (*ImportSummary, error) {
	meta, err := factorio.ParseSaveMods(savePath)
	if err != nil {
		return nil, err
	}
	name := packNameOverride
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(savePath), filepath.Ext(savePath))
	}
	exp := &ExportManifest{
		FormatVersion:   1,
		Name:            name,
		Description:     fmt.Sprintf("Imported from Factorio save %s (Factorio %s)", filepath.Base(savePath), meta.FactorioVersion.String()),
		FactorioVersion: meta.FactorioVersion.MajorMinor(),
	}
	for _, sm := range meta.Mods {
		src := SourcePortal
		if factorio.IsBuiltinMod(sm.Name) {
			src = SourceBuiltin
		}
		exp.Mods = append(exp.Mods, ExportModEntry{
			Name:    sm.Name,
			Version: sm.Version,
			Enabled: true,
			Source:  src,
		})
	}
	return m.importExportManifest(ctx, exp, "factorio-save", packNameOverride, downloadPortal, onProgress)
}

func (m *Manager) importExportManifest(
	ctx context.Context,
	exp *ExportManifest,
	sourceType string,
	packNameOverride string,
	downloadPortal bool,
	onProgress func(modName string, downloaded, total int64),
) (*ImportSummary, error) {
	name := exp.Name
	if packNameOverride != "" {
		name = packNameOverride
	}
	if name == "" {
		name = "imported-pack"
	}
	mf, err := m.CreatePack(name, exp.FactorioVersion, exp.Description, false)
	if err != nil {
		return nil, err
	}
	summary := &ImportSummary{
		Manifest:   mf,
		SourceType: sourceType,
	}
	return m.applyExportEntries(ctx, mf, exp, summary, downloadPortal, onProgress)
}

func (m *Manager) applyExportEntries(
	ctx context.Context,
	mf *Manifest,
	exp *ExportManifest,
	summary *ImportSummary,
	downloadPortal bool,
	onProgress func(modName string, downloaded, total int64),
) (*ImportSummary, error) {
	var toDownload []string
	pinned := make(map[string]string)
	desiredEnabled := make(map[string]bool)

	// Start by resetting built-ins to false unless explicitly enabled in export (except base).
	for _, b := range factorio.BuiltinMods {
		if entry, ok := mf.Mods[b]; ok {
			entry.Enabled = (b == "base")
			mf.Mods[b] = entry
		}
	}

	for _, mod := range exp.Mods {
		desiredEnabled[mod.Name] = mod.Enabled

		if mod.Source == SourceBuiltin || factorio.IsBuiltinMod(mod.Name) {
			entry := mf.Mods[mod.Name]
			entry.Name = mod.Name
			entry.Source = SourceBuiltin
			entry.Enabled = mod.Enabled
			if entry.Version == "" {
				entry.Version = mf.FactorioVersion
			}
			mf.Mods[mod.Name] = entry
			continue
		}

		// Already extracted from bundle?
		if existing, ok := mf.Mods[mod.Name]; ok && !existing.MissingFile {
			existing.Enabled = mod.Enabled
			mf.Mods[mod.Name] = existing
			continue
		}

		if mod.Source == SourceLocal {
			// Non-uploaded local mod that wasn't bundled: record cleanly and warn without breaking!
			mf.Mods[mod.Name] = ModEntry{
				Name:        mod.Name,
				Title:       mod.Name,
				Version:     mod.Version,
				Enabled:     mod.Enabled,
				Source:      SourceLocal,
				FileName:    mod.FileName,
				MissingFile: true,
			}
			summary.Warnings = append(summary.Warnings,
				fmt.Sprintf("local/non-uploaded mod %q (%s) was not bundled — add it manually with `fmm mod add-local`", mod.Name, mod.Version))
			continue
		}

		if downloadPortal && m.Portal != nil {
			toDownload = append(toDownload, mod.Name)
			if mod.Version != "" {
				pinned[mod.Name] = mod.Version
			}
		} else {
			mf.Mods[mod.Name] = ModEntry{
				Name:        mod.Name,
				Title:       mod.Name,
				Version:     mod.Version,
				Enabled:     mod.Enabled,
				Source:      SourcePortal,
				MissingFile: true,
			}
			summary.Skipped = append(summary.Skipped, mod.Name)
		}
	}

	if err := m.saveManifest(mf); err != nil {
		return summary, err
	}

	if len(toDownload) > 0 {
		instRes, err := m.InstallMods(ctx, mf.ID, toDownload, pinned, false, onProgress)
		if instRes != nil {
			summary.Installed = append(summary.Installed, instRes.Installed...)
			summary.Unresolved = append(summary.Unresolved, instRes.Unresolved...)
			summary.Warnings = append(summary.Warnings, instRes.Warnings...)
		}
		if err != nil {
			summary.Warnings = append(summary.Warnings, fmt.Sprintf("partial download: %v", err))
		}
		// Restore exact enabled/disabled state from export manifest (InstallMods enables downloaded mods by default).
		mf, _, _ = m.LoadAndReconcile(mf.ID)
		for name, en := range desiredEnabled {
			if entry, ok := mf.Mods[name]; ok {
				entry.Enabled = en
				mf.Mods[name] = entry
			}
		}
		_ = m.saveManifest(mf)
		summary.Manifest = mf
	}

	return summary, nil
}

func writeZipBytes(zw *zip.Writer, name string, data []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func addFileToZip(zw *zip.Writer, srcPath, zipName string) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()

	w, err := zw.Create(zipName)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

func addDirToZip(zw *zip.Writer, srcDir, zipPrefix string) error {
	return filepath.Walk(srcDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		return addFileToZip(zw, p, path.Join(zipPrefix, filepath.ToSlash(rel)))
	})
}

func extractZipFile(f *zip.File, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
