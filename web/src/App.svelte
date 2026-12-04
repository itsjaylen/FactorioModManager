<script lang="ts">
  import { onMount } from 'svelte';
  import { Plus, Loader2 } from '@lucide/svelte';
  import { store } from './lib/store.svelte';
  import LeftRail from './components/LeftRail.svelte';
  import PackSidebar from './components/PackSidebar.svelte';
  import PackHeader from './components/PackHeader.svelte';
  import ModsView from './components/ModsView.svelte';
  import DepsGraphView from './components/DepsGraphView.svelte';
  import SnapshotsView from './components/SnapshotsView.svelte';
  import SettingsView from './components/SettingsView.svelte';
  import HealthView from './components/HealthView.svelte';
  import PortalView from './components/PortalView.svelte';
  import PoolView from './components/PoolView.svelte';
  import ConfigView from './components/ConfigView.svelte';
  import ModInspector from './components/ModInspector.svelte';
  import PackOverviewPanel from './components/PackOverviewPanel.svelte';
  import Modals from './components/Modals.svelte';
  import ToastStack from './components/ToastStack.svelte';

  const jobPct = $derived(
    store.job.total > 0 ? Math.min(100, Math.round((store.job.done / store.job.total) * 100)) : 0
  );

  function applyZoom(pct: number) {
    const clamped = Math.min(130, Math.max(75, pct));
    document.documentElement.style.fontSize = `${(16 * clamped) / 100}px`;
    try {
      localStorage.setItem('fmm_ui_zoom', String(clamped));
    } catch {
      // ignore storage failures
    }
  }

  function handleZoomKey(e: KeyboardEvent) {
    if (!e.ctrlKey && !e.metaKey) return;
    const cur = Number(localStorage.getItem('fmm_ui_zoom') || '100') || 100;
    if (e.key === '=' || e.key === '+') {
      e.preventDefault();
      applyZoom(cur + 5);
    } else if (e.key === '-' || e.key === '_') {
      e.preventDefault();
      applyZoom(cur - 5);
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
      const saved = Number(localStorage.getItem('fmm_ui_zoom') || '0');
      const target = saved >= 75 && saved <= 130 ? saved : cfgScale;
      if (target !== 100) {
        document.documentElement.style.fontSize = `${(16 * target) / 100}px`;
      }
    }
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

<svelte:window onkeydown={handleZoomKey} />

<div class="flex h-full w-full overflow-hidden bg-[#111318] text-zinc-100">
  <!-- Modrinth-style Left Global Rail -->
  <LeftRail />

  <!-- Quick Pack Switcher Sidebar (visible when on Modpacks section) -->
  {#if store.section === 'packs'}
    <PackSidebar />
  {/if}

  <!-- Main Workspace Column -->
  <div class="flex min-w-0 flex-1 flex-col overflow-hidden">
    <!-- Global Live SSE Progress Bar -->
    {#if store.job.busy}
      <div
        class="flex shrink-0 items-center gap-3 border-b border-amber-500/40 bg-gradient-to-r from-amber-500/15 via-[#181c26] to-sky-500/10 px-5 py-2 text-xs"
      >
        <Loader2 class="h-3.5 w-3.5 shrink-0 animate-spin text-amber-400" />
        <strong class="truncate text-zinc-100">{store.job.label || 'Working...'}</strong>
        <div class="h-1.5 w-52 shrink-0 overflow-hidden rounded-full bg-zinc-900 ring-1 ring-zinc-800">
          {#if store.job.total > 0}
            <div
              class="h-full rounded-full bg-amber-400 transition-all duration-150"
              style={`width: ${jobPct}%`}
            ></div>
          {:else}
            <div class="h-full w-1/3 animate-pulse rounded-full bg-amber-400"></div>
          {/if}
        </div>
        <span class="truncate font-mono text-[11px] text-zinc-400">
          {#if store.job.total > 0}
            {store.job.done}/{store.job.total} ({jobPct}%) {store.job.item}
          {:else}
            {store.job.item}
          {/if}
        </span>
      </div>
    {/if}

    <!-- Content + Shared Right Inspector -->
    <div class="flex min-h-0 flex-1 overflow-hidden">
      <main class="flex min-w-0 flex-1 flex-col overflow-hidden">
        {#if store.section === 'packs'}
          {#if store.pack}
            <PackHeader />
            <div class="min-h-0 flex-1 overflow-hidden">
              {#if store.packTab === 'mods'}
                <ModsView />
              {:else if store.packTab === 'deps'}
                <DepsGraphView />
              {:else if store.packTab === 'snaps'}
                <SnapshotsView />
              {:else if store.packTab === 'settings'}
                <SettingsView />
              {:else if store.packTab === 'health'}
                <HealthView />
              {/if}
            </div>
          {:else}
            <div class="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center">
              <div
                class="flex h-14 w-14 items-center justify-center rounded-2xl bg-amber-500/15 text-xl font-black text-amber-400 ring-1 ring-amber-500/30"
              >
                FMM
              </div>
              <h2 class="text-lg font-bold text-zinc-100">Welcome to Factorio ModPack Manager</h2>
              <p class="max-w-sm text-xs text-zinc-400">
                Select a modpack on the left or create a new isolated modpack to get started.
              </p>
              <button
                onclick={() => (store.modal = { type: 'create-pack' })}
                class="mt-1 inline-flex items-center gap-1.5 rounded-xl bg-amber-500 px-4 py-2 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
              >
                <Plus class="h-4 w-4" />
                Create Modpack
              </button>
            </div>
          {/if}
        {:else if store.section === 'portal'}
          <PortalView />
        {:else if store.section === 'pool'}
          <PoolView />
        {:else if store.section === 'config'}
          <ConfigView />
        {/if}
      </main>

      <!-- Shared Right-Hand Master-Detail Inspector or Pack Overview Panel -->
      {#if store.inspector && (store.section === 'portal' || (store.section === 'packs' && store.packTab === 'mods'))}
        <ModInspector />
      {:else if store.section === 'packs' && store.packTab === 'mods' && store.pack}
        <PackOverviewPanel />
      {/if}
    </div>
  </div>
</div>

<Modals />
<ToastStack />
