package factorio

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// DependencyKind classifies a Factorio dependency specification.
type DependencyKind string

const (
	DepRequired       DependencyKind = "required"
	DepRequiredNoOrd  DependencyKind = "required_no_order"
	DepOptional       DependencyKind = "optional"
	DepHiddenOptional DependencyKind = "hidden_optional"
	DepRecommended    DependencyKind = "recommended"
	DepIncompatible   DependencyKind = "incompatible"
)

// Dependency represents a parsed Factorio info.json dependency entry.
type Dependency struct {
	Raw        string         `json:"raw"`
	Kind       DependencyKind `json:"kind"`
	Name       string         `json:"name"`
	Operator   string         `json:"operator,omitempty"`
	Version    string         `json:"version,omitempty"`
	HasVersion bool           `json:"has_version"`
}

// IsRequired reports whether this dependency must be present and enabled.
func (d Dependency) IsRequired() bool {
	return d.Kind == DepRequired || d.Kind == DepRequiredNoOrd
}

// IsOptional reports whether this dependency is optional, hidden-optional, or recommended.
func (d Dependency) IsOptional() bool {
	return d.Kind == DepOptional || d.Kind == DepHiddenOptional || d.Kind == DepRecommended
}

// IsIncompatible reports whether this dependency marks an incompatible mod.
func (d Dependency) IsIncompatible() bool {
	return d.Kind == DepIncompatible
}

// MatchesVersion checks whether a candidate mod version satisfies this dependency's constraint.
func (d Dependency) MatchesVersion(ver string) bool {
	if !d.HasVersion {
		return true
	}
	v, err := ParseVersion(ver)
	if err != nil {
		return false
	}
	target, err := ParseVersion(d.Version)
	if err != nil {
		return false
	}
	return v.Satisfies(d.Operator, target)
}

var depRegex = regexp.MustCompile(`^\s*(\(\?\)|\(\+\)|[?!~+])?\s*(.+?)(?:\s*(<=|>=|==|!=|=|<|>)\s*(\d+\.\d+(?:\.\d+)?))?\s*$`)

// ParseDependency parses a Factorio dependency string from info.json.
func ParseDependency(raw string) (Dependency, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Dependency{}, fmt.Errorf("empty dependency string")
	}
	m := depRegex.FindStringSubmatch(trimmed)
	if m == nil {
		return Dependency{}, fmt.Errorf("invalid dependency syntax %q", raw)
	}
	prefix := m[1]
	name := strings.TrimSpace(m[2])
	op := strings.TrimSpace(m[3])
	ver := strings.TrimSpace(m[4])

	if name == "" {
		return Dependency{}, fmt.Errorf("missing mod name in dependency %q", raw)
	}

	kind := DepRequired
	switch prefix {
	case "!":
		kind = DepIncompatible
	case "?":
		kind = DepOptional
	case "(?)":
		kind = DepHiddenOptional
	case "+", "(+)":
		kind = DepRecommended
	case "~":
		kind = DepRequiredNoOrd
	}

	return Dependency{
		Raw:        trimmed,
		Kind:       kind,
		Name:       name,
		Operator:   op,
		Version:    ver,
		HasVersion: op != "" && ver != "",
	}, nil
}

// BuiltinMods are default official game/DLC mods shipped with Factorio rather than the Mod Portal.
// Additional built-ins from the user's installed Factorio data/ directory are registered dynamically at startup.
var BuiltinMods = []string{
	"base",
	"elevated-rails",
	"quality",
	"recycler",
	"space-age",
}

var (
	builtinMu  sync.RWMutex
	builtinSet = map[string]bool{
		"core":           true,
		"base":           true,
		"elevated-rails": true,
		"quality":        true,
		"recycler":       true,
		"space-age":      true,
	}
)

// RegisterBuiltinMods registers additional built-in mod names discovered from Factorio's data/ directory.
func RegisterBuiltinMods(names ...string) {
	builtinMu.Lock()
	defer builtinMu.Unlock()
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n != "" {
			builtinSet[n] = true
		}
	}
}

// AllBuiltinMods returns all known built-in Factorio/DLC mod names (excluding implicit "core").
func AllBuiltinMods() []string {
	builtinMu.RLock()
	defer builtinMu.RUnlock()
	out := make([]string, 0, len(builtinSet))
	for name := range builtinSet {
		if name == "core" {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// IsBuiltinMod reports whether name is a built-in Factorio/DLC mod shipped in Factorio's data/ directory.
func IsBuiltinMod(name string) bool {
	builtinMu.RLock()
	defer builtinMu.RUnlock()
	return builtinSet[name]
}
