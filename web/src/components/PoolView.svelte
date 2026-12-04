<script lang="ts">
  import {
    Database,
    Sparkles,
    Trash2,
    Image,
    DownloadCloud,
    HardDrive,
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
</script>

<div class="flex h-full flex-col gap-5 overflow-y-auto p-6">
  <div>
    <h1 class="text-xl font-bold tracking-tight text-zinc-50">Mod Cache Pool &amp; Storage</h1>
    <p class="mt-0.5 text-xs text-zinc-400">
      Deduplicated mod archives, lossless PNG/DEFLATE optimization, cold file-level blob dedup, SQLite catalog cache, and local thumbnails.
    </p>
  </div>

  <!-- Top Stat Cards -->
  <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
    <div class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-4">
      <div class="text-xs font-medium text-zinc-400">Total Pool Size</div>
      <div class="mt-1 text-2xl font-bold text-zinc-50">{fmtBytes(totalPoolBytes)}</div>
      <div class="mt-1 text-[11px] text-zinc-500">
        Live: {fmtBytes(pool?.TotalBytes)} • Cold Blobs: {fmtBytes(pool?.BlobBytes)}
      </div>
    </div>

    <div class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-4">
      <div class="text-xs font-medium text-zinc-400">Space Saved</div>
      <div class="mt-1 text-2xl font-bold text-emerald-400">{fmtBytes(pool?.SavedBytes)}</div>
      <div class="mt-1 text-[11px] text-zinc-500">
        {pool?.OptimizedCount ?? 0} optimized • {pool?.ColdCount ?? 0} cold-deduped
      </div>
    </div>

    <div class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-4">
      <div class="text-xs font-medium text-zinc-400">Pooled Archives</div>
      <div class="mt-1 text-2xl font-bold text-zinc-50">{pool?.Count ?? 0}</div>
      <div class="mt-1 text-[11px] text-zinc-500">
        {pool?.RetainedCount ?? 0} retained for instant rollback
      </div>
    </div>

    <div class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-4">
      <div class="text-xs font-medium text-zinc-400">SQLite API Cache</div>
      <div class="mt-1 text-2xl font-bold text-sky-400">{(cache?.CatalogCount ?? 0).toLocaleString()}</div>
      <div class="mt-1 text-[11px] text-zinc-500">
        {cache?.DetailCount ?? 0} full descriptions • {cache?.NotFoundCount ?? 0} local
      </div>
    </div>
  </div>

  <div class="grid grid-cols-1 gap-5 lg:grid-cols-3">
    <!-- Mod Cache Pool Maintenance -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-5">
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <Database class="h-4 w-4 text-amber-400" />
          <h2 class="text-sm font-bold text-zinc-100">Mod Archive Pool</h2>
        </div>
        <span class="rounded-full bg-zinc-800 px-2.5 py-0.5 font-mono text-[10px] text-zinc-300">
          {ov?.compression_mode || 'auto'} L{ov?.compression_level ?? 2}{ov?.oxipng_available ? ' + oxipng' : ''}
        </span>
      </div>

      <div class="mt-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3 font-mono text-[11px] text-zinc-400">
        <div class="flex items-center gap-1.5 truncate text-zinc-300" title={pool?.Dir}>
          <HardDrive class="h-3.5 w-3.5 shrink-0 text-zinc-500" />
          <span class="truncate">{pool?.Dir || '—'}</span>
        </div>
        <div class="mt-1">
          Link: <span class="text-zinc-200">{ov?.link_mode}</span> • Cold dedup:
          <span class="text-zinc-200">{ov?.cold_dedup ? 'on' : 'off'}</span>
        </div>
      </div>

      <div class="mt-4 flex flex-wrap gap-2">
        <button
          onclick={optimizePool}
          class="inline-flex items-center gap-1.5 rounded-xl bg-amber-500 px-3 py-2 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
        >
          <Sparkles class="h-3.5 w-3.5" />
          Optimize Pool
        </button>
        <button
          onclick={prunePool}
          class="inline-flex items-center gap-1.5 rounded-xl border border-zinc-700 bg-zinc-800 px-3 py-2 text-xs font-medium text-zinc-200 hover:bg-zinc-700 cursor-pointer"
        >
          <Trash2 class="h-3.5 w-3.5" />
          Prune
        </button>
      </div>
    </section>

    <!-- Mod Portal Thumbnail Cache -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-5">
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <Image class="h-4 w-4 text-sky-400" />
          <h2 class="text-sm font-bold text-zinc-100">Thumbnail Cache</h2>
        </div>
        <span
          class="rounded-full px-2.5 py-0.5 text-[10px] font-semibold {webCfg?.cache_thumbnails !== false
            ? 'bg-emerald-500/15 text-emerald-300'
            : 'bg-zinc-800 text-zinc-400'}"
        >
          {webCfg?.show_thumbnails === false
            ? 'Hidden'
            : webCfg?.cache_thumbnails !== false
              ? 'Disk Cache ON'
              : 'Direct CDN'}
        </span>
      </div>

      <div class="mt-3 space-y-2">
        <div class="flex items-center justify-between text-xs text-zinc-400">
          <span>{thumbs?.count ?? 0} cached image(s)</span>
          <span class="font-mono text-zinc-200">
            {fmtBytes(thumbs?.bytes)} / {webCfg?.thumbnail_cache_mb ?? 150} MiB ({thumbUsagePct}%)
          </span>
        </div>
        <div class="h-2 overflow-hidden rounded-full bg-zinc-900">
          <div
            class="h-full rounded-full bg-sky-400 transition-all"
            style={`width: ${thumbUsagePct}%`}
          ></div>
        </div>
        <div class="truncate font-mono text-[11px] text-zinc-500" title={thumbs?.dir}>{thumbs?.dir || '—'}</div>
      </div>

      <div class="mt-4 flex flex-wrap gap-2">
        {#if store.selectedPackId && webCfg?.cache_thumbnails !== false}
          <button
            onclick={prefetchPackIcons}
            class="inline-flex items-center gap-1.5 rounded-xl bg-sky-500/20 px-3 py-2 text-xs font-semibold text-sky-300 ring-1 ring-sky-500/40 hover:bg-sky-500/30 cursor-pointer"
          >
            <DownloadCloud class="h-3.5 w-3.5" />
            Cache Pack Icons
          </button>
        {/if}
        <button
          onclick={clearThumbs}
          class="inline-flex items-center gap-1.5 rounded-xl border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs font-medium text-red-300 hover:bg-red-500/20 cursor-pointer"
        >
          <Trash2 class="h-3.5 w-3.5" />
          Clear
        </button>
      </div>
    </section>

    <!-- SQLite Mod Portal Metadata Cache -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-5">
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <RefreshCw class="h-4 w-4 text-purple-400" />
          <h2 class="text-sm font-bold text-zinc-100">Portal SQLite Cache</h2>
        </div>
        <span class="rounded-full bg-zinc-800 px-2.5 py-0.5 font-mono text-[10px] text-zinc-300">
          v{cache?.CatalogVersion || ov?.factorio_version || '2.0'}
        </span>
      </div>

      <div class="mt-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3 text-xs text-zinc-400 space-y-1">
        <div>Catalog entries: <strong class="text-zinc-200">{(cache?.CatalogCount ?? 0).toLocaleString()}</strong></div>
        <div>Full descriptions: <strong class="text-zinc-200">{cache?.DetailCount ?? 0}</strong></div>
        <div>Last sync: <strong class="text-zinc-300">{cache?.LastCatalogSync ? fmtDate(cache.LastCatalogSync) : 'never'}</strong></div>
      </div>

      <div class="mt-4 flex flex-wrap gap-2">
        <button
          onclick={syncCatalog}
          class="inline-flex items-center gap-1.5 rounded-xl bg-purple-500/20 px-3 py-2 text-xs font-semibold text-purple-200 ring-1 ring-purple-500/40 hover:bg-purple-500/30 cursor-pointer"
        >
          <RefreshCw class="h-3.5 w-3.5" />
          Sync Catalog
        </button>
        <button
          onclick={clearAPICache}
          class="inline-flex items-center gap-1.5 rounded-xl border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs font-medium text-red-300 hover:bg-red-500/20 cursor-pointer"
        >
          <Trash2 class="h-3.5 w-3.5" />
          Clear DB
        </button>
      </div>
    </section>
  </div>

  <!-- Per-Pack Breakdown Table -->
  <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] overflow-hidden">
    <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-3">
      <h2 class="text-sm font-bold text-zinc-100">Installed Modpacks Overview ({packs.length})</h2>
      <span class="text-xs text-zinc-400">All packs share pooled archives via {ov?.link_mode || 'auto'} links</span>
    </div>
    {#if packs.length === 0}
      <div class="p-8 text-center text-xs text-zinc-500">No modpacks created yet.</div>
    {:else}
      <table class="w-full border-collapse text-left text-xs">
        <thead class="border-b border-zinc-800 bg-[#11141c] text-[11px] uppercase tracking-wider text-zinc-400">
          <tr>
            <th class="px-5 py-2.5">Modpack</th>
            <th class="px-4 py-2.5">Factorio</th>
            <th class="px-4 py-2.5">Mods (On / Total)</th>
            <th class="px-4 py-2.5">Local</th>
            <th class="px-4 py-2.5">mod-settings.dat</th>
            <th class="px-4 py-2.5">Saves</th>
            <th class="px-5 py-2.5 text-right">Open</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-zinc-800/60">
          {#each packs as p (p.ID)}
            <tr class="hover:bg-zinc-800/25">
              <td class="px-5 py-2.5 font-semibold text-zinc-100">
                <span class="inline-flex items-center gap-1.5">
                  {#if p.IsActive}
                    <Star class="h-3.5 w-3.5 fill-amber-400 text-amber-400" />
                  {/if}
                  {p.Name}
                </span>
              </td>
              <td class="px-4 py-2.5 font-mono text-zinc-300">v{p.FactorioVersion}</td>
              <td class="px-4 py-2.5 font-mono text-zinc-200">{p.EnabledMods} / {p.TotalMods}</td>
              <td class="px-4 py-2.5 font-mono text-purple-300">{p.LocalMods}</td>
              <td class="px-4 py-2.5 font-mono text-zinc-400">
                {p.HasSettings ? fmtBytes(p.SettingsSize) : '—'}
              </td>
              <td class="px-4 py-2.5">
                <span
                  class="rounded-full px-2 py-0.5 text-[10px] font-semibold {p.IsolatedSaves
                    ? 'bg-purple-500/15 text-purple-300'
                    : 'bg-zinc-800 text-zinc-400'}"
                >
                  {p.IsolatedSaves ? 'Isolated' : 'Shared'}
                </span>
              </td>
              <td class="px-5 py-2.5 text-right">
                <button
                  onclick={() => store.selectPack(p.ID)}
                  class="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-800 px-2.5 py-1 text-[11px] font-medium text-zinc-200 hover:bg-zinc-700 cursor-pointer"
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
