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
    Rows3,
    Rows4,
  } from '@lucide/svelte';
  import { api, modThumbnailUrl } from '../lib/api';
  import { store } from '../lib/store.svelte';
  import type { ModView } from '../lib/types';

  type ModFilter = 'all' | 'enabled' | 'disabled' | 'pinned' | 'local' | 'stray';

  const OVERSCAN = 10;

  let compactOverride = $state<boolean | null>(null);
  const compact = $derived(compactOverride ?? !!store.overview?.web?.compact);
  const ROW_HEIGHT = $derived(compact ? 34 : 48);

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

  const counts = $derived.by(() => {
    let enabled = 0;
    let pinned = 0;
    let local = 0;
    let stray = 0;
    for (const m of mods) {
      if (m.enabled) enabled++;
      if (m.pinned) pinned++;
      if (m.source === 'local') local++;
      if (m.role === 'stray') stray++;
    }
    return {
      all: mods.length,
      enabled,
      disabled: mods.length - enabled,
      pinned,
      local,
      stray,
    };
  });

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

  $effect(() => {
    void search;
    void filter;
    void store.selectedPackId;
    if (scrollEl) scrollEl.scrollTop = 0;
    scrollTop = 0;
  });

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
    if (m.source === 'builtin') return 'text-zinc-500';
    if (m.source === 'local') return 'text-purple-300';
    switch (m.role) {
      case 'stray':
        return 'text-red-400';
      case 'root':
        return 'text-amber-300';
      case 'standalone':
        return 'text-emerald-400';
      case 'shared':
        return 'text-sky-400';
      default:
        return 'text-zinc-500';
    }
  }

  function roleLabel(m: ModView): string {
    if (m.source === 'builtin') return 'builtin';
    if (m.source === 'local') return 'local';
    return m.role === 'stray' ? 'stray?' : m.role || 'dep';
  }

  const filterButtons: Array<{ id: ModFilter; label: string }> = [
    { id: 'all', label: 'All' },
    { id: 'enabled', label: 'On' },
    { id: 'disabled', label: 'Off' },
    { id: 'pinned', label: 'Pinned' },
    { id: 'local', label: 'Local' },
    { id: 'stray', label: 'Stray' },
  ];
</script>

<div class="relative flex h-full flex-col overflow-hidden bg-[var(--t-bg)]">
  <!-- Single-Row Compact Toolbar -->
  <div class="flex flex-wrap items-center gap-2 border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3 py-1.5">
    <div class="relative min-w-[180px] flex-1 max-w-xs">
      <Search class="pointer-events-none absolute left-2.5 top-2 h-3 w-3 text-zinc-500" />
      <input
        type="search"
        bind:value={search}
        placeholder="Filter mods..."
        class="h-7 w-full rounded-md border border-[var(--t-border)] bg-[var(--t-well)] pl-7 pr-2.5 text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-amber-500/70 focus:outline-none"
      />
    </div>

    <!-- Segmented Filter Strip -->
    <div class="inline-flex items-center rounded-md border border-[var(--t-border)] bg-[var(--t-well)] p-0.5">
      {#each filterButtons as fb}
        {@const c = counts[fb.id]}
        <button
          onclick={() => (filter = fb.id)}
          class="inline-flex h-6 items-center gap-1 rounded px-2 text-[11px] font-medium transition cursor-pointer {filter === fb.id
            ? 'bg-[var(--t-hover)] text-amber-300'
            : 'text-zinc-400 hover:text-zinc-200'}"
        >
          {fb.label}
          {#if fb.id !== 'all' && c > 0}
            <span class="font-mono text-[10px] opacity-70 tabular-nums">{c}</span>
          {/if}
        </button>
      {/each}
    </div>

    <!-- Right Controls: Quick Install + Density -->
    <div class="ml-auto flex items-center gap-1.5">
      <div class="flex items-center">
        <input
          type="text"
          bind:value={quickInstall}
          onkeydown={(e) => e.key === 'Enter' && handleQuickInstall()}
          placeholder="mod or mod@1.2.3"
          class="h-7 w-36 rounded-l-md border border-r-0 border-[var(--t-border)] bg-[var(--t-well)] px-2 text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-amber-500/70 focus:outline-none"
        />
        <button
          onclick={handleQuickInstall}
          class="inline-flex h-7 items-center gap-1 rounded-r-md bg-amber-500 px-2 text-xs font-semibold text-zinc-950 hover:bg-amber-400 transition cursor-pointer"
          title="Install mod(s) from Mod Portal"
        >
          <Plus class="h-3 w-3" />
          Add
        </button>
      </div>

      <button
        onclick={() => (compactOverride = !compact)}
        class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-[var(--t-border)] bg-[var(--t-elevated)] text-zinc-400 hover:bg-[var(--t-hover)] hover:text-zinc-100 transition cursor-pointer"
        title={`Row density: ${compact ? 'Compact' : 'Cozy'} (click to toggle)`}
      >
        {#if compact}
          <Rows4 class="h-3.5 w-3.5" />
        {:else}
          <Rows3 class="h-3.5 w-3.5" />
        {/if}
      </button>
    </div>
  </div>

  <!-- Table Column Header -->
  <div
    class="flex h-7 shrink-0 items-center gap-2.5 border-b border-[var(--t-border)] bg-[var(--t-bg)] px-3 text-[10px] font-semibold uppercase tracking-wider text-zinc-500 select-none"
  >
    <button
      onclick={toggleSelectAll}
      class="shrink-0 text-zinc-500 hover:text-amber-400 cursor-pointer"
      title={`Select all visible (${filtered.length})`}
    >
      {#if allFilteredSelected}
        <CheckSquare class="h-3.5 w-3.5 text-amber-400" />
      {:else}
        <Square class="h-3.5 w-3.5" />
      {/if}
    </button>
    <div class="min-w-0 flex-1">
      Mod <span class="font-mono font-normal text-zinc-600 tabular-nums">({filtered.length})</span>
    </div>
    <div class="hidden w-16 text-right sm:block">Role</div>
    <div class="hidden w-16 text-right md:block">Deps</div>
    <div class="hidden w-16 text-right sm:block">Version</div>
    <div class="w-9 text-right">On</div>
  </div>

  <!-- Virtualized Flat Table Viewport -->
  <div
    bind:this={scrollEl}
    bind:clientHeight={viewportHeight}
    onscroll={onScroll}
    class="flex-1 overflow-y-auto"
  >
    {#if filtered.length === 0}
      <div class="py-12 text-center text-xs text-zinc-500">
        No mods match the current filter.
      </div>
    {:else}
      <div class="relative w-full" style={`height: ${totalHeight + 64}px;`}>
        <div style={`transform: translateY(${offsetY}px);`}>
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
              style={`height: ${ROW_HEIGHT}px;`}
              class="group flex items-center gap-2.5 border-b border-[var(--t-divider)] px-3 transition-colors cursor-pointer {activeInspector
                ? 'bg-[var(--t-hover)] shadow-[inset_2px_0_0_0_var(--t-accent)]'
                : 'hover:bg-[var(--t-elevated)]'} {!mod.enabled ? 'opacity-50' : ''}"
            >
              <!-- Checkbox -->
              {#if mod.source !== 'builtin'}
                <button
                  onclick={(e) => toggleSelect(mod.name, e)}
                  class="shrink-0 text-zinc-600 hover:text-amber-400 cursor-pointer"
                  title="Select for bulk action"
                >
                  {#if isChecked}
                    <CheckSquare class="h-3.5 w-3.5 text-amber-400" />
                  {:else}
                    <Square class="h-3.5 w-3.5" />
                  {/if}
                </button>
              {:else}
                <span class="w-3.5 shrink-0"></span>
              {/if}

              <!-- Thumbnail -->
              {#if showThumbs}
                {#if iconSrc && !brokenIcons[mod.name]}
                  <img
                    src={iconSrc}
                    alt=""
                    loading="lazy"
                    onerror={() => (brokenIcons = { ...brokenIcons, [mod.name]: true })}
                    class="{compact ? 'h-5 w-5 rounded' : 'h-8 w-8 rounded'} shrink-0 border border-[var(--t-border)] bg-[var(--t-well)] object-cover"
                  />
                {:else}
                  <div
                    class="flex {compact ? 'h-5 w-5 text-[9px]' : 'h-8 w-8 text-[11px]'} shrink-0 items-center justify-center rounded border border-[var(--t-border)] bg-[var(--t-elevated)] font-mono font-semibold text-zinc-500"
                  >
                    {mod.source === 'builtin' ? '⚙' : (mod.title || mod.name)[0]?.toUpperCase()}
                  </div>
                {/if}
              {/if}

              <!-- Name + Summary -->
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-1.5">
                  <span class="truncate text-xs font-medium text-zinc-100">
                    {mod.title || mod.name}
                  </span>
                  {#if compact && mod.title && mod.title !== mod.name}
                    <span class="hidden truncate font-mono text-[10px] text-zinc-600 lg:inline">
                      {mod.name}
                    </span>
                  {/if}
                  {#if mod.pinned}
                    <span
                      class="inline-flex shrink-0 items-center gap-0.5 rounded bg-amber-500/15 px-1 text-[9px] font-semibold text-amber-300"
                    >
                      <Pin class="h-2.5 w-2.5" />
                      PIN
                    </span>
                  {/if}
                  {#if mod.missing_file}
                    <span class="shrink-0 rounded bg-red-500/20 px-1 text-[9px] font-semibold text-red-300">
                      MISSING
                    </span>
                  {/if}
                </div>
                {#if !compact}
                  <div class="flex items-center gap-1.5 text-[11px] text-zinc-500">
                    <span class="shrink-0 font-mono text-[10px] text-zinc-500">{mod.name}</span>
                    {#if mod.summary}
                      <span class="text-zinc-700">·</span>
                      <span class="truncate text-zinc-400">{mod.summary}</span>
                    {:else if mod.author}
                      <span class="text-zinc-700">·</span>
                      <span class="truncate text-zinc-500">by {mod.author}</span>
                    {/if}
                  </div>
                {/if}
              </div>

              <!-- Role -->
              <span class="hidden w-16 shrink-0 text-right font-mono text-[10px] sm:block {roleBadgeClass(mod)}">
                {roleLabel(mod)}
              </span>

              <!-- Deps -->
              <span
                class="hidden w-16 shrink-0 text-right font-mono text-[10px] text-zinc-500 tabular-nums md:block"
                title={`Required by ${mod.required_by_count} / Depends on ${mod.deps_count}`}
              >
                ←{mod.required_by_count} →{mod.deps_count}
              </span>

              <!-- Version -->
              <span class="hidden w-16 shrink-0 text-right font-mono text-[11px] text-zinc-400 tabular-nums sm:block">
                {mod.version || '—'}
              </span>

              <!-- Toggle Switch -->
              <div class="flex w-9 shrink-0 justify-end">
                <button
                  role="switch"
                  aria-checked={mod.enabled}
                  aria-label={`Toggle ${mod.name}`}
                  onclick={(e) => toggleOne(mod, e)}
                  class="relative inline-flex h-4 w-7.5 shrink-0 items-center rounded-full transition cursor-pointer {mod.enabled
                    ? 'bg-emerald-500'
                    : 'bg-zinc-700'}"
                >
                  <span
                    class="inline-block h-3 w-3 transform rounded-full bg-white transition {mod.enabled
                      ? 'translate-x-4'
                      : 'translate-x-0.5'}"
                  ></span>
                </button>
              </div>
            </div>
          {/each}
        </div>
      </div>
    {/if}
  </div>

  <!-- Compact Floating Bulk Action Bar -->
  {#if selectedCount > 0}
    <div
      class="absolute bottom-3 left-1/2 z-20 flex -translate-x-1/2 items-center gap-1.5 rounded-md border border-amber-500/40 bg-[var(--t-elevated)]/95 px-3 py-1.5 text-xs shadow-2xl backdrop-blur"
    >
      <span class="font-mono text-[11px] font-semibold text-amber-300 tabular-nums">{selectedCount} selected</span>
      <span class="h-3.5 w-px bg-[var(--t-border)]"></span>
      <button
        onclick={() => runBulk('enable')}
        class="inline-flex h-6 items-center gap-1 rounded bg-emerald-500/15 px-2 text-[11px] font-medium text-emerald-300 hover:bg-emerald-500/25 cursor-pointer"
      >
        <Power class="h-3 w-3" />
        Enable
      </button>
      <button
        onclick={() => runBulk('disable')}
        class="inline-flex h-6 items-center gap-1 rounded bg-[var(--t-hover)] px-2 text-[11px] font-medium text-zinc-200 hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <PowerOff class="h-3 w-3" />
        Disable
      </button>
      <button
        onclick={() => runBulk('pin')}
        class="inline-flex h-6 items-center gap-1 rounded bg-amber-500/15 px-2 text-[11px] font-medium text-amber-300 hover:bg-amber-500/25 cursor-pointer"
      >
        <Pin class="h-3 w-3" />
        Pin
      </button>
      <button
        onclick={() => runBulk('unpin')}
        class="h-6 rounded bg-[var(--t-hover)] px-2 text-[11px] font-medium text-zinc-300 hover:bg-[var(--t-hover)] cursor-pointer"
      >
        Unpin
      </button>
      <button
        onclick={() => runBulk('remove')}
        class="inline-flex h-6 items-center gap-1 rounded bg-red-500/15 px-2 text-[11px] font-medium text-red-300 hover:bg-red-500/25 cursor-pointer"
      >
        <Trash2 class="h-3 w-3" />
        Remove
      </button>
      <button
        onclick={() => (selected = {})}
        class="ml-0.5 rounded p-1 text-zinc-400 hover:bg-[var(--t-hover)] hover:text-zinc-100 cursor-pointer"
        title="Clear selection"
      >
        <X class="h-3.5 w-3.5" />
      </button>
    </div>
  {/if}
</div>
