package portal

import (
	"strings"

	"github.com/jaylen/factorio-modpackmanager/internal/factorio"
)

// ChangelogSection represents one version entry parsed from a Factorio Mod Portal changelog.
type ChangelogSection struct {
	Version string
	Date    string
	Body    string
}

// ParseChangelog parses a standard Factorio changelog string into structured sections.
func ParseChangelog(raw string) []ChangelogSection {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")

	var sections []ChangelogSection
	var cur *ChangelogSection
	var bodyLines []string

	flush := func() {
		if cur != nil {
			cur.Body = strings.TrimSpace(strings.Join(bodyLines, "\n"))
			sections = append(sections, *cur)
			cur = nil
			bodyLines = nil
		}
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		// Factorio changelog divider line: 5+ dashes
		if len(trimmed) >= 5 && strings.Trim(trimmed, "-") == "" {
			flush()
			continue
		}
		if strings.HasPrefix(trimmed, "Version:") {
			if cur != nil {
				flush()
			}
			cur = &ChangelogSection{
				Version: strings.TrimSpace(strings.TrimPrefix(trimmed, "Version:")),
			}
			continue
		}
		if cur != nil {
			if cur.Date == "" && strings.HasPrefix(trimmed, "Date:") && len(bodyLines) == 0 {
				cur.Date = strings.TrimSpace(strings.TrimPrefix(trimmed, "Date:"))
				continue
			}
			bodyLines = append(bodyLines, line)
		}
	}
	flush()
	return sections
}

// ExtractChangelogSince returns a concise, human-readable changelog excerpt containing
// versions strictly newer than currentVersion (up to maxSections; if currentVersion is empty,
// returns the latest maxSections entries).
func ExtractChangelogSince(raw, currentVersion string, maxSections int) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if maxSections <= 0 {
		maxSections = 5
	}
	sections := ParseChangelog(raw)
	if len(sections) == 0 {
		// Unstructured changelog fallback: return first 20 non-empty lines.
		lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
		if len(lines) > 20 {
			lines = append(lines[:20], "...")
		}
		return strings.TrimSpace(strings.Join(lines, "\n"))
	}

	var matched []ChangelogSection
	for _, s := range sections {
		if currentVersion != "" && s.Version != "" {
			if factorio.CompareVersionStrings(s.Version, currentVersion) <= 0 {
				continue
			}
		}
		matched = append(matched, s)
		if len(matched) >= maxSections {
			break
		}
	}
	if len(matched) == 0 {
		return ""
	}

	var sb strings.Builder
	for i, s := range matched {
		if i > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString("Version ")
		sb.WriteString(s.Version)
		if s.Date != "" {
			sb.WriteString(" (")
			sb.WriteString(s.Date)
			sb.WriteString(")")
		}
		if s.Body != "" {
			sb.WriteString("\n")
			sb.WriteString(s.Body)
		}
	}
	return sb.String()
}
