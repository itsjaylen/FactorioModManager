package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// DiagnosedMod describes a mod implicated in a Factorio startup failure or runtime crash log.
type DiagnosedMod struct {
	Name        string
	Version     string
	Source      ModSource
	Enabled     bool
	InPack      bool
	CanRollback bool
	RollbackVer string
	RequiredBy  []string
	Evidence    []string
}

// DiagnoseReport holds the parsed results of inspecting Factorio's log file.
type DiagnoseReport struct {
	PackID          string
	LogPath         string
	FactorioHeader  string
	CleanShutdown   bool
	ErrorSummary    string
	ErrorLines      []string
	ModsToDisable   []string
	ImplicatedMods  []DiagnosedMod
	Suggestions     []string
}

var (
	reModPathMention = regexp.MustCompile(`__([A-Za-z0-9][A-Za-z0-9._-]*)__`)
	reModsToDisable  = regexp.MustCompile(`(?i)mods to be disabled:\s*(.+)`)
	reModNameParen   = regexp.MustCompile(`([A-Za-z0-9][A-Za-z0-9._-]*)\s*\(([^)]+)\)`)
)

// DiagnoseLog inspects a pack's dedicated launch log (or Factorio's factorio-current.log / custom logPath)
// to identify startup failures, Lua/prototype crashes, and implicated mods in packID.
func (m *Manager) DiagnoseLog(packID, logPath string) (*DiagnoseReport, error) {
	if strings.TrimSpace(logPath) == "" {
		// Prefer the pack's own newest captured/isolated log if available and non-empty.
		if strings.TrimSpace(packID) != "" {
			if pLog := m.LatestPackLogPath(packID); pLog != "" {
				logPath = pLog
			}
		}
	}
	if strings.TrimSpace(logPath) == "" {
		if m.Config.FactorioDataDir == "" {
			return nil, fmt.Errorf("factorio_data_dir not configured and no --log path provided")
		}
		logPath = filepath.Join(m.Config.FactorioDataDir, "factorio-current.log")
		if _, err := os.Stat(logPath); err != nil {
			prev := filepath.Join(m.Config.FactorioDataDir, "factorio-previous.log")
			if _, perr := os.Stat(prev); perr == nil {
				logPath = prev
			}
		}
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		return nil, fmt.Errorf("read Factorio log %s: %w", logPath, err)
	}

	var mf *Manifest
	var tree *DepTreeReport
	resolvedPackID := ""
	if strings.TrimSpace(packID) != "" {
		if loaded, _, lerr := m.LoadAndReconcile(packID); lerr == nil {
			mf = loaded
			resolvedPackID = loaded.ID
			tree = BuildDepTreeFromManifest(loaded)
		}
	}

	return analyzeFactorioLog(resolvedPackID, logPath, string(raw), mf, tree, m), nil
}

func analyzeFactorioLog(packID, logPath, content string, mf *Manifest, tree *DepTreeReport, mgr *Manager) *DiagnoseReport {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	rep := &DiagnoseReport{
		PackID:  packID,
		LogPath: logPath,
	}

	evidenceByMod := make(map[string][]string)
	addEvidence := func(modName, line string) {
		modName = strings.TrimSpace(modName)
		if modName == "" || modName == "core" || modName == "base" {
			return
		}
		cur := evidenceByMod[modName]
		if len(cur) < 3 {
			evidenceByMod[modName] = append(cur, strings.TrimSpace(line))
		}
	}

	inErrorBlock := false
	errorBlockLines := 0

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if i == 0 && trimmed != "" {
			rep.FactorioHeader = trimmed
		}
		if strings.Contains(trimmed, "Quitting: user-quit") || strings.HasSuffix(trimmed, "Goodbye") {
			rep.CleanShutdown = true
		}

		// Detect Factorio's explicit "Mods to be disabled:" block.
		if m := reModsToDisable.FindStringSubmatch(trimmed); len(m) == 2 {
			rep.CleanShutdown = false
			for _, part := range strings.Split(m[1], ",") {
				name := strings.TrimSpace(part)
				if idx := strings.IndexAny(name, " ("); idx > 0 {
					name = name[:idx]
				}
				if name != "" && name != "base" {
					rep.ModsToDisable = appendUnique(rep.ModsToDisable, name)
					addEvidence(name, trimmed)
				}
			}
			// Factorio also often lists "• modname (version)" on following lines.
			for j := i + 1; j < len(lines) && j < i+25; j++ {
				sub := strings.TrimSpace(lines[j])
				if sub == "" || strings.Contains(sub, "Info ") || strings.Contains(sub, "Error ") {
					break
				}
				sub = strings.TrimLeft(sub, "•*- \t")
				if pm := reModNameParen.FindStringSubmatch(sub); len(pm) >= 2 {
					name := pm[1]
					if name != "base" && name != "core" {
						rep.ModsToDisable = appendUnique(rep.ModsToDisable, name)
						addEvidence(name, sub)
					}
				}
			}
		}

		isFatalLine := strings.Contains(trimmed, "Failed to load mods:") ||
			strings.Contains(trimmed, "Error ModManager.cpp") ||
			strings.Contains(trimmed, "Error MainLoop.cpp") ||
			strings.Contains(trimmed, "Error Util.cpp") ||
			strings.Contains(trimmed, "Error AppManagerStates.cpp") ||
			strings.Contains(trimmed, "Error AtlasBuilder.cpp") ||
			strings.Contains(trimmed, "Unexpected error occurred")

		if isFatalLine {
			rep.CleanShutdown = false
			inErrorBlock = true
			errorBlockLines = 0
			if rep.ErrorSummary == "" {
				rep.ErrorSummary = trimmed
			}
		}

		if inErrorBlock {
			if trimmed != "" && len(rep.ErrorLines) < 25 {
				rep.ErrorLines = append(rep.ErrorLines, trimmed)
			}
			for _, match := range reModPathMention.FindAllStringSubmatch(trimmed, -1) {
				if len(match) >= 2 {
					addEvidence(match[1], trimmed)
				}
			}
			errorBlockLines++
			if errorBlockLines > 15 || (errorBlockLines > 1 && strings.Contains(trimmed, "Info ")) {
				inErrorBlock = false
			}
		}
	}

	// Build sorted implicated mod list (ModsToDisable prioritized first!).
	seen := make(map[string]bool)
	var ordered []string
	for _, n := range rep.ModsToDisable {
		if !seen[n] {
			seen[n] = true
			ordered = append(ordered, n)
		}
	}
	var rest []string
	for n := range evidenceByMod {
		if !seen[n] {
			seen[n] = true
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	ordered = append(ordered, rest...)

	for _, name := range ordered {
		dm := DiagnosedMod{
			Name:     name,
			Evidence: evidenceByMod[name],
		}
		if mf != nil {
			if entry, ok := mf.Mods[name]; ok {
				dm.InPack = true
				dm.Version = entry.Version
				dm.Source = entry.Source
				dm.Enabled = entry.Enabled
			}
		}
		if tree != nil {
			dm.RequiredBy = tree.RequiredBy[name]
		}
		if mgr != nil && packID != "" && dm.InPack {
			if cands, err := mgr.ModRollbackCandidates(packID, name); err == nil && len(cands) > 0 {
				dm.CanRollback = true
				dm.RollbackVer = cands[0].Version
			}
		}
		rep.ImplicatedMods = append(rep.ImplicatedMods, dm)
	}

	// Generate concrete, actionable next-step commands.
	pRef := packID
	if pRef == "" {
		pRef = "<pack>"
	}
	for _, dm := range rep.ImplicatedMods {
		if dm.CanRollback {
			rep.Suggestions = append(rep.Suggestions, fmt.Sprintf("fmm mod rollback %s %s %s   # roll back to previous retained version", pRef, dm.Name, dm.RollbackVer))
		}
		if len(dm.RequiredBy) > 0 {
			rep.Suggestions = append(rep.Suggestions, fmt.Sprintf("fmm mod disable %s %s --cascade   # disables %s + %d dependent(s)", pRef, dm.Name, dm.Name, len(dm.RequiredBy)))
		} else {
			rep.Suggestions = append(rep.Suggestions, fmt.Sprintf("fmm mod disable %s %s", pRef, dm.Name))
		}
	}
	if len(rep.ErrorLines) > 0 && len(rep.ImplicatedMods) == 0 {
		rep.Suggestions = append(rep.Suggestions, fmt.Sprintf("fmm pack bisect start %s   # binary-search 400+ mods to isolate the culprit in ~9 launches", pRef))
	}

	return rep
}

func appendUnique(list []string, s string) []string {
	for _, v := range list {
		if v == s {
			return list
		}
	}
	return append(list, s)
}
