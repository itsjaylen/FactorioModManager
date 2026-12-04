<script lang="ts">
  import {
    X,
    RefreshCw,
    ExternalLink,
    Pin,
    Trash2,
    Download,
    GitBranch,
    RotateCcw,
    Database,
    ShieldAlert,
    Check,
  } from '@lucide/svelte';
  import { api, modThumbnailUrl } from '../lib/api';
  import { renderMarkdown } from '../lib/markdown';
  import { fmtNumber } from '../lib/format';
  import { store } from '../lib/store.svelte';
  import type { PortalModFull, WhyResponse } from '../lib/types';

  let subTab = $state<'overview' | 'deps' | 'changelog'>('overview');
  let detailLoading = $state(false);
  let detail = $state<PortalModFull | null>(null);
  let detailCached = $state(false);
  let detailError = $state('');

  let whyLoading = $state(false);
  let whyData = $state<WhyResponse | null>(null);
  let thumbBroken = $state(false);

  const target = $derived(store.inspector);
  const installed = $derived(target?.installedMod);
  const summary = $derived(target?.portalSummary);
  const modName = $derived(target?.modName ?? '');
  const isBuiltin = $derived(installed?.source === 'builtin');

  const displayTitle = $derived(
    detail?.title || installed?.title || summary?.title || modName
  );
  const displayAuthor = $derived(detail?.owner || installed?.author || summary?.owner || '');
  const displayThumb = $derived(
    modThumbnailUrl(
      modName,
      store.selectedPackId,
      detail?.thumbnail || installed?.thumbnail || summary?.thumbnail,
      store.overview?.web,
      isBuiltin
    )
  );
  const renderedDesc = $derived(
    renderMarkdown(detail?.description || detail?.summary || installed?.summary || summary?.summary || '')
  );

  async function loadDetail(name: string, forceRefresh = false) {
    if (!name || isBuiltin) {
      detail = null;
      detailError = '';
      return;
    }
    detailLoading = true;
    detailError = '';
    try {
      const res = await api.portalModDetail(name, { refresh: forceRefresh });
      if (store.inspector?.modName !== name) return;
      detail = res.mod;
      detailCached = res.cached;
    } catch (e) {
      if (store.inspector?.modName !== name) return;
      detail = null;
      detailError = (e as Error).message;
    } finally {
      if (store.inspector?.modName === name) {
        detailLoading = false;
      }
    }
  }

  async function loadWhy(packId: string | null, name: string) {
    if (!packId || !name || !installed) {
      whyData = null;
      return;
    }
    whyLoading = true;
    try {
      const res = await api.whyMod(packId, name);
      if (store.inspector?.modName !== name) return;
      whyData = res;
    } catch {
      whyData = null;
    } finally {
      if (store.inspector?.modName === name) {
        whyLoading = false;
      }
    }
  }

  $effect(() => {
    const name = modName;
    const packId = store.selectedPackId;
    thumbBroken = false;
    subTab = 'overview';
    if (!name) return;
    void loadDetail(name, false);
    if (installed) {
      void loadWhy(packId, name);
    } else {
      whyData = null;
    }
  });

  async function handleToggle(cascade = false) {
    if (!store.selectedPackId || !modName) return;
    try {
      const res = await api.toggleMod(store.selectedPackId, modName, cascade);
      if (cascade && res.cascade) {
        const c = res.cascade;
        const tot =
          (c.Requested?.length ?? 0) +
          (c.CascadeDependents?.length ?? 0) +
          (c.OrphanedLibs?.length ?? 0);
        store.notify(`Cascade disabled ${tot} mod(s).`, 'success');
      }
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handlePin() {
    if (!store.selectedPackId || !modName) return;
    try {
      const res = await api.pinMod(store.selectedPackId, modName);
      store.notify(`${modName} ${res.pinned ? 'pinned' : 'unpinned'}.`, 'success');
      await store.refreshPack();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleRemove() {
    if (!store.selectedPackId || !modName) return;
    if (!confirm(`Remove "${modName}" from ${store.pack?.manifest.name}?`)) return;
    try {
      await api.removeMod(store.selectedPackId, modName);
      store.notify(`Removed ${modName}.`, 'success');
      store.closeInspector();
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleInstall() {
    if (!store.selectedPackId || !modName) {
      store.notify('Select a target modpack first.', 'warn');
      return;
    }
    try {
      await api.installMods(store.selectedPackId, [modName]);
      store.notify(`Installing ${modName} (+deps)...`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleRollback(version: string) {
    if (!store.selectedPackId || !modName) return;
    try {
      const res = await api.rollbackMod(store.selectedPackId, modName, version);
      store.notify(`Rolled back ${modName}: ${res.from} → ${res.to}`, 'success');
      await store.refreshPack();
      await loadWhy(store.selectedPackId, modName);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

{#if target}
  <aside
    class="flex h-full w-[420px] shrink-0 flex-col border-l border-zinc-800/80 bg-[#14171f]"
  >
    <!-- Inspector Header -->
    <div class="border-b border-zinc-800/80 p-4">
      <div class="flex items-start gap-3">
        {#if displayThumb && !thumbBroken}
          <img
            src={displayThumb}
            alt=""
            onerror={() => (thumbBroken = true)}
            class="h-14 w-14 shrink-0 rounded-xl border border-zinc-800 bg-zinc-900 object-cover"
          />
        {:else}
          <div
            class="flex h-14 w-14 shrink-0 items-center justify-center rounded-xl border border-zinc-800 bg-zinc-900 text-lg font-bold text-zinc-400"
          >
            {displayTitle[0]?.toUpperCase() || '?'}
          </div>
        {/if}

        <div class="min-w-0 flex-1">
          <div class="flex items-start justify-between gap-2">
            <h2 class="truncate text-base font-bold text-zinc-50" title={displayTitle}>
              {displayTitle}
            </h2>
            <button
              onclick={() => store.closeInspector()}
              class="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer"
              title="Close Inspector"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
          <div class="mt-0.5 truncate font-mono text-xs text-zinc-400">
            {modName}{#if displayAuthor} • by {displayAuthor}{/if}
          </div>
          <div class="mt-2 flex flex-wrap items-center gap-1.5">
            {#if installed?.version || summary?.latest_release?.version || detail?.latest_release?.version}
              <span class="rounded-md bg-zinc-800 px-1.5 py-0.5 font-mono text-[11px] text-zinc-200">
                v{installed?.version || detail?.latest_release?.version || summary?.latest_release?.version}
              </span>
            {/if}
            {#if installed?.pinned}
              <span class="rounded-md bg-amber-500/15 px-1.5 py-0.5 text-[11px] font-semibold text-amber-300">
                PINNED
              </span>
            {/if}
            {#if detail?.downloads_count || summary?.downloads_count}
              <span class="text-[11px] text-zinc-400">
                ⬇ {fmtNumber(detail?.downloads_count || summary?.downloads_count)}
              </span>
            {/if}
            {#if detail && !isBuiltin}
              <span
                class="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[10px] font-medium {detailCached
                  ? 'bg-emerald-500/10 text-emerald-300'
                  : 'bg-sky-500/10 text-sky-300'}"
                title="Stored in local SQLite cache to avoid repeat Mod Portal API calls"
              >
                <Database class="h-2.5 w-2.5" />
                {detailCached ? 'Cached' : 'Fetched & Cached'}
              </span>
            {/if}
          </div>
        </div>
      </div>

      <!-- Action Row -->
      <div class="mt-3 flex flex-wrap items-center gap-1.5">
        {#if installed}
          <button
            onclick={() => handleToggle(false)}
            class="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs font-semibold transition cursor-pointer {installed.enabled
              ? 'bg-emerald-500/15 text-emerald-300 ring-1 ring-emerald-500/35 hover:bg-emerald-500/25'
              : 'bg-zinc-800 text-zinc-300 ring-1 ring-zinc-700 hover:bg-zinc-700'}"
          >
            <Check class="h-3.5 w-3.5" />
            {installed.enabled ? 'Enabled' : 'Disabled'}
          </button>
          {#if !isBuiltin}
            <button
              onclick={handlePin}
              class="inline-flex items-center gap-1 rounded-lg border border-zinc-700/80 bg-zinc-800/80 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-700 cursor-pointer"
            >
              <Pin class="h-3.5 w-3.5" />
              {installed.pinned ? 'Unpin' : 'Pin'}
            </button>
            {#if installed.enabled && installed.required_by_count > 0}
              <button
                onclick={() => handleToggle(true)}
                class="inline-flex items-center gap-1 rounded-lg border border-amber-500/35 bg-amber-500/10 px-2.5 py-1.5 text-xs font-medium text-amber-300 hover:bg-amber-500/20 cursor-pointer"
                title="Disable this mod, all dependents, and newly orphaned libraries"
              >
                <ShieldAlert class="h-3.5 w-3.5" />
                Cascade Off
              </button>
            {/if}
            <button
              onclick={handleRemove}
              class="inline-flex items-center gap-1 rounded-lg border border-red-500/30 bg-red-500/10 px-2 py-1.5 text-xs font-medium text-red-400 hover:bg-red-500/20 cursor-pointer"
              title="Remove mod from pack"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          {/if}
        {:else}
          <button
            onclick={handleInstall}
            class="inline-flex items-center gap-1.5 rounded-lg bg-amber-500 px-3 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 transition cursor-pointer"
          >
            <Download class="h-3.5 w-3.5" />
            Install to {store.pack?.manifest.name || 'Pack'}
          </button>
        {/if}

        {#if !isBuiltin}
          <button
            onclick={() => loadDetail(modName, true)}
            disabled={detailLoading}
            class="ml-auto inline-flex items-center gap-1 rounded-lg border border-zinc-800 bg-zinc-900 px-2 py-1.5 text-xs text-zinc-400 hover:border-zinc-700 hover:text-zinc-200 disabled:opacity-40 cursor-pointer"
            title="Refresh full description from Factorio Mod Portal API"
          >
            <RefreshCw class="h-3.5 w-3.5 {detailLoading ? 'animate-spin' : ''}" />
          </button>
        {/if}
      </div>

      <!-- Inspector Sub-Tabs -->
      <div class="mt-3 flex gap-1 border-t border-zinc-800/70 pt-2.5">
        <button
          onclick={() => (subTab = 'overview')}
          class="rounded-lg px-2.5 py-1 text-xs font-semibold transition cursor-pointer {subTab === 'overview'
            ? 'bg-zinc-800 text-zinc-100'
            : 'text-zinc-400 hover:text-zinc-200'}"
        >
          Description
        </button>
        {#if installed}
          <button
            onclick={() => (subTab = 'deps')}
            class="rounded-lg px-2.5 py-1 text-xs font-semibold transition cursor-pointer {subTab === 'deps'
              ? 'bg-zinc-800 text-zinc-100'
              : 'text-zinc-400 hover:text-zinc-200'}"
          >
            Deps &amp; Rollback
          </button>
        {/if}
        {#if detail?.changelog}
          <button
            onclick={() => (subTab = 'changelog')}
            class="rounded-lg px-2.5 py-1 text-xs font-semibold transition cursor-pointer {subTab === 'changelog'
              ? 'bg-zinc-800 text-zinc-100'
              : 'text-zinc-400 hover:text-zinc-200'}"
          >
            Changelog
          </button>
        {/if}
      </div>
    </div>

    <!-- Inspector Body -->
    <div class="flex-1 overflow-y-auto p-4">
      {#if subTab === 'overview'}
        {#if detailLoading && !detail}
          <div class="py-10 text-center text-xs text-zinc-400">
            Loading cached description...
          </div>
        {:else}
          <!-- External Links & Tags -->
          {#if detail?.homepage || detail?.source_url || !isBuiltin}
            <div class="mb-3 flex flex-wrap gap-1.5">
              {#if !isBuiltin}
                <a
                  href={`https://mods.factorio.com/mod/${encodeURIComponent(modName)}`}
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1 rounded-md border border-zinc-800 bg-zinc-900 px-2 py-1 text-[11px] text-zinc-300 hover:border-amber-500/50 hover:text-amber-300"
                >
                  Mod Portal
                  <ExternalLink class="h-3 w-3" />
                </a>
              {/if}
              {#if detail?.source_url}
                <a
                  href={detail.source_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1 rounded-md border border-zinc-800 bg-zinc-900 px-2 py-1 text-[11px] text-zinc-300 hover:border-amber-500/50 hover:text-amber-300"
                >
                  Source
                  <ExternalLink class="h-3 w-3" />
                </a>
              {/if}
              {#if detail?.homepage && detail.homepage !== detail.source_url}
                <a
                  href={detail.homepage}
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1 rounded-md border border-zinc-800 bg-zinc-900 px-2 py-1 text-[11px] text-zinc-300 hover:border-amber-500/50 hover:text-amber-300"
                >
                  Homepage
                  <ExternalLink class="h-3 w-3" />
                </a>
              {/if}
            </div>
          {/if}

          {#if detail?.tags && detail.tags.length > 0}
            <div class="mb-3 flex flex-wrap gap-1">
              {#each detail.tags as tag}
                <span class="rounded-full bg-zinc-800/90 px-2 py-0.5 text-[10px] text-zinc-400">
                  #{tag}
                </span>
              {/each}
            </div>
          {/if}

          {#if renderedDesc}
            <div class="md-body">
              {@html renderedDesc}
            </div>
          {:else if isBuiltin}
            <p class="text-xs text-zinc-400">
              Built-in Factorio base / expansion content bundled with Factorio.
            </p>
          {:else if detailError}
            <div class="rounded-lg border border-zinc-800 bg-zinc-900/70 p-3 text-xs text-zinc-400">
              {detailError}
            </div>
          {:else}
            <p class="text-xs text-zinc-500">No description available.</p>
          {/if}
        {/if}
      {:else if subTab === 'deps'}
        {#if whyLoading}
          <div class="py-8 text-center text-xs text-zinc-400">Analyzing dependency tree...</div>
        {:else if whyData}
          <div class="space-y-4 text-xs">
            <div>
              <div class="mb-1.5 flex items-center gap-1.5 font-semibold text-sky-300">
                <GitBranch class="h-3.5 w-3.5" />
                Required By ({whyData.why.RequiredBy?.length ?? 0})
              </div>
              {#if whyData.why.RequiredBy && whyData.why.RequiredBy.length > 0}
                <div class="flex flex-wrap gap-1">
                  {#each whyData.why.RequiredBy as dep}
                    <button
                      onclick={() => store.inspectByName(dep)}
                      class="rounded-md border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-zinc-200 hover:border-amber-500/50 hover:text-amber-300 cursor-pointer"
                    >
                      {dep}
                    </button>
                  {/each}
                </div>
              {:else}
                <p class="text-zinc-500">No enabled mod strictly requires this mod.</p>
              {/if}
            </div>

            <div>
              <div class="mb-1.5 font-semibold text-amber-300">
                Depends On ({whyData.why.DependsOn?.length ?? 0})
              </div>
              {#if whyData.why.DependsOn && whyData.why.DependsOn.length > 0}
                <div class="flex flex-wrap gap-1">
                  {#each whyData.why.DependsOn as d}
                    <button
                      onclick={() => store.inspectByName(d.Target)}
                      class="rounded-md border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[11px] text-zinc-300 hover:border-amber-500/50 hover:text-amber-300 cursor-pointer"
                    >
                      {d.Optional ? '? ' : ''}{d.Target}
                    </button>
                  {/each}
                </div>
              {:else}
                <p class="text-zinc-500">No dependencies.</p>
              {/if}
            </div>

            {#if whyData.why.Chains && whyData.why.Chains.length > 0}
              <div>
                <div class="mb-1.5 font-semibold text-zinc-300">Chains from Root Mods</div>
                <pre
                  class="max-h-40 overflow-auto rounded-lg border border-zinc-800 bg-[#0d0f14] p-2.5 font-mono text-[11px] text-zinc-300"
                >{whyData.why.Chains.map((c) => c.join(' → ')).join('\n')}</pre>
              </div>
            {/if}

            <div>
              <div class="mb-1.5 flex items-center gap-1.5 font-semibold text-zinc-200">
                <RotateCcw class="h-3.5 w-3.5 text-amber-400" />
                Retained Rollback Versions ({whyData.rollback?.length ?? 0})
              </div>
              {#if whyData.rollback && whyData.rollback.length > 0}
                <div class="space-y-1.5">
                  {#each whyData.rollback as cand}
                    <div
                      class="flex items-center justify-between gap-2 rounded-lg border border-zinc-800 bg-zinc-900/80 px-2.5 py-2"
                    >
                      <div class="min-w-0">
                        <div class="font-mono font-semibold text-zinc-100">v{cand.Version}</div>
                        <div class="truncate font-mono text-[10px] text-zinc-500">{cand.FileName}</div>
                      </div>
                      <button
                        onclick={() => handleRollback(cand.Version)}
                        class="shrink-0 rounded-md bg-amber-500 px-2 py-1 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                      >
                        Rollback
                      </button>
                    </div>
                  {/each}
                </div>
              {:else}
                <p class="text-zinc-500">No older versions retained in the cache pool.</p>
              {/if}
            </div>
          </div>
        {/if}
      {:else if subTab === 'changelog'}
        <pre
          class="whitespace-pre-wrap rounded-lg border border-zinc-800 bg-[#0d0f14] p-3 font-mono text-[11px] leading-relaxed text-zinc-300"
        >{detail?.changelog || 'No changelog available.'}</pre>
      {/if}
    </div>
  </aside>
{/if}
