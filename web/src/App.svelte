<script lang="ts">
  import { onMount } from 'svelte';
  import { Loader2 } from '@lucide/svelte';
  import { fmtBytes } from './lib/format';
  import { applyTheme } from './lib/theme';
  import { store } from './lib/store.svelte';
  import TopToolbar from './components/TopToolbar.svelte';
  import InstancesView from './components/InstancesView.svelte';
  import EditInstanceView from './components/EditInstanceView.svelte';
  import PortalView from './components/PortalView.svelte';
  import PoolView from './components/PoolView.svelte';
  import ConfigView from './components/ConfigView.svelte';
  import ModInspector from './components/ModInspector.svelte';
  import Modals from './components/Modals.svelte';
  import ToastStack from './components/ToastStack.svelte';

  const ov = $derived(store.overview);
  const poolBytes = $derived((ov?.pool?.TotalBytes ?? 0) + (ov?.pool?.BlobBytes ?? 0));
  const jobPct = $derived(
    store.job.total > 0 ? Math.min(100, Math.round((store.job.done / store.job.total) * 100)) : 0
  );

  let currentZoom = 100;

  function applyZoom(pct: number) {
    const clamped = Math.min(130, Math.max(75, pct));
    currentZoom = clamped;
    document.documentElement.style.fontSize = `${(16 * clamped) / 100}px`;
    try {
      localStorage.setItem('fmm_ui_zoom', String(clamped));
    } catch {
      // ignore storage failures
    }
  }

  function handleGlobalKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && store.inspector && !store.modal) {
      store.closeInspector();
      return;
    }
    if (!e.ctrlKey && !e.metaKey) return;
    if (e.key === '=' || e.key === '+') {
      e.preventDefault();
      applyZoom(currentZoom + 5);
    } else if (e.key === '-' || e.key === '_') {
      e.preventDefault();
      applyZoom(currentZoom - 5);
    } else if (e.key === '0') {
      e.preventDefault();
      applyZoom(100);
    }
  }

  let zoomInitialized = false;
  $effect(() => {
    const cfgScale = store.overview?.web?.ui_scale;
    if (!zoomInitialized && cfgScale) {
      zoomInitialized = true;
      let saved = 0;
      try {
        saved = Number(localStorage.getItem('fmm_ui_zoom') || '0');
      } catch {
        saved = 0;
      }
      const target = saved >= 75 && saved <= 130 ? saved : cfgScale;
      currentZoom = target;
      if (target !== 100) {
        document.documentElement.style.fontSize = `${(16 * target) / 100}px`;
      }
    }
  });

  $effect(() => {
    if (store.themeOverride) {
      applyTheme(store.themeOverride.theme, store.themeOverride.colors);
      return;
    }
    const webCfg = store.overview?.web;
    if (!webCfg) return;
    applyTheme(webCfg.theme, webCfg.theme_colors);
  });

  onMount(() => {
    const stopSSE = store.startSSE();
    void store.refreshAll();
    const timer = setInterval(() => void store.refreshOverview(), 15000);
    return () => {
      stopSSE();
      clearInterval(timer);
    };
  });
</script>

<svelte:window onkeydown={handleGlobalKey} />

<div class="flex h-full w-full flex-col overflow-hidden bg-[var(--t-bg)] text-[var(--t-text)]">
  <!-- Prism Top Toolbar -->
  <TopToolbar />

  <!-- Main Workspace + On-Demand Right Inspector -->
  <div class="flex min-h-0 flex-1 overflow-hidden">
    <main class="flex min-w-0 flex-1 flex-col overflow-hidden">
      {#if store.section === 'instances'}
        <InstancesView />
      {:else if store.section === 'edit'}
        <EditInstanceView />
      {:else if store.section === 'portal'}
        <PortalView />
      {:else if store.section === 'pool'}
        <PoolView />
      {:else if store.section === 'config'}
        <ConfigView />
      {/if}
    </main>

    {#if store.inspector && (store.section === 'portal' || (store.section === 'edit' && store.packTab === 'mods'))}
      <ModInspector />
    {/if}
  </div>

  <!-- Compact Prism Bottom Status Bar (shows live job progress when busy) -->
  <footer
    class="flex h-6 shrink-0 items-center justify-between gap-3 border-t border-[var(--t-border)] bg-[var(--t-surface)] px-2.5 font-mono text-[10px] text-[var(--t-muted)] select-none"
  >
    {#if store.job.busy}
      <div class="flex min-w-0 flex-1 items-center gap-2">
        <Loader2 class="h-3 w-3 shrink-0 animate-spin text-[var(--t-accent)]" />
        <span class="truncate text-[var(--t-text)]">{store.job.label || 'Working...'}</span>
        <div class="h-1.5 w-36 shrink-0 overflow-hidden rounded-[2px] bg-[var(--t-well)]">
          {#if store.job.total > 0}
            <div class="h-full bg-[var(--t-accent)] transition-all duration-150" style={`width: ${jobPct}%`}></div>
          {:else}
            <div class="h-full w-1/3 animate-pulse bg-[var(--t-accent)]"></div>
          {/if}
        </div>
        <span class="truncate tabular-nums">
          {#if store.job.total > 0}
            {store.job.done}/{store.job.total} ({jobPct}%) {store.job.item}
          {:else}
            {store.job.item}
          {/if}
        </span>
      </div>
    {:else}
      <div class="truncate tabular-nums">
        {#if store.pack}
          {store.pack.manifest.name} · Factorio {store.pack.manifest.factorio_version} · {(store.pack.mods || []).filter((m) => m.enabled).length}/{(store.pack.mods || []).length} mods
        {:else}
          {ov?.packs?.length ?? 0} instance(s)
        {/if}
      </div>
    {/if}

    <div class="hidden shrink-0 items-center gap-3 tabular-nums sm:flex">
      <span>Pool: {fmtBytes(poolBytes)} (saved {fmtBytes(ov?.pool?.SavedBytes)})</span>
      <span>Catalog: {(ov?.cache?.CatalogCount ?? 0).toLocaleString()}</span>
      <span>{ov?.link_mode || 'auto'}</span>
    </div>
  </footer>
</div>

<Modals />
<ToastStack />
