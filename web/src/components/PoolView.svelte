<script lang="ts">
  import {
    Database,
    Sparkles,
    Trash2,
    Image,
    DownloadCloud,
    RefreshCw,
    Star,
    FolderOpen,
  } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { fmtBytes, fmtDate } from '../lib/format';
  import { store } from '../lib/store.svelte';

  const ov = $derived(store.overview);
  const pool = $derived(ov?.pool);
  const thumbs = $derived(ov?.thumbnails);
  const cache = $derived(ov?.cache);
  const webCfg = $derived(ov?.web);
  const packs = $derived(ov?.packs || []);

  const totalPoolBytes = $derived((pool?.TotalBytes ?? 0) + (pool?.BlobBytes ?? 0));
  const thumbBudgetBytes = $derived((webCfg?.thumbnail_cache_mb ?? 150) * 1024 * 1024);
  const thumbUsagePct = $derived(
    thumbBudgetBytes > 0 ? Math.min(100, Math.round(((thumbs?.bytes ?? 0) / thumbBudgetBytes) * 100)) : 0
  );

  async function optimizePool() {
    try {
      await api.optimizePool();
      store.notify('Started optimizing & cold-deduping Mod Cache Pool...', 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function prunePool() {
    if (!confirm('Prune unreferenced expired archives from the Mod Cache Pool?')) return;
    try {
      await api.prunePool(false);
      store.notify('Pruning Mod Cache Pool...', 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function prefetchPackIcons() {
    if (!store.selectedPackId) {
      store.notify('Select a modpack first to prefetch its icons.', 'warn');
      return;
    }
    try {
      const res = await api.prefetchThumbnails(store.selectedPackId);
      if (res.started) {
        store.notify(`Caching ${res.total} pack thumbnails in background...`, 'info');
      } else {
        store.notify(res.message || 'Nothing to prefetch.', 'info');
      }
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function clearThumbs() {
    if (!confirm('Delete all locally cached Mod Portal thumbnail images?')) return;
    try {
      const res = await api.clearThumbnails();
      store.notify(
        `Cleared ${res.removed} cached thumbnail(s) (${fmtBytes(res.freed_bytes)} freed).`,
        'success'
      );
      await store.refreshOverview();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function syncCatalog() {
    try {
      const ver = ov?.factorio_version || '2.0';
      await api.portalSync(ver);
      store.notify(`Syncing Factorio ${ver} Mod Portal catalog...`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function clearAPICache() {
    if (!confirm('Clear cached Mod Portal catalog and mod descriptions in SQLite?')) return;
    try {
      await api.clearAPICache();
      store.notify('Cleared SQLite Mod Portal API cache.', 'success');
      await store.refreshOverview();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
  async function openGlobalDir(target: 'data' | 'pool' | 'packs' | 'factorio') {
    try {
      const res = await api.openGlobalFolder(target);
      store.notify(`Opened ${res.opened}`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

<div class="flex h-full flex-col overflow-hidden bg-[var(--t-bg)]">
  <!-- Compact Top Header -->
  <header class="flex h-10 shrink-0 items-center justify-between gap-2 border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3">
    <div class="flex items-center gap-3">
      <h1 class="text-sm font-semibold tracking-tight text-zinc-50">Pool &amp; Folders</h1>
      <span class="hidden font-mono text-[11px] text-zinc-500 md:inline">
        link: {ov?.link_mode || 'auto'} · compression: {ov?.compression_mode || 'auto'} L{ov?.compression_level ?? 2}{ov?.oxipng_available ? ' + oxipng' : ''}
      </span>
    </div>
    <div class="flex items-center gap-1">
      <button
        onclick={() => openGlobalDir('pool')}
        class="inline-flex h-6 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <FolderOpen class="h-3 w-3" />
        Pool
      </button>
      <button
        onclick={() => openGlobalDir('data')}
        class="inline-flex h-6 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <FolderOpen class="h-3 w-3" />
        FMM Data
      </button>
      <button
        onclick={() => openGlobalDir('factorio')}
        class="inline-flex h-6 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <FolderOpen class="h-3 w-3" />
        Factorio
      </button>
    </div>
  </header>

  <div class="flex-1 overflow-y-auto">
    <!-- Flat Hairline KPI Strip -->
    <div class="grid grid-cols-2 border-b border-[var(--t-border)] bg-[var(--t-surface)] lg:grid-cols-4 divide-y lg:divide-y-0 divide-x divide-[var(--t-border)]">
      <div class="px-3.5 py-2.5">
        <div class="text-[10px] font-semibold uppercase tracking-wider text-zinc-500">Total Pool Size</div>
        <div class="mt-0.5 font-mono text-base font-bold text-zinc-100 tabular-nums">{fmtBytes(totalPoolBytes)}</div>
        <div class="font-mono text-[10px] text-zinc-500 tabular-nums">
          Live {fmtBytes(pool?.TotalBytes)} · Cold {fmtBytes(pool?.BlobBytes)}
        </div>
      </div>

      <div class="px-3.5 py-2.5">
        <div class="text-[10px] font-semibold uppercase tracking-wider text-zinc-500">Space Saved</div>
        <div class="mt-0.5 font-mono text-base font-bold text-emerald-400 tabular-nums">{fmtBytes(pool?.SavedBytes)}</div>
        <div class="font-mono text-[10px] text-zinc-500 tabular-nums">
          {pool?.OptimizedCount ?? 0} opt · {pool?.ColdCount ?? 0} cold-dedup
        </div>
      </div>

      <div class="px-3.5 py-2.5">
        <div class="text-[10px] font-semibold uppercase tracking-wider text-zinc-500">Pooled Archives</div>
        <div class="mt-0.5 font-mono text-base font-bold text-zinc-100 tabular-nums">{pool?.Count ?? 0}</div>
        <div class="font-mono text-[10px] text-zinc-500 tabular-nums">
          {pool?.RetainedCount ?? 0} retained for rollback
        </div>
      </div>

      <div class="px-3.5 py-2.5">
        <div class="text-[10px] font-semibold uppercase tracking-wider text-zinc-500">SQLite API Cache</div>
        <div class="mt-0.5 font-mono text-base font-bold text-sky-400 tabular-nums">
          {(cache?.CatalogCount ?? 0).toLocaleString()}
        </div>
        <div class="font-mono text-[10px] text-zinc-500 tabular-nums">
          {cache?.DetailCount ?? 0} descriptions · {cache?.NotFoundCount ?? 0} local
        </div>
      </div>
    </div>

    <!-- 3-Column Maintenance Grid -->
    <div class="grid grid-cols-1 gap-3 p-3 lg:grid-cols-3">
      <!-- Mod Archive Pool -->
      <section class="flex flex-col justify-between rounded-md border border-[var(--t-border)] bg-[var(--t-surface)] p-3">
        <div>
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-1.5 text-xs font-semibold text-zinc-100">
              <Database class="h-3.5 w-3.5 text-amber-400" />
              Mod Archive Pool
            </div>
            <span class="font-mono text-[10px] text-zinc-500">
              cold dedup: {ov?.cold_dedup ? 'on' : 'off'}
            </span>
          </div>
          <div class="mt-2 truncate font-mono text-[11px] text-zinc-500" title={pool?.Dir}>
            {pool?.Dir || '—'}
          </div>
        </div>
        <div class="mt-3 flex flex-wrap gap-1.5">
          <button
            onclick={optimizePool}
            class="inline-flex h-7 items-center gap-1 rounded-md bg-amber-500 px-2.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
          >
            <Sparkles class="h-3 w-3" />
            Optimize Pool
          </button>
          <button
            onclick={prunePool}
            class="inline-flex h-7 items-center gap-1 rounded-md border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-xs font-medium text-zinc-200 hover:bg-[var(--t-hover)] cursor-pointer"
          >
            <Trash2 class="h-3 w-3" />
            Prune
          </button>
        </div>
      </section>

      <!-- Thumbnail Cache -->
      <section class="flex flex-col justify-between rounded-md border border-[var(--t-border)] bg-[var(--t-surface)] p-3">
        <div>
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-1.5 text-xs font-semibold text-zinc-100">
              <Image class="h-3.5 w-3.5 text-sky-400" />
              Thumbnail Cache
            </div>
            <span class="font-mono text-[10px] text-zinc-400 tabular-nums">
              {fmtBytes(thumbs?.bytes)} / {webCfg?.thumbnail_cache_mb ?? 150} MiB ({thumbUsagePct}%)
            </span>
          </div>
          <div class="mt-2 h-1.5 overflow-hidden rounded-full bg-[var(--t-hover)]">
            <div class="h-full bg-sky-400 transition-all" style={`width: ${thumbUsagePct}%`}></div>
          </div>
          <div class="mt-1.5 flex items-center justify-between font-mono text-[10px] text-zinc-500 tabular-nums">
            <span>{thumbs?.count ?? 0} icons</span>
            <span class="truncate max-w-[60%]" title={thumbs?.dir}>{thumbs?.dir || '—'}</span>
          </div>
        </div>
        <div class="mt-3 flex flex-wrap gap-1.5">
          {#if store.selectedPackId && webCfg?.cache_thumbnails !== false}
            <button
              onclick={prefetchPackIcons}
              class="inline-flex h-7 items-center gap-1 rounded-md border border-sky-500/35 bg-sky-500/15 px-2.5 text-xs font-medium text-sky-300 hover:bg-sky-500/25 cursor-pointer"
            >
              <DownloadCloud class="h-3 w-3" />
              Cache Pack Icons
            </button>
          {/if}
          <button
            onclick={clearThumbs}
            class="inline-flex h-7 items-center gap-1 rounded-md border border-red-500/25 bg-red-500/10 px-2.5 text-xs font-medium text-red-300 hover:bg-red-500/20 cursor-pointer"
          >
            <Trash2 class="h-3 w-3" />
            Clear
          </button>
        </div>
      </section>

      <!-- SQLite Portal Cache -->
      <section class="flex flex-col justify-between rounded-md border border-[var(--t-border)] bg-[var(--t-surface)] p-3">
        <div>
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-1.5 text-xs font-semibold text-zinc-100">
              <RefreshCw class="h-3.5 w-3.5 text-purple-400" />
              Portal SQLite Cache
            </div>
            <span class="font-mono text-[10px] text-zinc-400">
              v{cache?.CatalogVersion || ov?.factorio_version || '2.0'}
            </span>
          </div>
          <div class="mt-2 font-mono text-[11px] text-zinc-500 tabular-nums">
            Last sync: <span class="text-zinc-300">{cache?.LastCatalogSync ? fmtDate(cache.LastCatalogSync) : 'never'}</span>
          </div>
        </div>
        <div class="mt-3 flex flex-wrap gap-1.5">
          <button
            onclick={syncCatalog}
            class="inline-flex h-7 items-center gap-1 rounded-md border border-purple-500/35 bg-purple-500/15 px-2.5 text-xs font-medium text-purple-200 hover:bg-purple-500/25 cursor-pointer"
          >
            <RefreshCw class="h-3 w-3" />
            Sync Catalog
          </button>
          <button
            onclick={clearAPICache}
            class="inline-flex h-7 items-center gap-1 rounded-md border border-red-500/25 bg-red-500/10 px-2.5 text-xs font-medium text-red-300 hover:bg-red-500/20 cursor-pointer"
          >
            <Trash2 class="h-3 w-3" />
            Clear DB
          </button>
        </div>
      </section>
    </div>

    <!-- Full-Bleed Modpacks Table -->
    <section class="mx-3 mb-3 overflow-hidden rounded-md border border-[var(--t-border)] bg-[var(--t-surface)]">
      <div class="flex h-8 items-center justify-between border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3">
        <h2 class="text-xs font-semibold text-zinc-200">
          Installed Modpacks <span class="font-mono text-zinc-500 tabular-nums">({packs.length})</span>
        </h2>
        <span class="text-[11px] text-zinc-500">Shared pool archives via {ov?.link_mode || 'auto'}</span>
      </div>
      {#if packs.length === 0}
        <div class="p-4 text-xs text-zinc-500">No modpacks created yet.</div>
      {:else}
        <table class="w-full border-collapse text-left text-xs">
          <thead class="border-b border-[var(--t-border)] bg-[var(--t-bg)] text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
            <tr>
              <th class="px-3 py-1.5">Modpack</th>
              <th class="px-3 py-1.5">Factorio</th>
              <th class="px-3 py-1.5">Mods</th>
              <th class="px-3 py-1.5">Local</th>
              <th class="px-3 py-1.5">Settings</th>
              <th class="px-3 py-1.5">Saves</th>
              <th class="px-3 py-1.5 text-right">Open</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-[var(--t-divider)]">
            {#each packs as p (p.ID)}
              <tr class="hover:bg-[var(--t-elevated)]">
                <td class="px-3 py-1.5 font-medium text-zinc-100">
                  <span class="inline-flex items-center gap-1.5">
                    {#if p.IsActive}
                      <Star class="h-3 w-3 fill-amber-400 text-amber-400" />
                    {/if}
                    {p.Name}
                  </span>
                </td>
                <td class="px-3 py-1.5 font-mono text-[11px] text-zinc-400 tabular-nums">v{p.FactorioVersion}</td>
                <td class="px-3 py-1.5 font-mono text-[11px] text-zinc-200 tabular-nums">{p.EnabledMods}/{p.TotalMods}</td>
                <td class="px-3 py-1.5 font-mono text-[11px] text-purple-300 tabular-nums">{p.LocalMods}</td>
                <td class="px-3 py-1.5 font-mono text-[11px] text-zinc-400 tabular-nums">
                  {p.HasSettings ? fmtBytes(p.SettingsSize) : '—'}
                </td>
                <td class="px-3 py-1.5">
                  <span
                    class="rounded px-1.5 py-0.5 font-mono text-[10px] {p.IsolatedSaves
                      ? 'bg-purple-500/15 text-purple-300'
                      : 'bg-[var(--t-hover)] text-zinc-400'}"
                  >
                    {p.IsolatedSaves ? 'isolated' : 'shared'}
                  </span>
                </td>
                <td class="px-3 py-1.5 text-right">
                  <button
                    onclick={() => store.selectPack(p.ID)}
                    class="inline-flex h-6 items-center gap-1 rounded border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] font-medium text-zinc-200 hover:bg-[var(--t-hover)] cursor-pointer"
                  >
                    <FolderOpen class="h-3 w-3" />
                    Open
                  </button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
    </section>
  </div>
</div>
