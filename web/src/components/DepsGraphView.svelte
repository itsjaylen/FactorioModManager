<script lang="ts">
  import { Search, RotateCcw, Trash2 } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';
  import type { DepGraphEdge, DepGraphNode } from '../lib/types';

  interface SimNode extends DepGraphNode {
    x: number;
    y: number;
    r: number;
  }

  let canvasEl = $state<HTMLCanvasElement | null>(null);
  let search = $state('');
  let roleFilter = $state<'all' | 'root' | 'standalone' | 'stray' | 'shared'>('all');
  let selectedId = $state<string | null>(null);
  let loading = $state(false);

  let nodes: SimNode[] = [];
  let byId: Record<string, SimNode> = {};
  let edges: DepGraphEdge[] = [];

  let tx = 350;
  let ty = 260;
  let scale = 0.75;
  let dragging = false;
  let moved = false;
  let lx = 0;
  let ly = 0;

  const selectedNode = $derived(selectedId ? byId[selectedId] ?? null : null);
  const strayCount = $derived(store.pack?.stray_libs?.length ?? 0);

  function nodeColor(role: string): string {
    switch (role) {
      case 'root':
        return '#f08c2b';
      case 'shared':
        return '#38bdf8';
      case 'standalone':
        return '#34d399';
      case 'stray':
        return '#f87171';
      default:
        return '#94a3b8';
    }
  }

  function layout(rawNodes: DepGraphNode[], rawEdges: DepGraphEdge[]) {
    const sim: SimNode[] = rawNodes.map((n) => ({
      ...n,
      x: 0,
      y: 0,
      r: Math.min(18, 6 + Math.sqrt(n.reqBy?.length ?? 0) * 2.6),
    }));
    const map: Record<string, SimNode> = {};
    const groups: Record<string, SimNode[]> = {
      shared: [],
      dep: [],
      root: [],
      standalone: [],
      stray: [],
    };
    for (const n of sim) {
      map[n.id] = n;
      (groups[n.role] || groups.dep).push(n);
    }

    const rings = [
      { list: groups.shared, radius: 130 },
      { list: groups.dep, radius: 260 },
      { list: groups.root, radius: 410 },
      { list: groups.standalone, radius: 560 },
      { list: groups.stray, radius: 660 },
    ];
    rings.forEach((ring, ri) => {
      const arr = ring.list;
      if (!arr.length) return;
      const perRing = Math.max(12, Math.floor((2 * Math.PI * ring.radius) / 28));
      arr.forEach((node, idx) => {
        const subRing = Math.floor(idx / perRing);
        const pos = idx % perRing;
        const count = Math.min(perRing, arr.length - subRing * perRing);
        const rad = ring.radius + subRing * 42;
        const angle = (pos / Math.max(1, count)) * Math.PI * 2 + ri * 0.4;
        node.x = Math.cos(angle) * rad;
        node.y = Math.sin(angle) * rad;
      });
    });

    nodes = sim;
    byId = map;
    edges = rawEdges;
    resetView();
  }

  function resetView() {
    if (!canvasEl) return;
    const rect = canvasEl.getBoundingClientRect();
    tx = (rect.width || 700) / 2;
    ty = (rect.height || 500) / 2;
    scale = nodes.length > 150 ? 0.55 : 0.85;
    draw();
  }

  function focusNode(id: string) {
    const n = byId[id];
    if (!n || !canvasEl) return;
    selectedId = id;
    const rect = canvasEl.getBoundingClientRect();
    scale = Math.max(scale, 1.05);
    tx = rect.width / 2 - n.x * scale;
    ty = rect.height / 2 - n.y * scale;
    draw();
  }

  function draw() {
    if (!canvasEl) return;
    const dpr = window.devicePixelRatio || 1;
    const w = canvasEl.clientWidth || 700;
    const h = canvasEl.clientHeight || 500;
    if (canvasEl.width !== Math.floor(w * dpr) || canvasEl.height !== Math.floor(h * dpr)) {
      canvasEl.width = Math.floor(w * dpr);
      canvasEl.height = Math.floor(h * dpr);
    }
    const ctx = canvasEl.getContext('2d');
    if (!ctx) return;

    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);

    ctx.save();
    ctx.translate(tx, ty);
    ctx.scale(scale, scale);

    const hi = new Set<string>();
    if (selectedId && byId[selectedId]) {
      const sn = byId[selectedId];
      hi.add(selectedId);
      for (const x of sn.deps || []) hi.add(x);
      for (const x of sn.optDeps || []) hi.add(x);
      for (const x of sn.reqBy || []) hi.add(x);
      for (const x of sn.optBy || []) hi.add(x);
    }

    const visible = new Set<string>();
    for (const n of nodes) {
      if (roleFilter === 'all' || n.role === roleFilter || hi.has(n.id)) {
        visible.add(n.id);
      }
    }

    for (const e of edges) {
      if (!visible.has(e.from) || !visible.has(e.to)) continue;
      const a = byId[e.from];
      const b = byId[e.to];
      if (!a || !b) continue;
      const isHi = selectedId !== null && (e.from === selectedId || e.to === selectedId);
      if (selectedId && !isHi && edges.length > 400) continue;
      ctx.beginPath();
      ctx.moveTo(a.x, a.y);
      ctx.lineTo(b.x, b.y);
      ctx.strokeStyle = isHi
        ? e.from === selectedId
          ? '#f08c2b'
          : '#38bdf8'
        : e.optional
          ? 'rgba(148,163,184,0.09)'
          : 'rgba(148,163,184,0.18)';
      ctx.lineWidth = (isHi ? 1.8 : 0.8) / scale;
      ctx.stroke();
    }

    const q = search.trim().toLowerCase();
    const showLabels = scale >= 0.9 || nodes.length <= 60;
    for (const n of nodes) {
      if (!visible.has(n.id)) continue;
      const isSel = n.id === selectedId;
      const isHi = hi.has(n.id);
      const isMatch = q.length > 0 && (n.id.toLowerCase().includes(q) || n.title.toLowerCase().includes(q));
      ctx.globalAlpha = selectedId && !isHi ? 0.2 : 1;

      ctx.beginPath();
      ctx.arc(n.x, n.y, n.r, 0, Math.PI * 2);
      ctx.fillStyle = nodeColor(n.role);
      ctx.fill();
      if (isSel || isMatch) {
        ctx.lineWidth = 2.4 / scale;
        ctx.strokeStyle = '#ffffff';
        ctx.stroke();
      }
      if (showLabels || isSel || isHi || isMatch || n.r >= 12) {
        ctx.font = `${Math.max(9, 11 / Math.sqrt(scale))}px Inter, system-ui, sans-serif`;
        ctx.fillStyle = isSel ? '#ffffff' : '#cbd5e1';
        ctx.fillText(n.id, n.x + n.r + 3, n.y + 3);
      }
    }
    ctx.globalAlpha = 1;
    ctx.restore();
  }

  async function loadGraph() {
    if (!store.selectedPackId) return;
    loading = true;
    try {
      const res = await api.depGraph(store.selectedPackId);
      layout(res.nodes || [], res.edges || []);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    void store.selectedPackId;
    void store.pack;
    selectedId = null;
    void loadGraph();
  });

  $effect(() => {
    void roleFilter;
    void selectedId;
    draw();
  });

  function onSearchInput() {
    const q = search.trim().toLowerCase();
    if (q) {
      const hit = nodes.find((n) => n.id.toLowerCase().includes(q) || n.title.toLowerCase().includes(q));
      if (hit) focusNode(hit.id);
    }
    draw();
  }

  function onMouseDown(e: MouseEvent) {
    dragging = true;
    moved = false;
    lx = e.clientX;
    ly = e.clientY;
  }

  function onWindowMouseMove(e: MouseEvent) {
    if (!dragging) return;
    const dx = e.clientX - lx;
    const dy = e.clientY - ly;
    if (Math.abs(dx) + Math.abs(dy) > 3) moved = true;
    tx += dx;
    ty += dy;
    lx = e.clientX;
    ly = e.clientY;
    draw();
  }

  function onWindowMouseUp() {
    dragging = false;
  }

  function onWheel(e: WheelEvent) {
    e.preventDefault();
    if (!canvasEl) return;
    const rect = canvasEl.getBoundingClientRect();
    const mx = e.clientX - rect.left;
    const my = e.clientY - rect.top;
    const factor = e.deltaY < 0 ? 1.15 : 0.87;
    const ns = Math.min(4, Math.max(0.18, scale * factor));
    tx = mx - (mx - tx) * (ns / scale);
    ty = my - (my - ty) * (ns / scale);
    scale = ns;
    draw();
  }

  function onCanvasClick(e: MouseEvent) {
    if (moved || !canvasEl) return;
    const rect = canvasEl.getBoundingClientRect();
    const wx = (e.clientX - rect.left - tx) / scale;
    const wy = (e.clientY - rect.top - ty) / scale;
    let best: SimNode | null = null;
    let bestD = Infinity;
    for (const n of nodes) {
      const d = Math.hypot(n.x - wx, n.y - wy);
      if (d <= Math.max(12 / scale, n.r + 3) && d < bestD) {
        best = n;
        bestD = d;
      }
    }
    selectedId = best ? best.id : null;
    draw();
  }

  async function pruneOrphans() {
    if (!store.selectedPackId) return;
    try {
      const res = await api.pruneOrphans(store.selectedPackId, false);
      const cnt = res.orphans?.length ?? 0;
      store.notify(cnt ? `Disabled ${cnt} stray library mod(s).` : 'No stray libraries found.', 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function disableNode(id: string, cascade: boolean) {
    if (!store.selectedPackId) return;
    try {
      await api.toggleMod(store.selectedPackId, id, cascade);
      store.notify(`Disabled ${id}${cascade ? ' (+dependents)' : ''}.`, 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

<svelte:window onmousemove={onWindowMouseMove} onmouseup={onWindowMouseUp} onresize={draw} />

<div class="grid h-full grid-cols-[1fr_320px] overflow-hidden">
  <div class="relative h-full bg-[#0b0d12]">
    <canvas
      bind:this={canvasEl}
      onmousedown={onMouseDown}
      onwheel={onWheel}
      onclick={onCanvasClick}
      class="block h-full w-full cursor-grab active:cursor-grabbing"
    ></canvas>

    <!-- Floating Controls -->
    <div class="pointer-events-none absolute inset-x-3 top-3 flex flex-wrap items-center gap-2">
      <div class="pointer-events-auto relative w-48">
        <Search class="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-zinc-500" />
        <input
          type="search"
          bind:value={search}
          oninput={onSearchInput}
          placeholder="Jump to mod..."
          class="w-full rounded-lg border border-zinc-800 bg-[#12151d]/95 py-1.5 pl-8 pr-2.5 text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-amber-500/70 focus:outline-none"
        />
      </div>

      <div class="pointer-events-auto flex flex-wrap gap-1">
        {#each ['all', 'root', 'standalone', 'stray', 'shared'] as rf}
          <button
            onclick={() => (roleFilter = rf as typeof roleFilter)}
            class="rounded-full px-2.5 py-1 text-xs font-medium backdrop-blur transition cursor-pointer {roleFilter === rf
              ? 'bg-amber-500/20 text-amber-300 ring-1 ring-amber-500/50'
              : 'bg-[#12151d]/90 text-zinc-400 ring-1 ring-zinc-800 hover:text-zinc-200'}"
          >
            {rf === 'all' ? 'All' : rf === 'root' ? 'Roots' : rf === 'standalone' ? 'Standalone' : rf === 'stray' ? 'Stray?' : 'Shared Libs'}
          </button>
        {/each}
      </div>

      <button
        onclick={resetView}
        class="pointer-events-auto inline-flex items-center gap-1 rounded-lg border border-zinc-800 bg-[#12151d]/95 px-2.5 py-1.5 text-xs text-zinc-300 hover:bg-zinc-800 cursor-pointer"
      >
        <RotateCcw class="h-3.5 w-3.5" />
        Reset
      </button>

      {#if strayCount > 0}
        <button
          onclick={pruneOrphans}
          class="pointer-events-auto inline-flex items-center gap-1 rounded-lg border border-red-500/40 bg-red-500/15 px-2.5 py-1.5 text-xs font-semibold text-red-300 hover:bg-red-500/25 cursor-pointer"
        >
          <Trash2 class="h-3.5 w-3.5" />
          Disable {strayCount} Stray Lib(s)
        </button>
      {/if}
    </div>

    {#if loading}
      <div class="absolute inset-0 flex items-center justify-center bg-black/30 text-xs text-zinc-300">
        Building dependency graph...
      </div>
    {/if}

    <!-- Legend -->
    <div
      class="absolute bottom-3 left-3 flex flex-wrap items-center gap-3 rounded-lg border border-zinc-800 bg-[#12151d]/90 px-3 py-1.5 text-[11px] text-zinc-400 backdrop-blur"
    >
      <span class="inline-flex items-center gap-1.5"><span class="h-2.5 w-2.5 rounded-full bg-[#f08c2b]"></span>Root</span>
      <span class="inline-flex items-center gap-1.5"><span class="h-2.5 w-2.5 rounded-full bg-[#38bdf8]"></span>Shared Lib</span>
      <span class="inline-flex items-center gap-1.5"><span class="h-2.5 w-2.5 rounded-full bg-[#34d399]"></span>Standalone</span>
      <span class="inline-flex items-center gap-1.5"><span class="h-2.5 w-2.5 rounded-full bg-[#f87171]"></span>Stray Lib?</span>
      <span class="inline-flex items-center gap-1.5"><span class="h-2.5 w-2.5 rounded-full bg-[#94a3b8]"></span>Dependency</span>
      <span class="text-zinc-500">Scroll: Zoom • Drag: Pan • Click: Inspect</span>
    </div>
  </div>

  <!-- Graph Side Inspector -->
  <aside class="flex h-full flex-col overflow-y-auto border-l border-zinc-800/80 bg-[#14171f] p-4">
    {#if !selectedNode}
      <div class="my-auto text-center text-xs text-zinc-500">
        Click any node in the dependency graph to inspect its parents, dependencies, and actions.
      </div>
    {:else}
      <div class="space-y-4 text-xs">
        <div>
          <h3 class="text-sm font-bold text-zinc-100">{selectedNode.title}</h3>
          <div class="font-mono text-[11px] text-zinc-400">
            {selectedNode.id} v{selectedNode.version}
          </div>
          <div class="mt-2 flex flex-wrap gap-1.5">
            <span class="rounded-full bg-amber-500/15 px-2 py-0.5 text-[10px] font-semibold text-amber-300">
              {selectedNode.role}
            </span>
            {#if selectedNode.pinned}
              <span class="rounded-full bg-yellow-500/15 px-2 py-0.5 text-[10px] font-semibold text-yellow-300">
                PINNED
              </span>
            {/if}
          </div>
        </div>

        <div class="flex flex-wrap gap-1.5">
          <button
            onclick={() => disableNode(selectedNode.id, false)}
            class="rounded-lg border border-zinc-700 bg-zinc-800 px-2.5 py-1 font-medium text-zinc-200 hover:bg-zinc-700 cursor-pointer"
          >
            Disable
          </button>
          {#if (selectedNode.reqBy?.length ?? 0) > 0}
            <button
              onclick={() => disableNode(selectedNode.id, true)}
              class="rounded-lg border border-red-500/40 bg-red-500/15 px-2.5 py-1 font-medium text-red-300 hover:bg-red-500/25 cursor-pointer"
            >
              Cascade Disable
            </button>
          {/if}
        </div>

        <div>
          <div class="mb-1.5 font-semibold text-sky-300">
            Required By ({selectedNode.reqBy?.length ?? 0})
          </div>
          <div class="flex flex-wrap gap-1">
            {#if selectedNode.reqBy?.length}
              {#each selectedNode.reqBy as dep}
                <button
                  onclick={() => focusNode(dep)}
                  class="rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-zinc-300 hover:border-amber-500/50 hover:text-amber-300 cursor-pointer"
                >
                  {dep}
                </button>
              {/each}
            {:else}
              <span class="text-zinc-500">None</span>
            {/if}
          </div>
        </div>

        <div>
          <div class="mb-1.5 font-semibold text-amber-300">
            Depends On ({selectedNode.deps?.length ?? 0})
          </div>
          <div class="flex flex-wrap gap-1">
            {#if selectedNode.deps?.length}
              {#each selectedNode.deps as dep}
                <button
                  onclick={() => focusNode(dep)}
                  class="rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-zinc-300 hover:border-amber-500/50 hover:text-amber-300 cursor-pointer"
                >
                  {dep}
                </button>
              {/each}
            {:else}
              <span class="text-zinc-500">None</span>
            {/if}
          </div>
        </div>

        {#if selectedNode.optDeps?.length}
          <div>
            <div class="mb-1.5 font-semibold text-zinc-400">
              Optional Deps ({selectedNode.optDeps.length})
            </div>
            <div class="flex flex-wrap gap-1">
              {#each selectedNode.optDeps as dep}
                <button
                  onclick={() => focusNode(dep)}
                  class="rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-zinc-400 hover:border-amber-500/50 cursor-pointer"
                >
                  ? {dep}
                </button>
              {/each}
            </div>
          </div>
        {/if}
      </div>
    {/if}
  </aside>
</div>
