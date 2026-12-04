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
  import { fmtDate, fmtNumber } from '../lib/format';
  import { store } from '../lib/store.svelte';
  import type { PortalModFull, PortalRelease, WhyResponse } from '../lib/types';

  let subTab = $state<'overview' | 'versions' | 'deps' | 'changelog'>('overview');
  let detailLoading = $state(false);
  let detail = $state<PortalModFull | null>(null);
  let detailCached = $state(false);
  let detailError = $state('');
  let selectedVersion = $state(''); // "" = latest compatible
  let onlyCompatibleVersions = $state(false);

  let whyLoading = $state(false);
  let whyData = $state<WhyResponse | null>(null);
  let thumbBroken = $state(false);

  const target = $derived(store.inspector);
  const installed = $derived(target?.installedMod);
  const summary = $derived(target?.portalSummary);
  const modName = $derived(target?.modName ?? '');
  const isBuiltin = $derived(installed?.source === 'builtin');
  const targetFacVer = $derived(
    store.pack?.manifest.factorio_version || store.overview?.factorio_version || ''
  );

  function isCompatibleFactorio(relVer: string | undefined, targetVer: string): boolean {
    if (!targetVer || !relVer) return true;
    const r = relVer.trim();
    const t = targetVer.trim();
    if (r === t) return true;
    // Factorio 2.1 loads 2.0 mods as well (matching internal/factorio.CompatibleFactorioVersion)
    if (t === '2.1' && r === '2.0') return true;
    return false;
  }

  const sortedReleases = $derived.by<PortalRelease[]>(() => {
    const list = detail?.releases || [];
    return [...list].sort((a, b) => {
      const ta = Date.parse(a.released_at || '') || 0;
      const tb = Date.parse(b.released_at || '') || 0;
      if (tb !== ta) return tb - ta;
      return b.version.localeCompare(a.version, undefined, { numeric: true });
    });
  });

  const compatibleReleaseCount = $derived(
    sortedReleases.filter((r) => isCompatibleFactorio(r.info_json?.factorio_version, targetFacVer)).length
  );

  const visibleReleases = $derived(
    onlyCompatibleVersions
      ? sortedReleases.filter((r) => isCompatibleFactorio(r.info_json?.factorio_version, targetFacVer))
      : sortedReleases
  );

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
    selectedVersion = '';
    onlyCompatibleVersions = false;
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

  async function handleInstall(versionOverride?: string) {
    if (!store.selectedPackId || !modName) {
      store.notify('Select a target modpack first.', 'warn');
      return;
    }
    const ver = (versionOverride !== undefined ? versionOverride : selectedVersion).trim();
    const spec = ver ? `${modName}@${ver}` : modName;
    try {
      await api.installMods(store.selectedPackId, [spec]);
      store.notify(`Installing ${spec} (+deps)...`, 'info');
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
    class="flex h-full w-[380px] shrink-0 flex-col border-l border-[var(--t-border)] bg-[var(--t-surface)]"
  >
    <!-- Inspector Header -->
    <div class="shrink-0 border-b border-[var(--t-border)] p-3">
      <div class="flex items-start gap-2.5">
        {#if displayThumb && !thumbBroken}
          <img
            src={displayThumb}
            alt=""
            onerror={() => (thumbBroken = true)}
            class="h-11 w-11 shrink-0 rounded-md border border-[var(--t-border)] bg-[var(--t-well)] object-cover"
          />
        {:else}
          <div
            class="flex h-11 w-11 shrink-0 items-center justify-center rounded-md border border-[var(--t-border)] bg-[var(--t-elevated)] font-mono text-sm font-bold text-zinc-400"
          >
            {displayTitle[0]?.toUpperCase() || '?'}
          </div>
        {/if}

        <div class="min-w-0 flex-1">
          <div class="flex items-start justify-between gap-2">
            <h2 class="truncate text-sm font-semibold text-zinc-50" title={displayTitle}>
              {displayTitle}
            </h2>
            <button
              onclick={() => store.closeInspector()}
              class="rounded p-0.5 text-zinc-500 hover:bg-[var(--t-hover)] hover:text-zinc-100 cursor-pointer"
              title="Close Inspector (Esc)"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
          <div class="truncate font-mono text-[11px] text-zinc-500">
            {modName}{#if displayAuthor} · {displayAuthor}{/if}
          </div>
          <div class="mt-1 flex flex-wrap items-center gap-1.5 font-mono text-[10px] tabular-nums">
            {#if installed?.version || summary?.latest_release?.version || detail?.latest_release?.version}
              <span class="rounded bg-[var(--t-hover)] px-1.5 py-0.5 text-zinc-200">
                v{installed?.version || detail?.latest_release?.version || summary?.latest_release?.version}
              </span>
            {/if}
            {#if installed?.pinned}
              <span class="rounded bg-amber-500/15 px-1.5 py-0.5 font-semibold text-amber-300">
                PINNED
              </span>
            {/if}
            {#if detail?.downloads_count || summary?.downloads_count}
              <span class="text-zinc-400">
                ⬇ {fmtNumber(detail?.downloads_count || summary?.downloads_count)}
              </span>
            {/if}
            {#if detail && !isBuiltin}
              <span
                class="inline-flex items-center gap-1 text-[10px] {detailCached
                  ? 'text-emerald-400'
                  : 'text-sky-400'}"
                title="Stored in local SQLite cache"
              >
                <Database class="h-2.5 w-2.5" />
                {detailCached ? 'cached' : 'fresh'}
              </span>
            {/if}
          </div>
        </div>
      </div>

      <!-- Compact Action Row -->
      <div class="mt-2.5 flex flex-wrap items-center gap-1">
        {#if installed}
          <button
            onclick={() => handleToggle(false)}
            class="inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs font-medium transition cursor-pointer {installed.enabled
              ? 'border border-emerald-500/35 bg-emerald-500/15 text-emerald-300 hover:bg-emerald-500/25'
              : 'border border-[var(--t-border)] bg-[var(--t-elevated)] text-zinc-300 hover:bg-[var(--t-hover)]'}"
          >
            <Check class="h-3 w-3" />
            {installed.enabled ? 'Enabled' : 'Disabled'}
          </button>
          {#if !isBuiltin}
            <button
              onclick={handlePin}
              class="inline-flex h-7 items-center gap-1 rounded-md border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-xs font-medium text-zinc-200 hover:bg-[var(--t-hover)] cursor-pointer"
            >
              <Pin class="h-3 w-3" />
              {installed.pinned ? 'Unpin' : 'Pin'}
            </button>
            {#if installed.enabled && installed.required_by_count > 0}
              <button
                onclick={() => handleToggle(true)}
                class="inline-flex h-7 items-center gap-1 rounded-md border border-amber-500/30 bg-amber-500/10 px-2 text-xs font-medium text-amber-300 hover:bg-amber-500/20 cursor-pointer"
                title="Disable this mod, dependents, and newly orphaned libraries"
              >
                <ShieldAlert class="h-3 w-3" />
                Cascade Off
              </button>
            {/if}
            <button
              onclick={handleRemove}
              class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-red-500/25 bg-red-500/10 text-red-400 hover:bg-red-500/20 cursor-pointer"
              title="Remove mod from pack"
            >
              <Trash2 class="h-3 w-3" />
            </button>
          {/if}
        {:else}
          {#if sortedReleases.length > 0}
            <select
              bind:value={selectedVersion}
              title="Choose mod version to install"
              class="h-7 max-w-[140px] rounded-md border border-[var(--t-border)] bg-[var(--t-well)] px-1.5 font-mono text-[11px] text-zinc-200 focus:border-amber-500/70 focus:outline-none"
            >
              <option value="">Latest (auto)</option>
              {#each sortedReleases as rel (rel.version)}
                <option value={rel.version}>
                  v{rel.version}{rel.info_json?.factorio_version ? ` (F${rel.info_json.factorio_version})` : ''}
                </option>
              {/each}
            </select>
          {/if}
          <button
            onclick={() => handleInstall()}
            class="inline-flex h-7 items-center gap-1 rounded-md bg-amber-500 px-2.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 transition cursor-pointer"
          >
            <Download class="h-3 w-3" />
            {selectedVersion ? `Install v${selectedVersion}` : `Install to ${store.pack?.manifest.name || 'Pack'}`}
          </button>
        {/if}

        {#if !isBuiltin}
          <button
            onclick={() => loadDetail(modName, true)}
            disabled={detailLoading}
            class="ml-auto inline-flex h-7 w-7 items-center justify-center rounded-md border border-[var(--t-border)] bg-[var(--t-elevated)] text-zinc-400 hover:bg-[var(--t-hover)] hover:text-zinc-200 disabled:opacity-40 cursor-pointer"
            title="Refresh description from Mod Portal API"
          >
            <RefreshCw class="h-3 w-3 {detailLoading ? 'animate-spin' : ''}" />
          </button>
        {/if}
      </div>
    </div>

    <!-- Hairline Sub-Tabs -->
    <div class="flex shrink-0 items-center gap-0.5 border-b border-[var(--t-border)] bg-[var(--t-bg)] px-2">
      <button
        onclick={() => (subTab = 'overview')}
        class="h-8 border-b-2 px-2.5 text-xs font-medium transition cursor-pointer {subTab === 'overview'
          ? 'border-amber-400 text-zinc-100'
          : 'border-transparent text-zinc-500 hover:text-zinc-200'}"
      >
        Description
      </button>
      {#if !isBuiltin && sortedReleases.length > 0}
        <button
          onclick={() => (subTab = 'versions')}
          class="h-8 border-b-2 px-2.5 text-xs font-medium transition cursor-pointer {subTab === 'versions'
            ? 'border-amber-400 text-zinc-100'
            : 'border-transparent text-zinc-500 hover:text-zinc-200'}"
        >
          Versions <span class="font-mono text-[10px] text-zinc-500 tabular-nums">({sortedReleases.length})</span>
        </button>
      {/if}
      {#if installed}
        <button
          onclick={() => (subTab = 'deps')}
          class="h-8 border-b-2 px-2.5 text-xs font-medium transition cursor-pointer {subTab === 'deps'
            ? 'border-amber-400 text-zinc-100'
            : 'border-transparent text-zinc-500 hover:text-zinc-200'}"
        >
          Deps &amp; Rollback
        </button>
      {/if}
      {#if detail?.changelog}
        <button
          onclick={() => (subTab = 'changelog')}
          class="h-8 border-b-2 px-2.5 text-xs font-medium transition cursor-pointer {subTab === 'changelog'
            ? 'border-amber-400 text-zinc-100'
            : 'border-transparent text-zinc-500 hover:text-zinc-200'}"
        >
          Changelog
        </button>
      {/if}
    </div>

    <!-- Inspector Body -->
    <div class="flex-1 overflow-y-auto p-3">
      {#if subTab === 'overview'}
        {#if detailLoading && !detail}
          <div class="py-8 text-center text-xs text-zinc-500">Loading description...</div>
        {:else}
          {#if detail?.homepage || detail?.source_url || !isBuiltin}
            <div class="mb-2.5 flex flex-wrap gap-1">
              {#if !isBuiltin}
                <a
                  href={`https://mods.factorio.com/mod/${encodeURIComponent(modName)}`}
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1 rounded border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 py-0.5 text-[11px] text-zinc-300 hover:border-amber-500/50 hover:text-amber-300"
                >
                  Mod Portal
                  <ExternalLink class="h-2.5 w-2.5" />
                </a>
              {/if}
              {#if detail?.source_url}
                <a
                  href={detail.source_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1 rounded border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 py-0.5 text-[11px] text-zinc-300 hover:border-amber-500/50 hover:text-amber-300"
                >
                  Source
                  <ExternalLink class="h-2.5 w-2.5" />
                </a>
              {/if}
              {#if detail?.homepage && detail.homepage !== detail.source_url}
                <a
                  href={detail.homepage}
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1 rounded border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 py-0.5 text-[11px] text-zinc-300 hover:border-amber-500/50 hover:text-amber-300"
                >
                  Homepage
                  <ExternalLink class="h-2.5 w-2.5" />
                </a>
              {/if}
            </div>
          {/if}

          {#if detail?.tags && detail.tags.length > 0}
            <div class="mb-2.5 flex flex-wrap gap-1">
              {#each detail.tags as tag}
                <span class="rounded bg-[var(--t-elevated)] px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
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
            <div class="rounded-md border border-[var(--t-border)] bg-[var(--t-elevated)] p-2.5 text-xs text-zinc-400">
              {detailError}
            </div>
          {:else}
            <p class="text-xs text-zinc-500">No description available.</p>
          {/if}
        {/if}
      {:else if subTab === 'versions'}
        <div class="space-y-2 text-xs">
          <div class="flex items-center justify-between gap-2">
            <div class="inline-flex items-center rounded border border-[var(--t-border)] bg-[var(--t-well)] p-0.5">
              <button
                onclick={() => (onlyCompatibleVersions = false)}
                class="h-5 rounded px-2 text-[10px] font-medium cursor-pointer {!onlyCompatibleVersions
                  ? 'bg-[var(--t-hover)] text-amber-300'
                  : 'text-zinc-400 hover:text-zinc-200'}"
              >
                All ({sortedReleases.length})
              </button>
              {#if targetFacVer}
                <button
                  onclick={() => (onlyCompatibleVersions = true)}
                  class="h-5 rounded px-2 text-[10px] font-medium cursor-pointer {onlyCompatibleVersions
                    ? 'bg-[var(--t-hover)] text-amber-300'
                    : 'text-zinc-400 hover:text-zinc-200'}"
                >
                  Factorio {targetFacVer} ({compatibleReleaseCount})
                </button>
              {/if}
            </div>
            <span class="font-mono text-[10px] text-zinc-500">pins exact version</span>
          </div>

          {#if visibleReleases.length === 0}
            <div class="py-6 text-center text-xs text-zinc-500">
              No releases compatible with Factorio {targetFacVer}.
            </div>
          {:else}
            <div class="divide-y divide-[var(--t-divider)] rounded-md border border-[var(--t-border)] bg-[var(--t-surface)]">
              {#each visibleReleases as rel (rel.version)}
                {@const isCurrent = installed?.version === rel.version}
                {@const compat = isCompatibleFactorio(rel.info_json?.factorio_version, targetFacVer)}
                <div class="flex items-center justify-between gap-2 px-2.5 py-1.5 hover:bg-[var(--t-elevated)]">
                  <div class="min-w-0">
                    <div class="flex items-center gap-1.5">
                      <span class="font-mono text-xs font-medium text-zinc-100 tabular-nums">
                        v{rel.version}
                      </span>
                      {#if rel.info_json?.factorio_version}
                        <span
                          class="rounded px-1 font-mono text-[10px] tabular-nums {compat
                            ? 'bg-emerald-500/15 text-emerald-300'
                            : 'bg-[var(--t-hover)] text-zinc-500'}"
                        >
                          F{rel.info_json.factorio_version}
                        </span>
                      {/if}
                    </div>
                    {#if rel.released_at}
                      <div class="font-mono text-[10px] text-zinc-500 tabular-nums">
                        {fmtDate(rel.released_at)}
                      </div>
                    {/if}
                  </div>

                  {#if isCurrent}
                    <span
                      class="inline-flex h-6 shrink-0 items-center gap-1 rounded bg-emerald-500/15 px-2 text-[10px] font-semibold text-emerald-300"
                    >
                      <Check class="h-3 w-3" />
                      Current
                    </span>
                  {:else}
                    <button
                      onclick={() => handleInstall(rel.version)}
                      class="inline-flex h-6 shrink-0 items-center gap-1 rounded bg-amber-500 px-2 text-[10px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                    >
                      <Download class="h-3 w-3" />
                      {installed ? 'Switch' : 'Install'}
                    </button>
                  {/if}
                </div>
              {/each}
            </div>
          {/if}
        </div>
      {:else if subTab === 'deps'}
        {#if whyLoading}
          <div class="py-8 text-center text-xs text-zinc-500">Analyzing dependency tree...</div>
        {:else if whyData}
          <div class="space-y-3 text-xs">
            <div>
              <div class="mb-1 flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-sky-400">
                <GitBranch class="h-3 w-3" />
                Required By ({whyData.why.RequiredBy?.length ?? 0})
              </div>
              {#if whyData.why.RequiredBy && whyData.why.RequiredBy.length > 0}
                <div class="flex flex-wrap gap-1">
                  {#each whyData.why.RequiredBy as dep}
                    <button
                      onclick={() => store.inspectByName(dep)}
                      class="rounded border border-[var(--t-border)] bg-[var(--t-elevated)] px-1.5 py-0.5 font-mono text-[11px] text-zinc-200 hover:border-amber-500/50 hover:text-amber-300 cursor-pointer"
                    >
                      {dep}
                    </button>
                  {/each}
                </div>
              {:else}
                <p class="text-[11px] text-zinc-500">No enabled mod strictly requires this mod.</p>
              {/if}
            </div>

            <div>
              <div class="mb-1 text-[11px] font-semibold uppercase tracking-wider text-amber-400">
                Depends On ({whyData.why.DependsOn?.length ?? 0})
              </div>
              {#if whyData.why.DependsOn && whyData.why.DependsOn.length > 0}
                <div class="flex flex-wrap gap-1">
                  {#each whyData.why.DependsOn as d}
                    <button
                      onclick={() => store.inspectByName(d.Target)}
                      class="rounded border border-[var(--t-border)] bg-[var(--t-elevated)] px-1.5 py-0.5 font-mono text-[11px] text-zinc-300 hover:border-amber-500/50 hover:text-amber-300 cursor-pointer"
                    >
                      {d.Optional ? '? ' : ''}{d.Target}
                    </button>
                  {/each}
                </div>
              {:else}
                <p class="text-[11px] text-zinc-500">No dependencies.</p>
              {/if}
            </div>

            {#if whyData.why.Chains && whyData.why.Chains.length > 0}
              <div>
                <div class="mb-1 text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
                  Chains from Roots
                </div>
                <pre
                  class="max-h-36 overflow-auto rounded-md border border-[var(--t-border)] bg-[var(--t-well)] p-2 font-mono text-[11px] text-zinc-300"
                >{whyData.why.Chains.map((c) => c.join(' → ')).join('\n')}</pre>
              </div>
            {/if}

            <div>
              <div class="mb-1 flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-zinc-300">
                <RotateCcw class="h-3 w-3 text-amber-400" />
                Rollback Versions ({whyData.rollback?.length ?? 0})
              </div>
              {#if whyData.rollback && whyData.rollback.length > 0}
                <div class="divide-y divide-[var(--t-divider)] rounded-md border border-[var(--t-border)] bg-[var(--t-elevated)]">
                  {#each whyData.rollback as cand}
                    <div class="flex items-center justify-between gap-2 px-2.5 py-1.5">
                      <div class="min-w-0">
                        <div class="font-mono font-semibold text-zinc-100">v{cand.Version}</div>
                        <div class="truncate font-mono text-[10px] text-zinc-500">{cand.FileName}</div>
                      </div>
                      <button
                        onclick={() => handleRollback(cand.Version)}
                        class="shrink-0 rounded bg-amber-500 px-2 py-0.5 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                      >
                        Rollback
                      </button>
                    </div>
                  {/each}
                </div>
              {:else}
                <p class="text-[11px] text-zinc-500">No older versions retained in the pool.</p>
              {/if}
            </div>
          </div>
        {/if}
      {:else if subTab === 'changelog'}
        <pre
          class="whitespace-pre-wrap rounded-md border border-[var(--t-border)] bg-[var(--t-well)] p-2.5 font-mono text-[11px] leading-relaxed text-zinc-300"
        >{detail?.changelog || 'No changelog available.'}</pre>
      {/if}
    </div>
  </aside>
{/if}
