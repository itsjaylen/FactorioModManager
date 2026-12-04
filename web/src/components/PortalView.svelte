<script lang="ts">
  import { Search, RefreshCw, Download, Check, Package } from '@lucide/svelte';
  import { api, modThumbnailUrl } from '../lib/api';
  import { fmtNumber } from '../lib/format';
  import { store } from '../lib/store.svelte';
  import type { PortalModSummary } from '../lib/types';

  const categories = [
    { id: '', label: 'All' },
    { id: 'content', label: 'Content' },
    { id: 'overhaul', label: 'Overhaul' },
    { id: 'tweaks', label: 'Tweaks' },
    { id: 'utilities', label: 'Utilities' },
    { id: 'logistics', label: 'Logistics' },
    { id: 'trains', label: 'Trains' },
    { id: 'combat', label: 'Combat' },
    { id: 'graphics', label: 'Graphics' },
    { id: 'general', label: 'General' },
  ];

  let query = $state('');
  let sortBy = $state('downloads');
  let category = $state('');
  let loading = $state(false);
  let mods = $state<PortalModSummary[]>([]);
  let total = $state(0);
  let broken = $state<Record<string, boolean>>({});

  const packs = $derived(store.overview?.packs || []);
  const targetPack = $derived(packs.find((p) => p.ID === store.selectedPackId) ?? null);
  const installedSet = $derived(new Set((store.pack?.mods || []).map((m) => m.name)));
  const showThumbs = $derived(store.overview?.web?.show_thumbnails !== false);

  async function searchPortal() {
    loading = true;
    try {
      const res = await api.portalSearch({
        q: query,
        sort: sortBy,
        category,
        version: targetPack?.FactorioVersion || store.overview?.factorio_version || '',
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
    void targetPack?.FactorioVersion;
    void searchPortal();
  });

  async function syncCatalog() {
    try {
      const ver = targetPack?.FactorioVersion || store.overview?.factorio_version || '';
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

<div class="flex h-full flex-col overflow-hidden">
  <!-- Discover Header -->
  <header class="shrink-0 border-b border-zinc-800/80 bg-[#151821] px-5 py-4">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-lg font-bold tracking-tight text-zinc-50">Discover Factorio Mods</h1>
        <p class="text-xs text-zinc-400">
          Instant offline search across your local SQLite Mod Portal cache ({total.toLocaleString()} matches)
        </p>
      </div>

      <!-- Target Pack Selector Pill -->
      <div class="flex flex-wrap items-center gap-2">
        <div
          class="inline-flex items-center gap-2 rounded-xl border border-zinc-700/80 bg-[#10131a] px-3 py-1.5 text-xs"
        >
          <Package class="h-3.5 w-3.5 text-amber-400" />
          <span class="text-zinc-400">Installing to:</span>
          {#if packs.length > 0}
            <select
              value={store.selectedPackId || ''}
              onchange={(e) => changeTargetPack((e.currentTarget as HTMLSelectElement).value)}
              class="bg-transparent font-semibold text-zinc-100 focus:outline-none cursor-pointer"
            >
              {#each packs as p}
                <option value={p.ID} class="bg-zinc-900">
                  {p.Name} (v{p.FactorioVersion})
                </option>
              {/each}
            </select>
          {:else}
            <span class="text-zinc-500">No packs</span>
          {/if}
        </div>

        <button
          onclick={syncCatalog}
          class="inline-flex items-center gap-1.5 rounded-xl border border-zinc-700/80 bg-zinc-800/80 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-700 cursor-pointer"
        >
          <RefreshCw class="h-3.5 w-3.5" />
          Sync Catalog
        </button>
      </div>
    </div>

    <!-- Search + Sort -->
    <div class="mt-3 flex flex-wrap items-center gap-2">
      <div class="relative min-w-[240px] flex-1 max-w-md">
        <Search class="pointer-events-none absolute left-3 top-2.5 h-3.5 w-3.5 text-zinc-500" />
        <input
          type="search"
          bind:value={query}
          onkeydown={(e) => e.key === 'Enter' && searchPortal()}
          placeholder="Search Factorio Mod Portal..."
          class="w-full rounded-lg border border-zinc-800 bg-[#0c0e13] py-1.5 pl-8.5 pr-3 text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-amber-500/70 focus:outline-none"
        />
      </div>
      <select
        bind:value={sortBy}
        class="rounded-lg border border-zinc-800 bg-[#0c0e13] px-2.5 py-1.5 text-xs text-zinc-200 focus:border-amber-500/70 focus:outline-none"
      >
        <option value="downloads">Most Downloaded</option>
        <option value="updated">Recently Updated</option>
        <option value="score">Highest Score</option>
        <option value="name">Name (A-Z)</option>
      </select>
      <button
        onclick={searchPortal}
        class="rounded-lg bg-amber-500 px-3 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
      >
        Search
      </button>
    </div>

    <!-- Category Pills -->
    <div class="mt-2.5 flex flex-wrap gap-1">
      {#each categories as c}
        <button
          onclick={() => (category = c.id)}
          class="rounded-full px-2.5 py-0.5 text-[11px] font-medium transition cursor-pointer {category === c.id
            ? 'bg-amber-500/15 text-amber-300 ring-1 ring-amber-500/40'
            : 'bg-zinc-900 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-200'}"
        >
          {c.label}
        </button>
      {/each}
    </div>
  </header>

  <!-- Discover Grid -->
  <div class="flex-1 overflow-y-auto p-5">
    {#if loading && mods.length === 0}
      <div class="py-16 text-center text-sm text-zinc-400">Searching local Mod Portal cache...</div>
    {:else if mods.length === 0}
      <div class="py-16 text-center text-sm text-zinc-500">
        No cached portal mods matched. Click <strong class="text-zinc-300">Sync Catalog</strong> to populate SQLite.
      </div>
    {:else}
      <div class="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
        {#each mods as mod (mod.name)}
          {@const isInst = installedSet.has(mod.name)}
          {@const isSelected = store.inspector?.modName === mod.name}
          {@const thumb = showThumbs ? modThumbnailUrl(mod.name, store.selectedPackId, mod.thumbnail, store.overview?.web) : ''}
          <div
            role="button"
            tabindex="0"
            onclick={() => store.inspectPortal(mod)}
            onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && store.inspectPortal(mod)}
            class="flex gap-3 rounded-2xl border p-3.5 text-left transition cursor-pointer {isSelected
              ? 'border-amber-500/50 bg-[#1c212e]'
              : 'border-zinc-800/80 bg-[#151922] hover:border-zinc-700 hover:bg-[#191e29]'}"
          >
            {#if showThumbs}
              {#if thumb && !broken[mod.name]}
                <img
                  src={thumb}
                  alt=""
                  loading="lazy"
                  onerror={() => (broken = { ...broken, [mod.name]: true })}
                  class="h-16 w-16 shrink-0 rounded-xl border border-zinc-800 bg-zinc-900 object-cover"
                />
              {:else}
                <div
                  class="flex h-16 w-16 shrink-0 items-center justify-center rounded-xl border border-zinc-800 bg-zinc-900 text-lg font-bold text-zinc-500"
                >
                  {(mod.title || mod.name)[0]?.toUpperCase()}
                </div>
              {/if}
            {/if}

            <div class="flex min-w-0 flex-1 flex-col">
              <div class="truncate text-sm font-bold text-zinc-100" title={mod.title || mod.name}>
                {mod.title || mod.name}
              </div>
              <div class="truncate font-mono text-[11px] text-zinc-400">
                by {mod.owner || '?'}
                {#if mod.latest_release?.version} • v{mod.latest_release.version}{/if}
              </div>
              <p class="mt-1.5 line-clamp-2 flex-1 text-xs leading-relaxed text-zinc-400">
                {mod.summary || 'No summary.'}
              </p>
              <div class="mt-2.5 flex items-center justify-between gap-2">
                <div class="flex items-center gap-2 text-[11px] text-zinc-400">
                  <span>⬇ {fmtNumber(mod.downloads_count)}</span>
                  {#if mod.category}
                    <span class="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-400">
                      {mod.category}
                    </span>
                  {/if}
                </div>

                {#if isInst}
                  <span
                    class="inline-flex items-center gap-1 rounded-lg bg-emerald-500/15 px-2 py-1 text-[11px] font-semibold text-emerald-300"
                  >
                    <Check class="h-3 w-3" />
                    Installed
                  </span>
                {:else}
                  <button
                    onclick={(e) => installMod(mod, e)}
                    class="inline-flex items-center gap-1 rounded-lg bg-amber-500 px-2.5 py-1 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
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
