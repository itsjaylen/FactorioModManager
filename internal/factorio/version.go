package factorio

import (
	"fmt"
	"strconv"
	"strings"
)

// Version represents a Factorio mod or game version (major.minor.patch).
type Version struct {
	Major int
	Minor int
	Patch int
}

// ParseVersion parses a Factorio version string such as "2.0", "2.0.14", or "0.15.0".
func ParseVersion(s string) (Version, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return Version{}, fmt.Errorf("empty version string")
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return Version{}, fmt.Errorf("invalid factorio version %q", s)
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil || major < 0 {
		return Version{}, fmt.Errorf("invalid major version in %q", s)
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil || minor < 0 {
		return Version{}, fmt.Errorf("invalid minor version in %q", s)
	}
	patch := 0
	if len(parts) == 3 {
		patch, err = strconv.Atoi(parts[2])
		if err != nil || patch < 0 {
			return Version{}, fmt.Errorf("invalid patch version in %q", s)
		}
	}
	return Version{Major: major, Minor: minor, Patch: patch}, nil
}

// String formats the version as major.minor.patch.
func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// MajorMinor returns "major.minor" (used for Factorio compatibility checks like "2.0").
func (v Version) MajorMinor() string {
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

// Compare returns -1 if v < other, 0 if v == other, +1 if v > other.
func (v Version) Compare(other Version) int {
	if v.Major != other.Major {
		if v.Major < other.Major {
			return -1
		}
		return 1
	}
	if v.Minor != other.Minor {
		if v.Minor < other.Minor {
			return -1
		}
		return 1
	}
	if v.Patch != other.Patch {
		if v.Patch < other.Patch {
			return -1
		}
		return 1
	}
	return 0
}

// Satisfies checks whether v satisfies a version constraint operator and target.
// Supported operators: "", "=", "==", "<", "<=", ">", ">=".
func (v Version) Satisfies(op string, target Version) bool {
	cmp := v.Compare(target)
	switch strings.TrimSpace(op) {
	case "", "=", "==":
		return cmp == 0
	case "!=":
		return cmp != 0
	case "<":
		return cmp < 0
	case "<=":
		return cmp <= 0
	case ">":
		return cmp > 0
	case ">=":
		return cmp >= 0
	default:
		return false
	}
}

// CompareVersionStrings compares two version strings, falling back to lexicographical compare if invalid.
func CompareVersionStrings(a, b string) int {
	va, errA := ParseVersion(a)
	vb, errB := ParseVersion(b)
	if errA == nil && errB == nil {
		return va.Compare(vb)
	}
	return strings.Compare(a, b)
}

// CompatibleFactorioVersion checks whether a mod's factorio_version matches the target Factorio major.minor.
func CompatibleFactorioVersion(modFactorioVer, targetFactorioVer string) bool {
	if strings.TrimSpace(modFactorioVer) == "" || strings.TrimSpace(targetFactorioVer) == "" {
		return true
	}
	vm, errM := ParseVersion(modFactorioVer)
	vt, errT := ParseVersion(targetFactorioVer)
	if errM != nil || errT != nil {
		return strings.TrimSpace(modFactorioVer) == strings.TrimSpace(targetFactorioVer)
	}
	return vm.Major == vt.Major && vm.Minor == vt.Minor
}
