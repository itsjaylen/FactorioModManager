<script lang="ts">
  import {
    Search,
    Plus,
    Pin,
    Trash2,
    CheckSquare,
    Square,
    Power,
    PowerOff,
    X,
  } from '@lucide/svelte';
  import { api, modThumbnailUrl } from '../lib/api';
  import { store } from '../lib/store.svelte';
  import type { ModView } from '../lib/types';

  type ModFilter = 'all' | 'enabled' | 'disabled' | 'pinned' | 'local' | 'stray';

  const OVERSCAN = 8;

  let compactOverride = $state<boolean | null>(null);
  const compact = $derived(compactOverride ?? !!store.overview?.web?.compact);
  const ROW_HEIGHT = $derived(compact ? 46 : 66);
  const CARD_HEIGHT = $derived(compact ? 40 : 60);

  let search = $state('');
  let filter = $state<ModFilter>('all');
  let quickInstall = $state('');
  let selected = $state<Record<string, boolean>>({});
  let brokenIcons = $state<Record<string, boolean>>({});

  let scrollEl = $state<HTMLDivElement | null>(null);
  let scrollTop = $state(0);
  let viewportHeight = $state(640);

  const mods = $derived(store.pack?.mods || []);
  const showThumbs = $derived(store.overview?.web?.show_thumbnails !== false);

  const filtered = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return mods.filter((m) => {
      if (filter === 'enabled' && !m.enabled) return false;
      if (filter === 'disabled' && m.enabled) return false;
      if (filter === 'pinned' && !m.pinned) return false;
      if (filter === 'local' && m.source !== 'local') return false;
      if (filter === 'stray' && m.role !== 'stray') return false;
      if (q) {
        const hay = `${m.name} ${m.title || ''} ${m.author || ''} ${m.summary || ''}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  });

  const totalHeight = $derived(filtered.length * ROW_HEIGHT);
  const startIdx = $derived(Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN));
  const endIdx = $derived(
    Math.min(filtered.length, Math.ceil((scrollTop + viewportHeight) / ROW_HEIGHT) + OVERSCAN)
  );
  const visibleMods = $derived(filtered.slice(startIdx, endIdx));
  const offsetY = $derived(startIdx * ROW_HEIGHT);

  const selectedNames = $derived(Object.keys(selected).filter((k) => selected[k]));
  const selectedCount = $derived(selectedNames.length);
  const allFilteredSelected = $derived(
    filtered.length > 0 && filtered.every((m) => m.source === 'builtin' || selected[m.name])
  );

  // Reset scroll when filter/search/pack changes
  $effect(() => {
    void search;
    void filter;
    void store.selectedPackId;
    if (scrollEl) scrollEl.scrollTop = 0;
    scrollTop = 0;
  });

  // Clear selection when pack changes
  $effect(() => {
    void store.selectedPackId;
    selected = {};
    brokenIcons = {};
  });

  function onScroll(e: Event) {
    const el = e.currentTarget as HTMLDivElement;
    scrollTop = el.scrollTop;
    viewportHeight = el.clientHeight || 640;
  }

  function toggleSelect(name: string, ev: Event) {
    ev.stopPropagation();
    selected = { ...selected, [name]: !selected[name] };
  }

  function toggleSelectAll() {
    if (allFilteredSelected) {
      selected = {};
      return;
    }
    const next: Record<string, boolean> = {};
    for (const m of filtered) {
      if (m.source !== 'builtin') next[m.name] = true;
    }
    selected = next;
  }

  async function toggleOne(mod: ModView, ev: Event) {
    ev.stopPropagation();
    if (!store.selectedPackId) return;
    try {
      await api.toggleMod(store.selectedPackId, mod.name, false);
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function runBulk(action: 'enable' | 'disable' | 'pin' | 'unpin' | 'remove') {
    if (!store.selectedPackId || selectedNames.length === 0) return;
    if (
      action === 'remove' &&
      !confirm(`Remove ${selectedNames.length} selected mod(s) from ${store.pack?.manifest.name}?`)
    ) {
      return;
    }
    try {
      const res = await api.bulkMods(store.selectedPackId, action, selectedNames);
      store.notify(`Bulk ${action}: updated ${res.changed?.length ?? 0} mod(s).`, 'success');
      selected = {};
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleQuickInstall() {
    if (!store.selectedPackId) return;
    const list = quickInstall
      .trim()
      .split(/[\s,]+/)
      .filter(Boolean);
    if (list.length === 0) return;
    quickInstall = '';
    try {
      await api.installMods(store.selectedPackId, list);
      store.notify(`Installing ${list.join(', ')}...`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  function roleBadgeClass(m: ModView): string {
    if (m.source === 'builtin') return 'bg-zinc-800 text-zinc-400';
    if (m.source === 'local') return 'bg-purple-500/15 text-purple-300';
    switch (m.role) {
      case 'stray':
        return 'bg-red-500/15 text-red-300';
      case 'root':
        return 'bg-amber-500/15 text-amber-300';
      case 'standalone':
        return 'bg-emerald-500/15 text-emerald-300';
      case 'shared':
        return 'bg-sky-500/15 text-sky-300';
      default:
        return 'bg-zinc-800 text-zinc-400';
    }
  }

  function roleLabel(m: ModView): string {
    if (m.source === 'builtin') return 'builtin';
    if (m.source === 'local') return 'local';
    return m.role === 'stray' ? 'stray lib?' : m.role || 'mod';
  }

  const filterButtons: Array<{ id: ModFilter; label: string }> = [
    { id: 'all', label: 'All' },
    { id: 'enabled', label: 'Enabled' },
    { id: 'disabled', label: 'Disabled' },
    { id: 'pinned', label: 'Pinned' },
    { id: 'local', label: 'Local' },
    { id: 'stray', label: 'Stray?' },
  ];
</script>

<div class="relative flex h-full flex-col overflow-hidden">
  <!-- Toolbar -->
  <div
    class="flex flex-wrap items-center gap-2 border-b border-zinc-800/80 bg-[#12151d] px-5 py-3"
  >
    <div class="relative min-w-[220px] flex-1 max-w-sm">
      <Search class="pointer-events-none absolute left-3 top-2.5 h-3.5 w-3.5 text-zinc-500" />
      <input
        type="search"
        bind:value={search}
        placeholder="Search mods by name, author, summary..."
        class="w-full rounded-lg border border-zinc-800 bg-[#0c0e13] py-1.5 pl-8.5 pr-3 text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-amber-500/70 focus:outline-none"
      />
    </div>

    <div class="flex flex-wrap items-center gap-1">
      {#each filterButtons as fb}
        <button
          onclick={() => (filter = fb.id)}
          class="rounded-full px-2.5 py-1 text-xs font-medium transition cursor-pointer {filter === fb.id
            ? 'bg-amber-500/15 text-amber-300 ring-1 ring-amber-500/40'
            : 'bg-zinc-900 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-200'}"
        >
          {fb.label}
        </button>
      {/each}
    </div>

    <div class="ml-auto flex items-center gap-1.5">
      <input
        type="text"
        bind:value={quickInstall}
        onkeydown={(e) => e.key === 'Enter' && handleQuickInstall()}
        placeholder="Install mod or mod@1.2.3"
        class="w-44 rounded-lg border border-zinc-800 bg-[#0c0e13] px-2.5 py-1.5 text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-amber-500/70 focus:outline-none"
      />
      <button
        onclick={handleQuickInstall}
        class="inline-flex items-center gap-1 rounded-lg bg-amber-500 px-2.5 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 transition cursor-pointer"
      >
        <Plus class="h-3.5 w-3.5" />
        Install
      </button>
    </div>
  </div>

  <!-- Sub-header: Select All + Count -->
  <div
    class="flex items-center justify-between border-b border-zinc-800/60 bg-[#13161e] px-5 py-1.5 text-[11px] text-zinc-400"
  >
    <button
      onclick={toggleSelectAll}
      class="inline-flex items-center gap-1.5 hover:text-zinc-200 cursor-pointer"
    >
      {#if allFilteredSelected}
        <CheckSquare class="h-3.5 w-3.5 text-amber-400" />
      {:else}
        <Square class="h-3.5 w-3.5 text-zinc-500" />
      {/if}
      Select visible ({filtered.length})
    </button>
    <div class="flex items-center gap-3">
      <button
        onclick={() => (compactOverride = !compact)}
        class="rounded-md border border-zinc-800 bg-zinc-900 px-2 py-0.5 text-[10px] font-medium text-zinc-300 hover:border-zinc-700 hover:text-zinc-100 cursor-pointer"
        title="Toggle Compact / Comfortable row density (configure default via web.compact)"
      >
        Density: {compact ? 'Compact' : 'Cozy'}
      </button>
      <span class="hidden sm:inline">Click any mod to inspect description, deps &amp; rollbacks</span>
    </div>
  </div>

  <!-- Virtualized Mod Rows Viewport (instant even for 1000+ mods!) -->
  <div
    bind:this={scrollEl}
    bind:clientHeight={viewportHeight}
    onscroll={onScroll}
    class="flex-1 overflow-y-auto px-4 py-2.5"
  >
    {#if filtered.length === 0}
      <div class="py-16 text-center text-sm text-zinc-500">
        No mods match your current filter.
      </div>
    {:else}
      <div class="relative w-full pb-20" style={`height: ${totalHeight + 80}px;`}>
        <div class="space-y-1.5" style={`transform: translateY(${offsetY}px);`}>
          {#each visibleMods as mod (mod.name)}
            {@const activeInspector = store.inspector?.modName === mod.name}
            {@const isChecked = !!selected[mod.name]}
            {@const iconSrc = showThumbs
              ? modThumbnailUrl(mod.name, store.selectedPackId, mod.thumbnail, store.overview?.web, mod.source === 'builtin')
              : ''}
            <div
              role="button"
              tabindex="0"
              onclick={() => store.inspectInstalled(mod)}
              onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && store.inspectInstalled(mod)}
              style={`height: ${CARD_HEIGHT}px;`}
              class="group flex items-center gap-3 rounded-xl border px-3 transition cursor-pointer {activeInspector
                ? 'border-amber-500/50 bg-[#1c212e]'
                : 'border-zinc-800/70 bg-[#161a23] hover:border-zinc-700 hover:bg-[#1a1f2a]'} {!mod.enabled
                ? 'opacity-55'
                : ''}"
            >
              <!-- Multi-select Checkbox -->
              {#if mod.source !== 'builtin'}
                <button
                  onclick={(e) => toggleSelect(mod.name, e)}
                  class="shrink-0 text-zinc-500 hover:text-amber-400 cursor-pointer"
                  title="Select for bulk action"
                >
                  {#if isChecked}
                    <CheckSquare class="h-4 w-4 text-amber-400" />
                  {:else}
                    <Square class="h-4 w-4" />
                  {/if}
                </button>
              {:else}
                <span class="w-4 shrink-0"></span>
              {/if}

              <!-- Cached Thumbnail -->
              {#if showThumbs}
                {#if iconSrc && !brokenIcons[mod.name]}
                  <img
                    src={iconSrc}
                    alt=""
                    loading="lazy"
                    onerror={() => (brokenIcons = { ...brokenIcons, [mod.name]: true })}
                    class="{compact ? 'h-7 w-7 rounded-md' : 'h-10 w-10 rounded-lg'} shrink-0 border border-zinc-800 bg-zinc-900 object-cover"
                  />
                {:else}
                  <div
                    class="flex {compact ? 'h-7 w-7 rounded-md text-[10px]' : 'h-10 w-10 rounded-lg text-xs'} shrink-0 items-center justify-center border border-zinc-800 bg-zinc-900 font-bold text-zinc-400"
                  >
                    {mod.source === 'builtin' ? '⚙' : (mod.title || mod.name)[0]?.toUpperCase()}
                  </div>
                {/if}
              {/if}

              <!-- Title + 1-line Cached Summary -->
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-2">
                  <span class="truncate {compact ? 'text-xs' : 'text-sm'} font-semibold text-zinc-100">
                    {mod.title || mod.name}
                  </span>
                  {#if compact}
                    <span class="hidden truncate font-mono text-[10px] text-zinc-500 md:inline">{mod.name}</span>
                  {/if}
                  {#if mod.pinned}
                    <span
                      class="inline-flex items-center gap-0.5 rounded bg-amber-500/15 px-1.5 py-0.2 text-[10px] font-semibold text-amber-300"
                    >
                      <Pin class="h-2.5 w-2.5" />
                      PIN
                    </span>
                  {/if}
                  {#if mod.missing_file}
                    <span class="rounded bg-red-500/20 px-1.5 py-0.2 text-[10px] font-semibold text-red-300">
                      MISSING
                    </span>
                  {/if}
                </div>
                {#if !compact}
                  <div class="mt-0.5 flex items-center gap-2 text-xs text-zinc-400">
                    <span class="shrink-0 font-mono text-[11px] text-zinc-500">{mod.name}</span>
                    {#if mod.summary}
                      <span class="text-zinc-600">•</span>
                      <span class="truncate text-zinc-400">{mod.summary}</span>
                    {:else if mod.author}
                      <span class="text-zinc-600">•</span>
                      <span class="truncate text-zinc-500">by {mod.author}</span>
                    {/if}
                  </div>
                {/if}
              </div>

              <!-- Metadata Pills -->
              <div class="hidden shrink-0 items-center gap-2 sm:flex">
                <span class="rounded-full px-2 py-0.5 text-[10px] font-semibold {roleBadgeClass(mod)}">
                  {roleLabel(mod)}
                </span>
                <span
                  class="w-14 text-right font-mono text-[11px] text-zinc-500"
                  title={`Required by ${mod.required_by_count} / Depends on ${mod.deps_count}`}
                >
                  ←{mod.required_by_count} →{mod.deps_count}
                </span>
                <span class="w-16 text-right font-mono text-xs text-zinc-300">
                  {mod.version || '—'}
                </span>
              </div>

              <!-- Modrinth-style Toggle Switch -->
              <button
                role="switch"
                aria-checked={mod.enabled}
                aria-label={`Toggle ${mod.name}`}
                onclick={(e) => toggleOne(mod, e)}
                class="relative inline-flex h-5 w-9 shrink-0 items-center rounded-full transition cursor-pointer {mod.enabled
                  ? 'bg-emerald-500'
                  : 'bg-zinc-700'}"
              >
                <span
                  class="inline-block h-3.5 w-3.5 transform rounded-full bg-white shadow transition {mod.enabled
                    ? 'translate-x-4.5'
                    : 'translate-x-1'}"
                ></span>
              </button>
            </div>
          {/each}
        </div>
      </div>
    {/if}
  </div>

  <!-- Floating Bulk Action Bar -->
  {#if selectedCount > 0}
    <div
      class="absolute bottom-4 left-1/2 z-20 flex -translate-x-1/2 items-center gap-2 rounded-2xl border border-amber-500/40 bg-[#1a1f2b]/95 px-4 py-2.5 text-xs shadow-2xl backdrop-blur"
    >
      <span class="font-semibold text-amber-300">{selectedCount} selected</span>
      <span class="h-4 w-px bg-zinc-700"></span>
      <button
        onclick={() => runBulk('enable')}
        class="inline-flex items-center gap-1 rounded-lg bg-emerald-500/15 px-2.5 py-1 font-medium text-emerald-300 hover:bg-emerald-500/25 cursor-pointer"
      >
        <Power class="h-3.5 w-3.5" />
        Enable
      </button>
      <button
        onclick={() => runBulk('disable')}
        class="inline-flex items-center gap-1 rounded-lg bg-zinc-800 px-2.5 py-1 font-medium text-zinc-200 hover:bg-zinc-700 cursor-pointer"
      >
        <PowerOff class="h-3.5 w-3.5" />
        Disable
      </button>
      <button
        onclick={() => runBulk('pin')}
        class="inline-flex items-center gap-1 rounded-lg bg-amber-500/15 px-2.5 py-1 font-medium text-amber-300 hover:bg-amber-500/25 cursor-pointer"
      >
        <Pin class="h-3.5 w-3.5" />
        Pin
      </button>
      <button
        onclick={() => runBulk('unpin')}
        class="rounded-lg bg-zinc-800 px-2.5 py-1 font-medium text-zinc-300 hover:bg-zinc-700 cursor-pointer"
      >
        Unpin
      </button>
      <button
        onclick={() => runBulk('remove')}
        class="inline-flex items-center gap-1 rounded-lg bg-red-500/15 px-2.5 py-1 font-medium text-red-300 hover:bg-red-500/25 cursor-pointer"
      >
        <Trash2 class="h-3.5 w-3.5" />
        Remove
      </button>
      <button
        onclick={() => (selected = {})}
        class="ml-1 rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer"
        title="Clear selection"
      >
        <X class="h-3.5 w-3.5" />
      </button>
    </div>
  {/if}
</div>
