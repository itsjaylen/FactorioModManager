package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
)

type depNeighborItem struct {
	Name      string
	Relation  string // "REQUIRED BY", "OPTIONAL FOR", "DEPENDS ON", "OPT DEP"
	Jumpable  bool
}

func (m *Model) reloadDepTree() {
	m.depTree = pack.BuildDepTreeFromManifest(m.currentMF)
	if m.depRoleFilter == "" {
		m.depRoleFilter = "all"
	}
	// If drilled-in mod disappeared, exit drill-down cleanly.
	if m.depFocusMod != "" {
		if _, ok := m.depTree.Mods[m.depFocusMod]; !ok {
			m.depFocusMod = ""
			m.depBreadcrumbs = nil
			m.depNeighbors = nil
		} else {
			m.rebuildDepNeighbors()
		}
	}
	m.applyDepFilter()
}

func (m *Model) applyDepFilter() {
	if m.depTree == nil {
		m.filteredDeps = nil
		m.depCursor = 0
		return
	}
	var base []string
	switch m.depRoleFilter {
	case "root":
		base = m.depTree.Roots
	case "standalone":
		base = m.depTree.Standalone
	case "stray":
		base = m.depTree.UnusedLibraries
	case "lib":
		base = m.depTree.SharedLibs
	default:
		base = m.depTree.EnabledMods
	}

	q := strings.ToLower(strings.TrimSpace(m.depFilter.Value()))
	if q == "" {
		m.filteredDeps = append([]string(nil), base...)
	} else {
		var out []string
		for _, name := range base {
			mod := m.depTree.Mods[name]
			if strings.Contains(strings.ToLower(name), q) ||
				strings.Contains(strings.ToLower(mod.Title), q) ||
				strings.Contains(strings.ToLower(m.depTree.ModRole(name)), q) {
				out = append(out, name)
			}
		}
		m.filteredDeps = out
	}
	if m.depCursor >= len(m.filteredDeps) {
		m.depCursor = max(0, len(m.filteredDeps)-1)
	}
}

func (m *Model) focusDepMod(modName string, pushBreadcrumb bool) {
	if m.depTree == nil {
		return
	}
	if pushBreadcrumb && m.depFocusMod != "" && m.depFocusMod != modName {
		m.depBreadcrumbs = append(m.depBreadcrumbs, m.depFocusMod)
	}
	m.depFocusMod = modName
	m.depNeighborCursor = 0
	m.rebuildDepNeighbors()
}

func (m *Model) rebuildDepNeighbors() {
	m.depNeighbors = nil
	if m.depTree == nil || m.depFocusMod == "" {
		return
	}
	for _, parent := range m.depTree.RequiredBy[m.depFocusMod] {
		_, ok := m.depTree.Mods[parent]
		m.depNeighbors = append(m.depNeighbors, depNeighborItem{
			Name:     parent,
			Relation: "↑ REQ BY",
			Jumpable: ok,
		})
	}
	for _, parent := range m.depTree.OptionalBy[m.depFocusMod] {
		_, ok := m.depTree.Mods[parent]
		m.depNeighbors = append(m.depNeighbors, depNeighborItem{
			Name:     parent,
			Relation: "↑ OPT BY",
			Jumpable: ok,
		})
	}
	for _, edge := range m.depTree.NonBuiltinDeps(m.depFocusMod, true) {
		rel := "↓ REQUIRES"
		if edge.Optional {
			rel = "↓ OPTIONAL"
		}
		_, ok := m.depTree.Mods[edge.Target]
		m.depNeighbors = append(m.depNeighbors, depNeighborItem{
			Name:     edge.Target,
			Relation: rel,
			Jumpable: ok,
		})
	}
	if m.depNeighborCursor >= len(m.depNeighbors) {
		m.depNeighborCursor = max(0, len(m.depNeighbors)-1)
	}
}

func (m Model) handleDepFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.depFiltering = false
		m.depFilter.Blur()
		m.depFilter.SetValue("")
		m.applyDepFilter()
		return m, nil
	case "enter":
		m.depFiltering = false
		m.depFilter.Blur()
		return m, nil
	}
	var cmd tea.Cmd
	m.depFilter, cmd = m.depFilter.Update(msg)
	m.applyDepFilter()
	return m, cmd
}

func (m Model) handleDepsKey(k string) (tea.Model, tea.Cmd) {
	kb := &m.mgr.Config.Keybinds

	// Drill-down graph explorer mode for a focused mod.
	if m.depFocusMod != "" {
		switch {
		case k == "esc" || k == "backspace" || config.MatchesKey(k, kb.Left):
			if len(m.depBreadcrumbs) > 0 {
				prev := m.depBreadcrumbs[len(m.depBreadcrumbs)-1]
				m.depBreadcrumbs = m.depBreadcrumbs[:len(m.depBreadcrumbs)-1]
				m.focusDepMod(prev, false)
			} else {
				m.depFocusMod = ""
				m.depNeighbors = nil
			}
			return m, nil
		case config.MatchesKey(k, kb.Down):
			if m.depNeighborCursor < len(m.depNeighbors)-1 {
				m.depNeighborCursor++
			}
			return m, nil
		case config.MatchesKey(k, kb.Up):
			if m.depNeighborCursor > 0 {
				m.depNeighborCursor--
			}
			return m, nil
		case k == "enter" || config.MatchesKey(k, kb.Right):
			if m.depNeighborCursor >= 0 && m.depNeighborCursor < len(m.depNeighbors) {
				nb := m.depNeighbors[m.depNeighborCursor]
				if nb.Jumpable {
					m.focusDepMod(nb.Name, true)
				}
			}
			return m, nil
		case k == " ":
			if m.currentMF != nil {
				target := m.depFocusMod
				newState, err := m.mgr.ToggleMod(m.currentMF.ID, target)
				if err != nil {
					m.setStatus(statusErr, err.Error())
				} else {
					m.reloadAll()
					m.setToggleModStatus(target, newState)
				}
			}
			return m, nil
		}
		return m, nil
	}

	// Top-level list mode across all mods / filtered roles.
	switch {
	case config.MatchesKey(k, kb.Left):
		m.focus = focusPacks
	case config.MatchesKey(k, kb.Down):
		if m.depCursor < len(m.filteredDeps)-1 {
			m.depCursor++
		}
	case config.MatchesKey(k, kb.Up):
		if m.depCursor > 0 {
			m.depCursor--
		}
	case config.MatchesKey(k, kb.Filter):
		m.depFiltering = true
		m.depFilter.Focus()
	case k == "s" || k == "f":
		roles := []string{"all", "root", "standalone", "stray", "lib"}
		for i, r := range roles {
			if r == m.depRoleFilter {
				m.depRoleFilter = roles[(i+1)%len(roles)]
				break
			}
		}
		m.depCursor = 0
		m.applyDepFilter()
	case k == "enter" || config.MatchesKey(k, kb.Right):
		if m.depCursor >= 0 && m.depCursor < len(m.filteredDeps) {
			m.depBreadcrumbs = nil
			m.focusDepMod(m.filteredDeps[m.depCursor], false)
		}
	case k == " ":
		if m.currentMF != nil && m.depCursor >= 0 && m.depCursor < len(m.filteredDeps) {
			target := m.filteredDeps[m.depCursor]
			newState, err := m.mgr.ToggleMod(m.currentMF.ID, target)
			if err != nil {
				m.setStatus(statusErr, err.Error())
			} else {
				m.reloadAll()
				m.setToggleModStatus(target, newState)
			}
		}
	case k == "e":
		if m.currentMF != nil && m.depTree != nil {
			cwd, _ := os.Getwd()
			outPath := filepath.Join(cwd, m.currentMF.ID+"-deps.html")
			doc := pack.ExportDepGraphHTML(m.depTree, true)
			if err := os.WriteFile(outPath, []byte(doc), 0o644); err != nil {
				m.setStatus(statusErr, "Export HTML graph failed: "+err.Error())
			} else {
				m.setStatus(statusSuccess, fmt.Sprintf("Exported interactive browser dependency graph -> %s", outPath))
			}
		}
	}
	return m, nil
}

func (m Model) renderDepsTab(width, height int) []string {
	var lines []string
	if m.currentMF == nil || m.depTree == nil {
		lines = append(lines, "", mutedStyle.Render("Select a modpack to explore its dependency graph."))
		return lines
	}

	// Drill-down view for a focused mod.
	if m.depFocusMod != "" {
		trail := append(append([]string(nil), m.depBreadcrumbs...), m.depFocusMod)
		if len(trail) > 4 {
			trail = append([]string{"…"}, trail[len(trail)-3:]...)
		}
		lines = append(lines, clampLine(paneTitleStyle.Render("Explorer: ")+strings.Join(trail, " > "), width))

		mod := m.depTree.Mods[m.depFocusMod]
		role := m.depTree.ModRole(m.depFocusMod)
		lines = append(lines, clampLine(fmt.Sprintf("%s v%s  %s  │  ↑%d required-by  ↓%d deps",
			mod.Name, mod.Version, renderDepRoleBadge(role),
			len(m.depTree.RequiredBy[m.depFocusMod]),
			len(m.depTree.NonBuiltinDeps(m.depFocusMod, false))), width))
		lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))

		listH := max(3, height-6)
		if len(m.depNeighbors) == 0 {
			lines = append(lines, "", badgeEnabledStyle.Render("Standalone mod — no non-builtin dependencies or dependents."))
		} else {
			start := 0
			if m.depNeighborCursor >= listH {
				start = m.depNeighborCursor - listH + 1
			}
			for i := start; i < len(m.depNeighbors) && len(lines) < listH+3; i++ {
				nb := m.depNeighbors[i]
				relStyle := badgePortalStyle
				if strings.HasPrefix(nb.Relation, "↑") {
					relStyle = badgeActivePackStyle
				}
				nbRole := ""
				if nb.Jumpable {
					nbRole = " " + renderDepRoleBadge(m.depTree.ModRole(nb.Name))
				} else {
					nbRole = " " + badgeErrorStyle.Render("[missing]")
				}
				row := fmt.Sprintf("%-11s  %-28s%s", relStyle.Render(nb.Relation), truncate(nb.Name, 28), nbRole)
				if i == m.depNeighborCursor {
					lines = append(lines, selectedLine(row, width))
				} else {
					lines = append(lines, clampLine(row, width))
				}
			}
		}

		for len(lines) < height-2 {
			lines = append(lines, "")
		}
		lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
		lines = append(lines, clampLine(mutedStyle.Render("Enter/l: jump to neighbor  •  Backspace/Esc: back  •  Space: disable mod"), width))
		return lines
	}

	// Top-level filterable explorer across all 400+ mods.
	roleCounts := fmt.Sprintf("All:%d Roots:%d Standalone:%d Stray:%d Libs:%d",
		len(m.depTree.EnabledMods), len(m.depTree.Roots), len(m.depTree.Standalone),
		len(m.depTree.UnusedLibraries), len(m.depTree.SharedLibs))
	filterBar := fmt.Sprintf("Role: [%s]  │  Filter: %s",
		badgeActivePackStyle.Render(strings.ToUpper(m.depRoleFilter)), m.depFilter.View())
	lines = append(lines, clampLine(filterBar, width))
	lines = append(lines, clampLine(mutedStyle.Render(roleCounts), width))

	listH := max(3, height-6)
	if len(m.filteredDeps) == 0 {
		lines = append(lines, "", mutedStyle.Render("No mods match this role/filter. Press 'f' to switch role filter."))
	} else {
		start := 0
		if m.depCursor >= listH {
			start = m.depCursor - listH + 1
		}
		nameW := max(14, width-30)
		for i := start; i < len(m.filteredDeps) && len(lines) < listH+2; i++ {
			name := m.filteredDeps[i]
			role := m.depTree.ModRole(name)
			reqBy := len(m.depTree.RequiredBy[name])
			deps := len(m.depTree.NonBuiltinDeps(name, false))
			row := fmt.Sprintf("%s  ↑%-3d ↓%-3d %s",
				padRightVisual(truncate(name, nameW), nameW), reqBy, deps, renderDepRoleBadge(role))
			if i == m.depCursor {
				lines = append(lines, selectedLine(row, width))
			} else {
				lines = append(lines, clampLine(row, width))
			}
		}
	}

	for len(lines) < height-3 {
		lines = append(lines, "")
	}
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
	if m.depCursor >= 0 && m.depCursor < len(m.filteredDeps) {
		sel := m.filteredDeps[m.depCursor]
		reqBy := m.depTree.RequiredBy[sel]
		deps := m.depTree.NonBuiltinDeps(sel, false)
		depNames := make([]string, 0, len(deps))
		for _, d := range deps {
			depNames = append(depNames, d.Target)
		}
		reqStr := "none (top-level)"
		if len(reqBy) > 0 {
			reqStr = strings.Join(reqBy, ", ")
		}
		depStr := "none"
		if len(depNames) > 0 {
			depStr = strings.Join(depNames, ", ")
		}
		lines = append(lines, clampLine("Required by: "+reqStr, width))
		lines = append(lines, clampLine(mutedStyle.Render("Depends on:  "+depStr), width))
	} else {
		lines = append(lines, clampLine(mutedStyle.Render("Enter: drill into graph  •  f: cycle role  •  /: search  •  e: export HTML graph"), width))
	}
	return lines
}

func (m *Model) setToggleModStatus(modName string, enabled bool) {
	stateStr := "disabled"
	if enabled {
		stateStr = "enabled"
	}
	if m.factorioRunning {
		m.setStatus(statusWarn, fmt.Sprintf("⚠ %s %s, BUT Factorio is running (PID %d) — close Factorio or it may overwrite mod-list.json on exit!",
			modName, stateStr, m.factorioPID))
		return
	}
	if m.currentMF != nil && m.mgr.Config.ActivePack != m.currentMF.ID {
		m.setStatus(statusWarn, fmt.Sprintf("%s %s in %q (NOT active pack %q — press 'a' in Packs pane to activate or 'L' to launch)",
			modName, stateStr, m.currentMF.Name, m.mgr.Config.ActivePack))
		return
	}
	if !enabled && m.depTree != nil {
		if reqBy := m.depTree.RequiredBy[modName]; len(reqBy) > 0 {
			shown := reqBy
			extra := ""
			if len(shown) > 3 {
				extra = fmt.Sprintf(" +%d more", len(shown)-3)
				shown = shown[:3]
			}
			m.setStatus(statusWarn, fmt.Sprintf("Disabled %s — ⚠ required by %s%s", modName, strings.Join(shown, ", "), extra))
			return
		}
	}
	m.setStatus(statusSuccess, fmt.Sprintf("%s is now %s (mod-list.json synced)", modName, stateStr))
}

func renderDepRoleBadge(role string) string {
	switch role {
	case "stray":
		return badgeErrorStyle.Render("[STRAY?]")
	case "standalone":
		return badgeEnabledStyle.Render("[STANDALONE]")
	case "lib":
		return badgePortalStyle.Render("[LIB]")
	case "root":
		return badgeActivePackStyle.Render("[ROOT]")
	default:
		return mutedStyle.Render("[DEP]")
	}
}
