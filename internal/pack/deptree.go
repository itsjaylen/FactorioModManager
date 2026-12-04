package pack

import (
	"encoding/json"
	"fmt"
	"html"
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

// DepTreeReport contains the dependency graph, root mods, standalone mods,
// shared libraries, reverse dependencies, and suspected stray library orphans.
type DepTreeReport struct {
	PackID          string
	Mods            map[string]ModEntry
	DependsOn       map[string][]DepEdge
	RequiredBy      map[string][]string
	OptionalBy      map[string][]string
	Roots           []string // Enabled non-builtin mods not required by any other enabled mod
	Standalone      []string // Enabled non-builtin mods with 0 non-builtin deps and 0 dependents
	SharedLibs      []string // Enabled non-builtin mods required by >= 2 enabled mods (most-depended-on first)
	UnusedLibraries []string // Enabled library/graphics/asset mods with zero enabled dependents
	EnabledMods     []string // All enabled non-builtin mods sorted alphabetically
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

// BuildDepTree loads/reconciles a pack and constructs its forward & reverse dependency graph.
func (m *Manager) BuildDepTree(packID string) (*DepTreeReport, error) {
	mf, _, err := m.LoadAndReconcile(packID)
	if err != nil {
		return nil, err
	}
	return BuildDepTreeFromManifest(mf), nil
}

// BuildDepTreeFromManifest builds a DepTreeReport directly from an in-memory Manifest (instant for TUI).
func BuildDepTreeFromManifest(mf *Manifest) *DepTreeReport {
	if mf == nil {
		return &DepTreeReport{
			Mods:       map[string]ModEntry{},
			DependsOn:  map[string][]DepEdge{},
			RequiredBy: map[string][]string{},
			OptionalBy: map[string][]string{},
		}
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
		rep.EnabledMods = append(rep.EnabledMods, name)
		reqByCount := len(rep.RequiredBy[name])
		optByCount := len(rep.OptionalBy[name])
		nonBuiltinDeps := rep.NonBuiltinDeps(name, false)

		if reqByCount >= 2 {
			rep.SharedLibs = append(rep.SharedLibs, name)
		}
		if reqByCount == 0 {
			rep.Roots = append(rep.Roots, name)
			if optByCount == 0 && looksLikeLibraryMod(name, mod.Title) {
				rep.UnusedLibraries = append(rep.UnusedLibraries, name)
			} else if optByCount == 0 && len(nonBuiltinDeps) == 0 {
				rep.Standalone = append(rep.Standalone, name)
			}
		}
	}

	sort.Strings(rep.EnabledMods)
	sort.Strings(rep.Roots)
	sort.Strings(rep.Standalone)
	sort.Strings(rep.UnusedLibraries)
	sort.Slice(rep.SharedLibs, func(i, j int) bool {
		ci, cj := len(rep.RequiredBy[rep.SharedLibs[i]]), len(rep.RequiredBy[rep.SharedLibs[j]])
		if ci != cj {
			return ci > cj
		}
		return rep.SharedLibs[i] < rep.SharedLibs[j]
	})
	return rep
}

// NonBuiltinDeps returns dependencies of modName excluding Factorio built-ins (base, space-age, etc.).
func (r *DepTreeReport) NonBuiltinDeps(modName string, includeOptional bool) []DepEdge {
	var out []DepEdge
	for _, e := range r.DependsOn[modName] {
		if !includeOptional && e.Optional {
			continue
		}
		if factorio.IsBuiltinMod(e.Target) {
			continue
		}
		if m, ok := r.Mods[e.Target]; ok && m.Source == SourceBuiltin {
			continue
		}
		out = append(out, e)
	}
	return out
}

// ModRole classifies an enabled non-builtin mod into: "stray", "standalone", "lib", "root", or "dep".
func (r *DepTreeReport) ModRole(modName string) string {
	mod := r.Mods[modName]
	reqBy := len(r.RequiredBy[modName])
	optBy := len(r.OptionalBy[modName])
	if reqBy == 0 && optBy == 0 && looksLikeLibraryMod(modName, mod.Title) {
		return "stray"
	}
	if reqBy == 0 && optBy == 0 && len(r.NonBuiltinDeps(modName, false)) == 0 {
		return "standalone"
	}
	if reqBy >= 2 {
		return "lib"
	}
	if reqBy == 0 {
		return "root"
	}
	return "dep"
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

// ExportDepGraphDOT renders the modpack dependency graph in Graphviz DOT format
// with color-coded roles (root, shared lib, standalone, stray).
func ExportDepGraphDOT(tree *DepTreeReport, includeOptional bool) string {
	var sb strings.Builder
	sb.WriteString("digraph fmm_deps {\n")
	sb.WriteString("  rankdir=LR;\n")
	sb.WriteString("  bgcolor=\"#1a1b26\";\n")
	sb.WriteString("  node [shape=box, style=\"rounded,filled\", fontname=\"Helvetica\", fontsize=10, fontcolor=\"#f8f8f2\"];\n")
	sb.WriteString("  edge [color=\"#7aa2f7\"];\n\n")

	enabledSet := make(map[string]bool, len(tree.EnabledMods))
	for _, name := range tree.EnabledMods {
		enabledSet[name] = true
	}

	for _, name := range tree.EnabledMods {
		mod := tree.Mods[name]
		role := tree.ModRole(name)
		fill := "#414868"
		switch role {
		case "root":
			fill = "#c87a28"
		case "lib":
			fill = "#3d59a1"
		case "standalone":
			fill = "#2e7d5b"
		case "stray":
			fill = "#b83b5e"
		}
		label := fmt.Sprintf("%s\\n%s [%s]", name, mod.Version, role)
		fmt.Fprintf(&sb, "  %q [label=%q, fillcolor=%q];\n", name, label, fill)
	}
	sb.WriteString("\n")
	for _, name := range tree.EnabledMods {
		for _, e := range tree.NonBuiltinDeps(name, includeOptional) {
			if !enabledSet[e.Target] {
				continue
			}
			if e.Optional {
				fmt.Fprintf(&sb, "  %q -> %q [style=dashed, color=\"#565f89\"];\n", name, e.Target)
			} else {
				fmt.Fprintf(&sb, "  %q -> %q;\n", name, e.Target)
			}
		}
	}
	sb.WriteString("}\n")
	return sb.String()
}

// ExportDepGraphHTML builds a self-contained, offline interactive HTML dependency graph
// explorer that handles 400+ mods smoothly in any browser (zero external CDN requests).
func ExportDepGraphHTML(tree *DepTreeReport, includeOptional bool) string {
	type htmlNode struct {
		ID         string   `json:"id"`
		Title      string   `json:"title"`
		Version    string   `json:"version"`
		Role       string   `json:"role"`
		ReqBy      []string `json:"reqBy"`
		OptBy      []string `json:"optBy"`
		Deps       []string `json:"deps"`
		OptDeps    []string `json:"optDeps"`
	}
	type htmlEdge struct {
		From     string `json:"from"`
		To       string `json:"to"`
		Optional bool   `json:"optional,omitempty"`
	}

	enabledSet := make(map[string]bool, len(tree.EnabledMods))
	for _, n := range tree.EnabledMods {
		enabledSet[n] = true
	}

	nodes := make([]htmlNode, 0, len(tree.EnabledMods))
	var edges []htmlEdge
	for _, name := range tree.EnabledMods {
		mod := tree.Mods[name]
		var reqDeps, optDeps []string
		for _, e := range tree.NonBuiltinDeps(name, includeOptional) {
			if !enabledSet[e.Target] {
				continue
			}
			if e.Optional {
				optDeps = append(optDeps, e.Target)
			} else {
				reqDeps = append(reqDeps, e.Target)
			}
			edges = append(edges, htmlEdge{From: name, To: e.Target, Optional: e.Optional})
		}
		title := mod.Title
		if title == "" {
			title = name
		}
		nodes = append(nodes, htmlNode{
			ID:      name,
			Title:   title,
			Version: mod.Version,
			Role:    tree.ModRole(name),
			ReqBy:   tree.RequiredBy[name],
			OptBy:   tree.OptionalBy[name],
			Deps:    reqDeps,
			OptDeps: optDeps,
		})
	}

	payload, _ := json.Marshal(map[string]any{
		"pack":  tree.PackID,
		"nodes": nodes,
		"edges": edges,
	})

	packTitle := html.EscapeString(tree.PackID)
	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>FMM Dependency Explorer — %s</title>
<style>
  * { box-sizing: border-box; }
  body { margin: 0; font-family: system-ui, -apple-system, sans-serif; background: #14161e; color: #e6e8f0; display: flex; height: 100vh; overflow: hidden; }
  aside { width: 340px; background: #1b1e2b; border-right: 1px solid #2c3147; display: flex; flex-direction: column; }
  header { padding: 14px; border-bottom: 1px solid #2c3147; }
  h1 { margin: 0 0 8px 0; font-size: 16px; color: #f5b95b; }
  input { width: 100%%; padding: 8px 10px; border-radius: 6px; border: 1px solid #353b56; background: #11131b; color: #fff; font-size: 13px; }
  .pills { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
  .pill { padding: 4px 8px; border-radius: 999px; font-size: 11px; cursor: pointer; border: 1px solid #353b56; background: #14161e; color: #c7cde4; }
  .pill.active { background: #e59838; color: #14161e; border-color: #e59838; font-weight: 600; }
  #list { flex: 1; overflow-y: auto; padding: 6px; }
  .item { padding: 7px 9px; border-radius: 6px; cursor: pointer; display: flex; justify-content: space-between; align-items: center; font-size: 12px; gap: 6px; }
  .item:hover { background: #24283b; }
  .item.sel { background: #2f3550; outline: 1px solid #e59838; }
  .badge { padding: 2px 6px; border-radius: 4px; font-size: 10px; font-weight: 700; text-transform: uppercase; }
  .b-root { background: #c87a28; color: #fff; }
  .b-lib { background: #3d59a1; color: #fff; }
  .b-standalone { background: #2e7d5b; color: #fff; }
  .b-stray { background: #b83b5e; color: #fff; }
  .b-dep { background: #414868; color: #d5daf0; }
  main { flex: 1; position: relative; display: flex; flex-direction: column; }
  canvas { flex: 1; width: 100%%; height: 100%%; display: block; cursor: grab; }
  #detail { position: absolute; right: 16px; top: 16px; width: 320px; max-height: calc(100vh - 32px); overflow-y: auto; background: rgba(27,30,43,0.95); border: 1px solid #353b56; border-radius: 10px; padding: 14px; font-size: 12px; }
  #detail h2 { margin: 0 0 6px 0; font-size: 15px; color: #f5b95b; }
  .chip { display: inline-block; margin: 2px 4px 2px 0; padding: 2px 7px; border-radius: 5px; background: #24283b; cursor: pointer; border: 1px solid #353b56; }
  .chip:hover { border-color: #e59838; }
  .muted { color: #8c93b2; }
</style>
</head>
<body>
<aside>
  <header>
    <h1>FMM Deps — %s</h1>
    <input id="q" placeholder="Filter mods (400+ supported)..." />
    <div class="pills" id="pills"></div>
  </header>
  <div id="list"></div>
</aside>
<main>
  <canvas id="c"></canvas>
  <div id="detail"><h2>Select a mod</h2><p class="muted">Click any mod on the left or on the graph to highlight its upstream & downstream dependencies. Scroll to zoom, drag background to pan.</p></div>
</main>
<script>
const DATA = %s;
const COLORS = { root: '#e59838', lib: '#5b82e5', standalone: '#3fb682', stray: '#e0527b', dep: '#7b84a8' };
const byId = new Map(DATA.nodes.map(n => [n.id, n]));
let filterRole = 'all', query = '', selected = null;
let panX = 0, panY = 0, zoom = 1;

// Deterministic layered layout by role & degree (instant even for 400+ mods).
const groups = { root: [], dep: [], lib: [], standalone: [], stray: [] };
DATA.nodes.forEach(n => (groups[n.role] || groups.dep).push(n));
const order = ['root', 'dep', 'lib', 'standalone', 'stray'];
order.forEach((role, col) => {
  const arr = groups[role];
  const cols = Math.max(1, Math.ceil(Math.sqrt(arr.length / 2.2)));
  arr.forEach((n, idx) => {
    const r = Math.floor(idx / cols), c = idx %% cols;
    n.x = col * 360 + c * 70 + ((r %% 2) * 28);
    n.y = r * 44;
  });
});

const roleCounts = { all: DATA.nodes.length, root: groups.root.length, standalone: groups.standalone.length, stray: groups.stray.length, lib: groups.lib.length };
const pillsEl = document.getElementById('pills');
[['all','All'],['root','Roots'],['standalone','Standalone'],['stray','Stray?'],['lib','Shared Libs']].forEach(([k, lbl]) => {
  const b = document.createElement('button');
  b.className = 'pill' + (k === 'all' ? ' active' : '');
  b.textContent = lbl + ' (' + roleCounts[k] + ')';
  b.onclick = () => {
    filterRole = k;
    document.querySelectorAll('.pill').forEach(p => p.classList.remove('active'));
    b.classList.add('active');
    renderList(); draw();
  };
  pillsEl.appendChild(b);
});

const qEl = document.getElementById('q');
qEl.oninput = () => { query = qEl.value.trim().toLowerCase(); renderList(); draw(); };

function visibleNodes() {
  return DATA.nodes.filter(n => (filterRole === 'all' || n.role === filterRole) && (!query || n.id.toLowerCase().includes(query) || n.title.toLowerCase().includes(query)));
}

function selectMod(id) {
  selected = byId.get(id) || null;
  renderList(); renderDetail();
  if (selected) {
    const canvas = document.getElementById('c');
    panX = canvas.width / 2 - selected.x * zoom;
    panY = canvas.height / 2 - selected.y * zoom;
  }
  draw();
}

function renderList() {
  const el = document.getElementById('list');
  el.innerHTML = '';
  visibleNodes().forEach(n => {
    const d = document.createElement('div');
    d.className = 'item' + (selected && selected.id === n.id ? ' sel' : '');
    const up = (n.reqBy || []).length, dn = (n.deps || []).length;
    d.innerHTML = '<span>' + n.id + ' <span class="muted">↑' + up + ' ↓' + dn + '</span></span><span class="badge b-' + n.role + '">' + n.role + '</span>';
    d.onclick = () => selectMod(n.id);
    el.appendChild(d);
  });
}

function chips(arr) {
  if (!arr || !arr.length) return '<span class="muted">none</span>';
  return arr.map(id => '<span class="chip" onclick="selectMod(\'' + id.replace(/'/g, "\\'") + '\')">' + id + '</span>').join('');
}

function renderDetail() {
  const el = document.getElementById('detail');
  if (!selected) return;
  el.innerHTML =
    '<h2>' + selected.title + '</h2>' +
    '<div class="muted">' + selected.id + ' v' + selected.version + ' <span class="badge b-' + selected.role + '">' + selected.role + '</span></div>' +
    '<p><b>Required by (' + (selected.reqBy || []).length + '):</b><br>' + chips(selected.reqBy) + '</p>' +
    '<p><b>Depends on (' + (selected.deps || []).length + '):</b><br>' + chips(selected.deps) + '</p>' +
    ((selected.optBy && selected.optBy.length) ? '<p><b>Optional for:</b><br>' + chips(selected.optBy) + '</p>' : '') +
    ((selected.optDeps && selected.optDeps.length) ? '<p><b>Optional deps:</b><br>' + chips(selected.optDeps) + '</p>' : '');
}

const canvas = document.getElementById('c'), ctx = canvas.getContext('2d');
function resize() { canvas.width = canvas.clientWidth; canvas.height = canvas.clientHeight; draw(); }
window.addEventListener('resize', resize);
let dragging = false, lx = 0, ly = 0;
canvas.onmousedown = e => { dragging = true; lx = e.clientX; ly = e.clientY; };
window.onmouseup = () => dragging = false;
window.onmousemove = e => {
  if (!dragging) return;
  panX += e.clientX - lx; panY += e.clientY - ly;
  lx = e.clientX; ly = e.clientY; draw();
};
canvas.onwheel = e => {
  e.preventDefault();
  const factor = e.deltaY < 0 ? 1.12 : 0.89;
  zoom = Math.max(0.15, Math.min(3, zoom * factor));
  draw();
};
canvas.onclick = e => {
  const rect = canvas.getBoundingClientRect();
  const wx = (e.clientX - rect.left - panX) / zoom, wy = (e.clientY - rect.top - panY) / zoom;
  let best = null, bestD = 22 / zoom;
  for (const n of visibleNodes()) {
    const d = Math.hypot(n.x - wx, n.y - wy);
    if (d < bestD) { best = n; bestD = d; }
  }
  if (best) selectMod(best.id);
};

function draw() {
  ctx.clearRect(0, 0, canvas.width, canvas.height);
  ctx.save(); ctx.translate(panX, panY); ctx.scale(zoom, zoom);
  const vis = new Set(visibleNodes().map(n => n.id));
  const hi = new Set();
  if (selected) {
    hi.add(selected.id);
    (selected.reqBy || []).forEach(id => hi.add(id));
    (selected.deps || []).forEach(id => hi.add(id));
  }
  for (const e of DATA.edges) {
    const a = byId.get(e.from), b = byId.get(e.to);
    if (!a || !b) continue;
    const active = selected && (e.from === selected.id || e.to === selected.id);
    if (!active && (!vis.has(e.from) || !vis.has(e.to))) continue;
    ctx.beginPath(); ctx.moveTo(a.x, a.y); ctx.lineTo(b.x, b.y);
    ctx.strokeStyle = active ? (e.from === selected.id ? '#f5b95b' : '#5b82e5') : 'rgba(130,145,190,0.16)';
    ctx.lineWidth = active ? 2 : 1;
    ctx.stroke();
  }
  for (const n of DATA.nodes) {
    const show = vis.has(n.id) || hi.has(n.id);
    if (!show) continue;
    const isSel = selected && selected.id === n.id;
    const isHi = hi.has(n.id);
    ctx.beginPath();
    ctx.arc(n.x, n.y, isSel ? 9 : (isHi ? 7 : 5), 0, Math.PI * 2);
    ctx.fillStyle = COLORS[n.role] || COLORS.dep;
    ctx.globalAlpha = selected && !isHi ? 0.25 : 1;
    ctx.fill();
    if (isSel) { ctx.strokeStyle = '#fff'; ctx.lineWidth = 2; ctx.stroke(); }
    if (zoom > 0.65 || isHi) {
      ctx.fillStyle = '#e6e8f0'; ctx.font = (isSel ? 'bold 12px' : '10px') + ' sans-serif';
      ctx.fillText(n.id, n.x + 10, n.y + 4);
    }
    ctx.globalAlpha = 1;
  }
  ctx.restore();
}
panX = 60; panY = 50;
renderList(); resize();
</script>
</body>
</html>
`, packTitle, packTitle, string(payload))
}
