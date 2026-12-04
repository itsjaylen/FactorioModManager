<script lang="ts">
  import {
    Star,
    Play,
    ChevronDown,
    ArrowUpCircle,
    Camera,
    Copy,
    HardDrive,
    Trash2,
    AlertTriangle,
    Boxes,
    GitFork,
    History,
    Sliders,
    HeartPulse,
  } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';
  import type { PackTab } from '../lib/types';

  const pk = $derived(store.pack);
  const mf = $derived(pk?.manifest);
  const defaultVia = $derived((store.overview?.config?.launch_wrapper || '').trim() || 'auto');
  let launchMenuOpen = $state(false);
  let launchMenuEl = $state<HTMLDivElement | null>(null);

  $effect(() => {
    if (!launchMenuOpen) return;
    const onDocClick = (ev: MouseEvent) => {
      if (launchMenuEl && !launchMenuEl.contains(ev.target as Node)) {
        launchMenuOpen = false;
      }
    };
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') launchMenuOpen = false;
    };
    document.addEventListener('mousedown', onDocClick);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDocClick);
      document.removeEventListener('keydown', onKey);
    };
  });
  const enabledCount = $derived((pk?.mods || []).filter((m) => m.enabled).length);
  const totalMods = $derived((pk?.mods || []).length);
  const issueCount = $derived(pk?.health?.issues?.length ?? 0);
  const hasErrors = $derived((pk?.health?.issues || []).some((i) => i.severity === 'error'));
  const strayCount = $derived(pk?.stray_libs?.length ?? 0);
  const snapsPresetsCount = $derived((pk?.snapshots?.length ?? 0) + (pk?.presets?.length ?? 0));
  const settingsCount = $derived(pk?.settings?.length ?? 0);

  const tabs: Array<{ id: PackTab; label: string; icon: typeof Boxes }> = [
    { id: 'mods', label: 'Mods', icon: Boxes },
    { id: 'deps', label: 'Deps Graph', icon: GitFork },
    { id: 'snaps', label: 'Snapshots & Presets', icon: History },
    { id: 'settings', label: 'Settings', icon: Sliders },
    { id: 'health', label: 'Health & Crash Log', icon: HeartPulse },
  ];

  async function handleActivate() {
    if (!mf) return;
    try {
      await api.activatePack(mf.id);
      store.notify(`Activated "${mf.name}".`, 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleLaunch(via?: string) {
    if (!mf) return;
    launchMenuOpen = false;
    try {
      const res = await api.launchPack(mf.id, via);
      const viaText = res.via ? ` via ${res.via}` : '';
      store.notify(`Launched Factorio (PID ${res.pid}${viaText}).`, 'success');
      setTimeout(() => void store.refreshOverview(), 1500);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  function handleSnapshot() {
    if (!mf) return;
    store.modal = { type: 'create-snapshot' };
  }

  function handleClone() {
    if (!mf) return;
    store.modal = { type: 'clone-pack' };
  }

  async function handleToggleIsolated() {
    if (!mf || !pk) return;
    const next = !pk.isolated_saves;
    try {
      await api.setIsolatedSaves(mf.id, next);
      store.notify(`Isolated saves ${next ? 'enabled' : 'disabled'} for ${mf.name}.`, 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleDelete() {
    if (!mf) return;
    if (!confirm(`Permanently delete modpack "${mf.name}"? (Cached zips remain in the pool.)`)) return;
    try {
      await api.deletePack(mf.id);
      store.notify(`Deleted modpack "${mf.name}".`, 'success');
      store.selectedPackId = null;
      store.closeInspector();
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

{#if pk && mf}
  <header class="shrink-0 border-b border-zinc-800/80 bg-[#151821] px-5 pt-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <h1 class="truncate text-lg font-bold tracking-tight text-zinc-50">
            {mf.name}
          </h1>
          {#if pk.is_active}
            <span
              class="inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-amber-300 ring-1 ring-amber-500/35"
            >
              <Star class="h-3 w-3 fill-amber-400 text-amber-400" />
              Active
            </span>
          {/if}
          <span
            class="rounded-full bg-sky-500/10 px-2.5 py-0.5 font-mono text-[11px] font-medium text-sky-300 ring-1 ring-sky-500/30"
          >
            Factorio {mf.factorio_version}
          </span>
          {#if pk.isolated_saves}
            <span
              class="inline-flex items-center gap-1 rounded-full bg-purple-500/15 px-2.5 py-0.5 text-[11px] font-medium text-purple-300 ring-1 ring-purple-500/30"
            >
              <HardDrive class="h-3 w-3" />
              Isolated Saves
            </span>
          {/if}
        </div>

        <div class="mt-1 flex flex-wrap items-center gap-3 text-xs text-zinc-400">
          <span>
            <strong class="text-zinc-200">{enabledCount}</strong>/{totalMods} enabled
          </span>
          <span>•</span>
          <span>
            Roots {pk.dep_summary.roots} • Standalone {pk.dep_summary.standalone} • Shared Libs {pk.dep_summary.shared}
          </span>
          {#if mf.description}
            <span>•</span>
            <span class="truncate text-zinc-400">{mf.description}</span>
          {/if}
        </div>
      </div>

      <!-- Primary Pack Actions -->
      <div class="flex flex-wrap items-center gap-1.5">
        <div class="relative inline-flex" bind:this={launchMenuEl}>
          <button
            onclick={() => handleLaunch()}
            class="inline-flex items-center gap-1.5 rounded-l-lg bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-emerald-400 transition cursor-pointer shadow-sm shadow-emerald-500/20"
            title={`Launch Factorio (${defaultVia})`}
          >
            <Play class="h-3.5 w-3.5 fill-current" />
            Play
          </button>
          <button
            onclick={() => (launchMenuOpen = !launchMenuOpen)}
            aria-label="Choose launch method"
            aria-expanded={launchMenuOpen}
            class="inline-flex items-center rounded-r-lg border-l border-emerald-600/60 bg-emerald-500 px-1.5 py-1.5 text-zinc-950 hover:bg-emerald-400 transition cursor-pointer shadow-sm shadow-emerald-500/20"
            title="Choose launch method (Auto, Steam, Direct)"
          >
            <ChevronDown class="h-3.5 w-3.5" />
          </button>

          {#if launchMenuOpen}
            <div
              class="absolute right-0 top-full z-40 mt-1.5 w-64 rounded-xl border border-zinc-700/90 bg-[#151922] p-1.5 shadow-xl shadow-black/50"
            >
              <button
                onclick={() => handleLaunch('auto')}
                class="flex w-full flex-col rounded-lg px-2.5 py-2 text-left hover:bg-zinc-800/90 transition cursor-pointer"
              >
                <div class="flex items-center justify-between gap-2 text-xs font-semibold text-zinc-100">
                  <span>Auto (steam-run on NixOS)</span>
                  {#if defaultVia === 'auto'}
                    <span class="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">default</span>
                  {/if}
                </div>
                <span class="mt-0.5 text-[11px] text-zinc-400">Instant launch with FHS libs, no Steam popup</span>
              </button>
              <button
                onclick={() => handleLaunch('steam')}
                class="flex w-full flex-col rounded-lg px-2.5 py-2 text-left hover:bg-zinc-800/90 transition cursor-pointer"
              >
                <div class="flex items-center justify-between gap-2 text-xs font-semibold text-zinc-100">
                  <span>Launch via Steam</span>
                  {#if defaultVia === 'steam'}
                    <span class="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">default</span>
                  {/if}
                </div>
                <span class="mt-0.5 text-[11px] text-zinc-400">Steam Overlay, Cloud sync &amp; Steam launch options</span>
              </button>
              <button
                onclick={() => handleLaunch('direct')}
                class="flex w-full flex-col rounded-lg px-2.5 py-2 text-left hover:bg-zinc-800/90 transition cursor-pointer"
              >
                <div class="flex items-center justify-between gap-2 text-xs font-semibold text-zinc-100">
                  <span>Launch Direct</span>
                  {#if defaultVia === 'direct' || defaultVia === 'none'}
                    <span class="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">default</span>
                  {/if}
                </div>
                <span class="mt-0.5 text-[11px] text-zinc-400">Native Factorio binary directly (no wrapper)</span>
              </button>
            </div>
          {/if}
        </div>
        <button
          onclick={handleActivate}
          disabled={pk.is_active}
          class="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700/80 bg-zinc-800/80 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-700/80 disabled:opacity-40 disabled:cursor-not-allowed transition cursor-pointer"
        >
          <Star class="h-3.5 w-3.5" />
          Activate
        </button>
        <button
          onclick={() => store.openUpdatesModal()}
          class="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700/80 bg-zinc-800/80 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-700/80 transition cursor-pointer"
        >
          <ArrowUpCircle class="h-3.5 w-3.5 text-amber-400" />
          Updates
        </button>
        <button
          onclick={handleSnapshot}
          class="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700/80 bg-zinc-800/80 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-700/80 transition cursor-pointer"
          title="Create Copy-on-Write Snapshot"
        >
          <Camera class="h-3.5 w-3.5" />
          Snapshot
        </button>
        <button
          onclick={handleClone}
          class="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700/80 bg-zinc-800/80 px-2.5 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-700/80 transition cursor-pointer"
          title="Clone Modpack"
        >
          <Copy class="h-3.5 w-3.5" />
        </button>
        <button
          onclick={handleToggleIsolated}
          class="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700/80 bg-zinc-800/80 px-2.5 py-1.5 text-xs font-medium hover:bg-zinc-700/80 transition cursor-pointer {pk.isolated_saves
            ? 'text-purple-300 border-purple-500/40'
            : 'text-zinc-300'}"
          title="Toggle Steam Cloud-safe Isolated Saves"
        >
          <HardDrive class="h-3.5 w-3.5" />
        </button>
        <button
          onclick={handleDelete}
          class="inline-flex items-center gap-1 rounded-lg border border-red-500/30 bg-red-500/10 px-2 py-1.5 text-xs font-medium text-red-400 hover:bg-red-500/20 transition cursor-pointer"
          title="Delete Modpack"
        >
          <Trash2 class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    {#if pk.warnings && pk.warnings.length > 0}
      <div
        class="mt-3 flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-1.5 text-xs text-amber-300"
      >
        <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
        <span class="truncate">{pk.warnings.join(' • ')}</span>
      </div>
    {/if}

    <!-- 5 Pack Tabs -->
    <nav class="mt-3 flex items-center gap-1 overflow-x-auto">
      {#each tabs as tab}
        {@const active = store.packTab === tab.id}
        {@const Icon = tab.icon}
        <button
          onclick={() => {
            store.packTab = tab.id;
            if (tab.id !== 'mods') store.closeInspector();
          }}
          class="inline-flex items-center gap-1.5 border-b-2 px-3 py-2 text-xs font-semibold transition cursor-pointer whitespace-nowrap {active
            ? 'border-amber-400 text-amber-300'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'}"
        >
          <Icon class="h-3.5 w-3.5" />
          {tab.label}
          {#if tab.id === 'mods'}
            <span class="rounded-full bg-zinc-800 px-1.5 py-0.2 text-[10px] text-zinc-300">
              {totalMods}
            </span>
          {:else if tab.id === 'deps' && strayCount > 0}
            <span class="rounded-full bg-red-500/20 px-1.5 py-0.2 text-[10px] text-red-300">
              {strayCount} stray
            </span>
          {:else if tab.id === 'snaps'}
            <span class="rounded-full bg-zinc-800 px-1.5 py-0.2 text-[10px] text-zinc-300">
              {snapsPresetsCount}
            </span>
          {:else if tab.id === 'settings'}
            <span class="rounded-full bg-zinc-800 px-1.5 py-0.2 text-[10px] text-zinc-300">
              {settingsCount}
            </span>
          {:else if tab.id === 'health' && issueCount > 0}
            <span
              class="rounded-full px-1.5 py-0.2 text-[10px] {hasErrors
                ? 'bg-red-500/20 text-red-300'
                : 'bg-amber-500/20 text-amber-300'}"
            >
              {issueCount}
            </span>
          {/if}
        </button>
      {/each}
    </nav>
  </header>
{/if}
