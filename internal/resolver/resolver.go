package resolver

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
)

// InstalledMod represents a mod present in a modpack (builtin, portal, or local/non-uploaded).
type InstalledMod struct {
	Name            string
	Version         string
	FactorioVersion string
	Enabled         bool
	Source          string // "builtin", "portal", "local"
	Dependencies    []factorio.Dependency
}

// IssueSeverity indicates how serious a dependency diagnostic is.
type IssueSeverity string

const (
	SeverityError   IssueSeverity = "error"
	SeverityWarning IssueSeverity = "warning"
)

// IssueKind categorizes a dependency check finding.
type IssueKind string

const (
	IssueMissingDep      IssueKind = "missing_dependency"
	IssueDisabledDep     IssueKind = "disabled_dependency"
	IssueVersionMismatch IssueKind = "version_mismatch"
	IssueConflict        IssueKind = "conflict"
	IssueFactorioVersion IssueKind = "factorio_version_mismatch"
)

// Issue describes a single dependency problem in a modpack.
type Issue struct {
	Severity   IssueSeverity `json:"severity"`
	Kind       IssueKind     `json:"kind"`
	Mod        string        `json:"mod"`
	Target     string        `json:"target"`
	Constraint string        `json:"constraint,omitempty"`
	Message    string        `json:"message"`
}

// CheckReport summarizes dependency health for a modpack.
type CheckReport struct {
	Issues []Issue `json:"issues"`
}

// HasErrors reports whether any error-level issues exist.
func (r *CheckReport) HasErrors() bool {
	for _, iss := range r.Issues {
		if iss.Severity == SeverityError {
			return true
		}
	}
	return false
}

// Check analyzes all enabled mods in a modpack for missing deps, disabled deps, version mismatches,
// Factorio version incompatibilities, and `!` conflicts. Works seamlessly with local/non-uploaded mods.
func Check(installed map[string]InstalledMod, targetFactorioVersion string) *CheckReport {
	report := &CheckReport{}

	names := make([]string, 0, len(installed))
	for name := range installed {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		mod := installed[name]
		if !mod.Enabled {
			continue
		}

		if mod.Source != "builtin" && targetFactorioVersion != "" && mod.FactorioVersion != "" {
			if !factorio.CompatibleFactorioVersion(mod.FactorioVersion, targetFactorioVersion) {
				report.Issues = append(report.Issues, Issue{
					Severity: SeverityWarning,
					Kind:     IssueFactorioVersion,
					Mod:      mod.Name,
					Target:   targetFactorioVersion,
					Message:  fmt.Sprintf("%s targets Factorio %s, pack targets %s", mod.Name, mod.FactorioVersion, targetFactorioVersion),
				})
			}
		}

		for _, dep := range mod.Dependencies {
			target, exists := installed[dep.Name]

			if dep.IsIncompatible() {
				if exists && target.Enabled {
					if !dep.HasVersion || target.Source == "builtin" || dep.MatchesVersion(target.Version) {
						report.Issues = append(report.Issues, Issue{
							Severity:   SeverityError,
							Kind:       IssueConflict,
							Mod:        mod.Name,
							Target:     dep.Name,
							Constraint: dep.Raw,
							Message:    fmt.Sprintf("%s is incompatible with %s (%s)", mod.Name, dep.Name, dep.Raw),
						})
					}
				}
				continue
			}

			if !dep.IsRequired() {
				continue
			}
			if dep.Name == "core" {
				continue
			}

			if !exists {
				report.Issues = append(report.Issues, Issue{
					Severity:   SeverityError,
					Kind:       IssueMissingDep,
					Mod:        mod.Name,
					Target:     dep.Name,
					Constraint: dep.Raw,
					Message:    fmt.Sprintf("%s requires missing mod %q (%s)", mod.Name, dep.Name, dep.Raw),
				})
				continue
			}

			if !target.Enabled {
				report.Issues = append(report.Issues, Issue{
					Severity:   SeverityError,
					Kind:       IssueDisabledDep,
					Mod:        mod.Name,
					Target:     dep.Name,
					Constraint: dep.Raw,
					Message:    fmt.Sprintf("%s requires %q, which is installed but disabled", mod.Name, dep.Name),
				})
				continue
			}

			// For built-in mods (base, space-age, etc.), validate against pack's Factorio version when available.
			targetVer := target.Version
			if target.Source == "builtin" && (targetVer == "" || targetVer == "0.0.0") {
				targetVer = targetFactorioVersion
			}
			if dep.HasVersion && targetVer != "" && !dep.MatchesVersion(targetVer) {
				// For built-in mods where we only know major.minor (e.g. "2.0" -> 2.0.0) and dep asks >= 2.0.14,
				// avoid false positives when major.minor matches.
				if target.Source == "builtin" && factorio.CompatibleFactorioVersion(targetVer, dep.Version) {
					continue
				}
				report.Issues = append(report.Issues, Issue{
					Severity:   SeverityError,
					Kind:       IssueVersionMismatch,
					Mod:        mod.Name,
					Target:     dep.Name,
					Constraint: dep.Raw,
					Message:    fmt.Sprintf("%s requires %s, but %s is installed", mod.Name, dep.Raw, targetVer),
				})
			}
		}
	}

	return report
}

// PlannedInstall is a portal mod release selected by the dependency resolver.
type PlannedInstall struct {
	ModName    string
	Title      string
	Release    portal.Release
	Requested  bool // True if explicitly requested by user, false if pulled in as a dependency
	RequiredBy string
}

// InstallPlan is the output of ResolveInstall.
type InstallPlan struct {
	ToDownload     []PlannedInstall
	ToEnable       []string // Already installed locally (portal or non-uploaded), just disabled
	AlreadySatisf  []string
	Unresolved     []string // Missing deps that don't exist on the portal or have no compatible release
	Conflicts      []string // Potential conflicts detected against enabled/planned mods
}

// ResolveInstall computes transitive required dependencies for requested mods against the portal service
// while gracefully honoring already-installed local/non-uploaded mods and built-in DLCs.
func ResolveInstall(
	ctx context.Context,
	svc *portal.Service,
	requested []string,
	pinnedVersions map[string]string,
	installed map[string]InstalledMod,
	targetFactorioVersion string,
) (*InstallPlan, error) {
	plan := &InstallPlan{}
	planned := make(map[string]PlannedInstall)
	toEnableSet := make(map[string]bool)
	alreadySet := make(map[string]bool)
	unresolvedSet := make(map[string]bool)
	visited := make(map[string]bool)

	type queueItem struct {
		name       string
		constraint *factorio.Dependency
		requested  bool
		requiredBy string
	}

	queue := make([]queueItem, 0, len(requested))
	for _, name := range requested {
		queue = append(queue, queueItem{name: name, requested: true})
	}

	for len(queue) > 0 {
		// Process one BFS wave at a time so we can prefetch /api/mods/{name}/full concurrently!
		wave := queue
		queue = nil

		var toFetch []queueItem
		var fetchNames []string
		fetchSeen := make(map[string]bool)

		for _, item := range wave {
			if factorio.IsBuiltinMod(item.name) {
				if item.name != "core" {
					if cur, ok := installed[item.name]; !ok || !cur.Enabled {
						toEnableSet[item.name] = true
					}
				}
				continue
			}

			// If not explicitly requested (i.e. transitive dependency) and already installed with a satisfying version,
			// reuse it even if it is a non-uploaded local mod, while still walking its transitive dependencies!
			if !item.requested {
				if cur, ok := installed[item.name]; ok {
					versionOK := item.constraint == nil || !item.constraint.HasVersion || item.constraint.MatchesVersion(cur.Version)
					if versionOK {
						if !cur.Enabled {
							toEnableSet[item.name] = true
						} else {
							alreadySet[item.name] = true
						}
						if !visited[item.name] {
							visited[item.name] = true
							for _, d := range cur.Dependencies {
								if d.IsRequired() {
									dc := d
									queue = append(queue, queueItem{name: d.Name, constraint: &dc, requiredBy: item.name})
								}
							}
						}
						continue
					}
				}
			}

			if visited[item.name] {
				continue
			}
			visited[item.name] = true
			toFetch = append(toFetch, item)
			if !fetchSeen[item.name] {
				fetchSeen[item.name] = true
				fetchNames = append(fetchNames, item.name)
			}
		}

		if len(toFetch) == 0 {
			continue
		}

		// IMPORTANT: Use /api/mods/{name}/full (GetModsFullBatch) because the short /api/mods/{name}
		// endpoint on the Factorio Mod Portal strips `dependencies` from `info_json`!
		fetched := svc.GetModsFullBatch(ctx, fetchNames, false, 6)

		for _, item := range toFetch {
			fr := fetched[item.name]
			modFull, err := fr.Mod, fr.Err
			if err != nil {
				if errors.Is(err, portal.ErrModNotFound) {
					// Non-uploaded mod! Check if it already exists locally.
					if cur, ok := installed[item.name]; ok {
						if !cur.Enabled {
							toEnableSet[item.name] = true
						} else {
							alreadySet[item.name] = true
						}
						for _, d := range cur.Dependencies {
							if d.IsRequired() {
								dc := d
								queue = append(queue, queueItem{name: d.Name, constraint: &dc, requiredBy: item.name})
							}
						}
						continue
					}
					msg := fmt.Sprintf("%q not found on Factorio Mod Portal", item.name)
					if item.requiredBy != "" {
						msg += fmt.Sprintf(" (required by %s — if it is a local/private mod, add it manually)", item.requiredBy)
					}
					if !unresolvedSet[msg] {
						unresolvedSet[msg] = true
						plan.Unresolved = append(plan.Unresolved, msg)
					}
					continue
				}
				return nil, fmt.Errorf("fetch metadata for %q: %w", item.name, err)
			}

			var rel *portal.Release
			if pinned, ok := pinnedVersions[item.name]; ok && pinned != "" {
				rel = portal.FindRelease(modFull.Releases, pinned)
			}
			if rel == nil {
				rel = portal.BestRelease(modFull.Releases, targetFactorioVersion, item.constraint)
			}
			if rel == nil {
				msg := fmt.Sprintf("no release of %q compatible with Factorio %s", item.name, targetFactorioVersion)
				if item.constraint != nil && item.constraint.HasVersion {
					msg += fmt.Sprintf(" matching %s", item.constraint.Raw)
				}
				if !unresolvedSet[msg] {
					unresolvedSet[msg] = true
					plan.Unresolved = append(plan.Unresolved, msg)
				}
				continue
			}

			// If exact version is already installed locally, no need to re-download.
			if cur, ok := installed[item.name]; ok && cur.Version == rel.Version {
				if !cur.Enabled {
					toEnableSet[item.name] = true
				} else {
					alreadySet[item.name] = true
				}
			} else {
				planned[item.name] = PlannedInstall{
					ModName:    modFull.Name,
					Title:      modFull.Title,
					Release:    *rel,
					Requested:  item.requested,
					RequiredBy: item.requiredBy,
				}
			}

			for _, rawDep := range rel.InfoJSON.Dependencies {
				dep, err := factorio.ParseDependency(rawDep)
				if err != nil {
					continue
				}
				if dep.IsIncompatible() {
					if cur, ok := installed[dep.Name]; ok && cur.Enabled {
						plan.Conflicts = append(plan.Conflicts, fmt.Sprintf("%s conflicts with currently enabled mod %s (%s)", modFull.Name, dep.Name, dep.Raw))
					}
					continue
				}
				if dep.IsRequired() {
					dc := dep
					queue = append(queue, queueItem{
						name:       dep.Name,
						constraint: &dc,
						requiredBy: modFull.Name,
					})
				}
			}
		}
	}

	for _, p := range planned {
		plan.ToDownload = append(plan.ToDownload, p)
	}
	sort.Slice(plan.ToDownload, func(i, j int) bool {
		if plan.ToDownload[i].Requested != plan.ToDownload[j].Requested {
			return plan.ToDownload[i].Requested
		}
		return plan.ToDownload[i].ModName < plan.ToDownload[j].ModName
	})
	for name := range toEnableSet {
		plan.ToEnable = append(plan.ToEnable, name)
	}
	sort.Strings(plan.ToEnable)
	for name := range alreadySet {
		plan.AlreadySatisf = append(plan.AlreadySatisf, name)
	}
	sort.Strings(plan.AlreadySatisf)

	// Cross-check conflicts among planned mods as well.
	for _, p := range plan.ToDownload {
		for _, rawDep := range p.Release.InfoJSON.Dependencies {
			dep, err := factorio.ParseDependency(rawDep)
			if err != nil || !dep.IsIncompatible() {
				continue
			}
			if _, inPlan := planned[dep.Name]; inPlan {
				plan.Conflicts = append(plan.Conflicts, fmt.Sprintf("%s conflicts with %s (%s)", p.ModName, dep.Name, dep.Raw))
			}
		}
	}

	return plan, nil
}
