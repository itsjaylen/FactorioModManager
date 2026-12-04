package pack

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
)

// DepEdge represents a parsed dependency edge from one mod to another.
type DepEdge struct {
	Target   string
	Kind     factorio.DependencyKind
	Raw      string
	Optional bool
}

// DepTreeReport contains the dependency graph, root mods, reverse dependencies,
// and suspected unused library/graphics orphans for a modpack.
type DepTreeReport struct {
	PackID          string
	Mods            map[string]ModEntry
	DependsOn       map[string][]DepEdge
	RequiredBy      map[string][]string
	OptionalBy      map[string][]string
	Roots           []string // Enabled non-builtin mods not required by any other enabled mod
	UnusedLibraries []string // Enabled library/asset-like mods with zero enabled dependents
}

// WhyModReport explains why a single mod is installed in a pack.
type WhyModReport struct {
	Mod        ModEntry
	DependsOn  []DepEdge
	RequiredBy []string
	OptionalBy []string
	Chains     [][]string // Dependency chains from top-level roots -> Mod
	IsRoot     bool
}

// BuildDepTree constructs the forward & reverse dependency graph for a pack.
func (m *Manager) BuildDepTree(packID string) (*DepTreeReport, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}

	rep := &DepTreeReport{
		PackID:     mf.ID,
		Mods:       mf.Mods,
		DependsOn:  make(map[string][]DepEdge, len(mf.Mods)),
		RequiredBy: make(map[string][]string),
		OptionalBy: make(map[string][]string),
	}

	for name, mod := range mf.Mods {
		if !mod.Enabled {
			continue
		}
		for _, rawDep := range mod.Dependencies {
			dep, err := factorio.ParseDependency(rawDep)
			if err != nil || dep.IsIncompatible() {
				continue
			}
			isOpt := dep.IsOptional()
			rep.DependsOn[name] = append(rep.DependsOn[name], DepEdge{
				Target:   dep.Name,
				Kind:     dep.Kind,
				Raw:      rawDep,
				Optional: isOpt,
			})
			if isOpt {
				rep.OptionalBy[dep.Name] = append(rep.OptionalBy[dep.Name], name)
			} else {
				rep.RequiredBy[dep.Name] = append(rep.RequiredBy[dep.Name], name)
			}
		}
		sort.Slice(rep.DependsOn[name], func(i, j int) bool {
			return rep.DependsOn[name][i].Target < rep.DependsOn[name][j].Target
		})
	}

	for k := range rep.RequiredBy {
		sort.Strings(rep.RequiredBy[k])
	}
	for k := range rep.OptionalBy {
		sort.Strings(rep.OptionalBy[k])
	}

	for name, mod := range mf.Mods {
		if !mod.Enabled || mod.Source == SourceBuiltin {
			continue
		}
		if len(rep.RequiredBy[name]) == 0 {
			rep.Roots = append(rep.Roots, name)
			if len(rep.OptionalBy[name]) == 0 && looksLikeLibraryMod(name, mod.Title) {
				rep.UnusedLibraries = append(rep.UnusedLibraries, name)
			}
		}
	}
	sort.Strings(rep.Roots)
	sort.Strings(rep.UnusedLibraries)
	return rep, nil
}

// WhyMod traces why a specific mod is installed in a pack (direct dependents & full chains from roots).
func (m *Manager) WhyMod(packID, modName string) (*WhyModReport, error) {
	tree, err := m.BuildDepTree(packID)
	if err != nil {
		return nil, err
	}
	mod, ok := tree.Mods[modName]
	if !ok {
		return nil, fmt.Errorf("mod %q not found in pack %q", modName, packID)
	}

	rep := &WhyModReport{
		Mod:        mod,
		DependsOn:  tree.DependsOn[modName],
		RequiredBy: tree.RequiredBy[modName],
		OptionalBy: tree.OptionalBy[modName],
		IsRoot:     len(tree.RequiredBy[modName]) == 0,
	}

	// Walk reverse required-by edges up to roots (cycle-safe, capped to 12 chains).
	var walk func(cur string, path []string, seen map[string]bool)
	walk = func(cur string, path []string, seen map[string]bool) {
		if len(rep.Chains) >= 12 {
			return
		}
		parents := tree.RequiredBy[cur]
		if len(parents) == 0 {
			if len(path) > 1 {
				chain := make([]string, len(path))
				for i := range path {
					chain[i] = path[len(path)-1-i]
				}
				rep.Chains = append(rep.Chains, chain)
			}
			return
		}
		for _, p := range parents {
			if seen[p] {
				continue
			}
			seen[p] = true
			walk(p, append(path, p), seen)
			delete(seen, p)
		}
	}
	walk(modName, []string{modName}, map[string]bool{modName: true})
	return rep, nil
}

func looksLikeLibraryMod(name, title string) bool {
	low := strings.ToLower(name)
	tlow := strings.ToLower(title)
	if low == "flib" || low == "stdlib" || low == "lslib" || low == "simhelper" {
		return true
	}
	for _, suf := range []string{"-lib", "_lib", "-library", "-graphics", "-graphics-1", "-graphics-2", "-graphics-3", "-graphics-4", "-graphics-5", "-assets", "assets", "-postprocess", "-core"} {
		if strings.HasSuffix(low, suf) {
			return true
		}
	}
	if strings.Contains(tlow, "library") || strings.Contains(tlow, "graphics pack") {
		return true
	}
	return false
}
