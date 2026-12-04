<script lang="ts">
  import { Search, RefreshCw, Download, Check, Package } from '@lucide/svelte';
  import { api, modThumbnailUrl } from '../lib/api';
  import { fmtNumber } from '../lib/format';
  import { store } from '../lib/store.svelte';
  import type { PortalModSummary } from '../lib/types';

  const categories = [
    { id: '', label: 'All' },
    { id: 'content', label: 'Content' },
    { id: 'tweaks', label: 'Tweaks' },
    { id: 'utilities', label: 'Utilities' },
    { id: 'overhaul', label: 'Overhaul' },
    { id: 'mod-packs', label: 'Mod Packs' },
    { id: 'internal', label: 'Libraries' },
    { id: 'localizations', label: 'Localizations' },
    { id: 'scenarios', label: 'Scenarios' },
    { id: 'no-category', label: 'Uncategorized' },
  ];

  let query = $state('');
  let sortBy = $state('downloads');
  let category = $state('');
  let versionFilter = $state('pack'); // 'pack' | 'all' | '2.1' | '2.0' | '1.1' | '1.0'
  let loading = $state(false);
  let mods = $state<PortalModSummary[]>([]);
  let total = $state(0);
  let broken = $state<Record<string, boolean>>({});

  const packs = $derived(store.overview?.packs || []);
  const targetPack = $derived(packs.find((p) => p.ID === store.selectedPackId) ?? null);
  const packVersion = $derived(targetPack?.FactorioVersion || store.overview?.factorio_version || '2.0');
  const effectiveVersion = $derived(
    versionFilter === 'all' ? '' : versionFilter === 'pack' ? packVersion : versionFilter
  );
  const installedSet = $derived(new Set((store.pack?.mods || []).map((m) => m.name)));
  const showThumbs = $derived(store.overview?.web?.show_thumbnails !== false);

  async function searchPortal() {
    loading = true;
    try {
      const res = await api.portalSearch({
        q: query,
        sort: sortBy,
        category,
        version: effectiveVersion,
      });
      mods = res.mods || [];
      total = res.total || 0;
    } catch (e) {
      store.notify((e as Error).message, 'error');
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    void sortBy;
    void category;
    void effectiveVersion;
    void searchPortal();
  });

  async function syncCatalog() {
    try {
      const ver = effectiveVersion || packVersion;
      await api.portalSync(ver);
      store.notify(`Syncing Factorio ${ver} Mod Portal catalog...`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function installMod(mod: PortalModSummary, ev: Event) {
    ev.stopPropagation();
    if (!store.selectedPackId) {
      store.notify('Create or select a target modpack first.', 'warn');
      return;
    }
    try {
      await api.installMods(store.selectedPackId, [mod.name]);
      store.notify(`Installing ${mod.name} (+deps) into ${targetPack?.Name || store.selectedPackId}...`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function changeTargetPack(id: string) {
    store.selectedPackId = id;
    await store.refreshPack();
  }
</script>

<div class="flex h-full flex-col overflow-hidden bg-[var(--t-bg)]">
  <!-- Compact 2-Row Discover Header -->
  <header class="shrink-0 border-b border-[var(--t-border)] bg-[var(--t-surface)]">
    <div class="flex min-h-10 flex-wrap items-center justify-between gap-2 border-b border-[var(--t-divider)] px-3 py-1.5">
      <div class="flex items-center gap-2">
        <h1 class="text-sm font-semibold tracking-tight text-zinc-50">Discover Mod Portal</h1>
        <span class="font-mono text-[11px] text-zinc-500 tabular-nums">
          {total.toLocaleString()} mods
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <div
          class="inline-flex h-7 items-center gap-1.5 rounded-md border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-xs"
        >
          <Package class="h-3 w-3 text-amber-400" />
          <span class="text-[11px] text-zinc-500">Target:</span>
          {#if packs.length > 0}
            <select
              value={store.selectedPackId || ''}
              onchange={(e) => changeTargetPack((e.currentTarget as HTMLSelectElement).value)}
              class="bg-transparent text-xs font-medium text-zinc-100 focus:outline-none cursor-pointer"
            >
              {#each packs as p}
                <option value={p.ID} class="bg-zinc-900">
                  {p.Name} (v{p.FactorioVersion})
                </option>
              {/each}
            </select>
          {:else}
            <span class="text-zinc-500">None</span>
          {/if}
        </div>

        <button
          onclick={syncCatalog}
          class="inline-flex h-7 items-center gap-1 rounded-md border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-xs font-medium text-zinc-200 hover:bg-[var(--t-hover)] cursor-pointer"
        >
          <RefreshCw class="h-3 w-3" />
          Sync Catalog
        </button>
      </div>
    </div>

    <!-- Search + Sort + Category Strip -->
    <div class="flex flex-wrap items-center gap-2 bg-[var(--t-surface)] px-3 py-1.5">
      <div class="relative min-w-[200px] flex-1 max-w-xs">
        <Search class="pointer-events-none absolute left-2.5 top-2 h-3 w-3 text-zinc-500" />
        <input
          type="search"
          bind:value={query}
          onkeydown={(e) => e.key === 'Enter' && searchPortal()}
          placeholder="Search Mod Portal..."
          class="h-7 w-full rounded-md border border-[var(--t-border)] bg-[var(--t-well)] pl-7 pr-2.5 text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-amber-500/70 focus:outline-none"
        />
      </div>

      <select
        bind:value={versionFilter}
        title="Filter by Factorio game version"
        class="h-7 rounded-md border border-[var(--t-border)] bg-[var(--t-well)] px-2 font-mono text-xs text-zinc-200 focus:border-amber-500/70 focus:outline-none"
      >
        <option value="pack">Pack (v{packVersion})</option>
        <option value="all">All Versions</option>
        <option value="2.1">Factorio 2.1</option>
        <option value="2.0">Factorio 2.0</option>
        <option value="1.1">Factorio 1.1</option>
        <option value="1.0">Factorio 1.0</option>
      </select>

      <select
        bind:value={sortBy}
        class="h-7 rounded-md border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-xs text-zinc-200 focus:border-amber-500/70 focus:outline-none"
      >
        <option value="downloads">Downloads</option>
        <option value="updated">Updated</option>
        <option value="score">Score</option>
        <option value="name">Name (A-Z)</option>
      </select>

      <button
        onclick={searchPortal}
        class="h-7 rounded-md bg-amber-500 px-2.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
      >
        Search
      </button>

      <div class="flex flex-wrap items-center gap-0.5 rounded-md border border-[var(--t-border)] bg-[var(--t-well)] p-0.5">
        {#each categories as c}
          <button
            onclick={() => (category = c.id)}
            class="h-6 rounded px-2 text-[11px] font-medium transition cursor-pointer {category === c.id
              ? 'bg-[var(--t-hover)] text-amber-300'
              : 'text-zinc-400 hover:text-zinc-200'}"
          >
            {c.label}
          </button>
        {/each}
      </div>
    </div>
  </header>

  <!-- Dense Discover Grid -->
  <div class="flex-1 overflow-y-auto p-3">
    {#if loading && mods.length === 0}
      <div class="py-12 text-center text-xs text-zinc-500">Searching local SQLite cache...</div>
    {:else if mods.length === 0}
      <div class="py-12 text-center text-xs text-zinc-500">
        No cached portal mods matched{effectiveVersion ? ` for Factorio ${effectiveVersion}` : ''}. Click
        <strong class="text-zinc-300">Sync Catalog</strong> to fetch{effectiveVersion ? ` Factorio ${effectiveVersion}` : ''} mods into SQLite.
      </div>
    {:else}
      <div class="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
        {#each mods as mod (mod.name)}
          {@const isInst = installedSet.has(mod.name)}
          {@const isSelected = store.inspector?.modName === mod.name}
          {@const thumb = showThumbs ? modThumbnailUrl(mod.name, store.selectedPackId, mod.thumbnail, store.overview?.web) : ''}
          <div
            role="button"
            tabindex="0"
            onclick={() => store.inspectPortal(mod)}
            onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && store.inspectPortal(mod)}
            class="flex gap-2.5 rounded-md border p-2.5 text-left transition cursor-pointer {isSelected
              ? 'border-amber-500/50 bg-[var(--t-hover)]'
              : 'border-[var(--t-border)] bg-[var(--t-surface)] hover:border-[var(--t-border)] hover:bg-[var(--t-elevated)]'}"
          >
            {#if showThumbs}
              {#if thumb && !broken[mod.name]}
                <img
                  src={thumb}
                  alt=""
                  loading="lazy"
                  onerror={() => (broken = { ...broken, [mod.name]: true })}
                  class="h-11 w-11 shrink-0 rounded border border-[var(--t-border)] bg-[var(--t-well)] object-cover"
                />
              {:else}
                <div
                  class="flex h-11 w-11 shrink-0 items-center justify-center rounded border border-[var(--t-border)] bg-[var(--t-elevated)] font-mono text-sm font-bold text-zinc-500"
                >
                  {(mod.title || mod.name)[0]?.toUpperCase()}
                </div>
              {/if}
            {/if}

            <div class="flex min-w-0 flex-1 flex-col">
              <div class="truncate text-xs font-semibold text-zinc-100" title={mod.title || mod.name}>
                {mod.title || mod.name}
              </div>
              <div class="truncate font-mono text-[10px] text-zinc-500">
                {mod.owner || '?'}{#if mod.latest_release?.version} · v{mod.latest_release.version}{/if}
              </div>
              <p class="mt-1 line-clamp-2 flex-1 text-[11px] leading-snug text-zinc-400">
                {mod.summary || 'No summary.'}
              </p>
              <div class="mt-2 flex items-center justify-between gap-2">
                <div class="flex items-center gap-1.5 font-mono text-[10px] text-zinc-500 tabular-nums">
                  <span>⬇ {fmtNumber(mod.downloads_count)}</span>
                  {#if mod.category}
                    <span class="rounded bg-[var(--t-hover)] px-1 text-zinc-400">{mod.category}</span>
                  {/if}
                </div>

                {#if isInst}
                  <span
                    class="inline-flex h-6 items-center gap-1 rounded bg-emerald-500/15 px-2 text-[10px] font-semibold text-emerald-300"
                  >
                    <Check class="h-3 w-3" />
                    Installed
                  </span>
                {:else}
                  <button
                    onclick={(e) => installMod(mod, e)}
                    class="inline-flex h-6 items-center gap-1 rounded bg-amber-500 px-2 text-[10px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                  >
                    <Download class="h-3 w-3" />
                    Install
                  </button>
                {/if}
              </div>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</div>
