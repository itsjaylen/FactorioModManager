<script lang="ts">
  import {
    ArrowLeft,
    Boxes,
    GitFork,
    History,
    Sliders,
    HeartPulse,
    Play,
    ChevronDown,
    Star,
    ArrowUpCircle,
  } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';
  import type { PackTab } from '../lib/types';
  import ModsView from './ModsView.svelte';
  import DepsGraphView from './DepsGraphView.svelte';
  import SnapshotsView from './SnapshotsView.svelte';
  import SettingsView from './SettingsView.svelte';
  import HealthView from './HealthView.svelte';

  const pk = $derived(store.pack);
  const mf = $derived(pk?.manifest);
  const totalMods = $derived((pk?.mods || []).length);
  const enabledMods = $derived((pk?.mods || []).filter((m) => m.enabled).length);
  const strayCount = $derived(pk?.stray_libs?.length ?? 0);
  const snapsPresetsCount = $derived((pk?.snapshots?.length ?? 0) + (pk?.presets?.length ?? 0));
  const settingsCount = $derived(pk?.settings?.length ?? 0);
  const issueCount = $derived(pk?.health?.issues?.length ?? 0);
  const hasErrors = $derived((pk?.health?.issues || []).some((i) => i.severity === 'error'));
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

  const navItems: Array<{ id: PackTab; label: string; icon: typeof Boxes }> = [
    { id: 'mods', label: 'Mods', icon: Boxes },
    { id: 'deps', label: 'Deps Graph', icon: GitFork },
    { id: 'snaps', label: 'Snapshots', icon: History },
    { id: 'settings', label: 'Mod Settings', icon: Sliders },
    { id: 'health', label: 'Health & Log', icon: HeartPulse },
  ];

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
</script>

{#if pk && mf}
  <div class="flex h-full min-h-0 flex-1 overflow-hidden bg-[#221f24]">
    <!-- Prism "Edit Instance" Left Category Sidebar -->
    <aside
      class="flex h-full w-[176px] shrink-0 flex-col border-r border-[#3d3842] bg-[#2b272e] select-none"
    >
      <div class="border-b border-[#3d3842] p-2">
        <button
          onclick={() => {
            store.closeInspector();
            store.section = 'instances';
          }}
          class="mb-1.5 inline-flex h-6 items-center gap-1 rounded-[3px] px-1.5 text-[11px] text-[#b7b0be] hover:bg-[#3a3440] hover:text-white cursor-pointer"
        >
          <ArrowLeft class="h-3 w-3" />
          Back to Instances
        </button>
        <div class="flex items-center gap-1.5 px-1.5">
          {#if pk.is_active}
            <Star class="h-3 w-3 shrink-0 fill-[#e69b35] text-[#e69b35]" />
          {/if}
          <span class="truncate font-mono text-xs font-semibold text-[#f0ecf4]" title={mf.name}>
            {mf.name}
          </span>
        </div>
        <div class="mt-0.5 px-1.5 font-mono text-[10px] text-[#9b93a3] tabular-nums">
          v{mf.factorio_version} · {enabledMods}/{totalMods} on
        </div>
      </div>

      <!-- Vertical Category List -->
      <nav class="flex-1 space-y-0.5 p-1.5">
        {#each navItems as item}
          {@const active = store.packTab === item.id}
          {@const Icon = item.icon}
          <button
            onclick={() => {
              store.packTab = item.id;
              if (item.id !== 'mods') store.closeInspector();
            }}
            class="flex h-7 w-full items-center justify-between rounded-[3px] px-2 text-xs transition cursor-pointer {active
              ? 'bg-[#86d156] font-semibold text-[#161418]'
              : 'text-[#d8d2de] hover:bg-[#38323e]'}"
          >
            <span class="flex items-center gap-2 truncate">
              <Icon class="h-3.5 w-3.5 shrink-0 {active ? 'text-[#161418]' : 'text-[#a9a2b0]'}" />
              <span class="truncate">{item.label}</span>
            </span>
            {#if item.id === 'mods'}
              <span class="font-mono text-[10px] tabular-nums {active ? 'text-[#161418]/80' : 'text-[#8d8595]'}">
                {totalMods}
              </span>
            {:else if item.id === 'deps' && strayCount > 0}
              <span class="rounded-[2px] px-1 font-mono text-[10px] tabular-nums {active ? 'bg-black/20 text-[#161418]' : 'bg-red-500/20 text-red-300'}">
                {strayCount}
              </span>
            {:else if item.id === 'snaps' && snapsPresetsCount > 0}
              <span class="font-mono text-[10px] tabular-nums {active ? 'text-[#161418]/80' : 'text-[#8d8595]'}">
                {snapsPresetsCount}
              </span>
            {:else if item.id === 'settings' && settingsCount > 0}
              <span class="font-mono text-[10px] tabular-nums {active ? 'text-[#161418]/80' : 'text-[#8d8595]'}">
                {settingsCount}
              </span>
            {:else if item.id === 'health' && issueCount > 0}
              <span
                class="rounded-[2px] px-1 font-mono text-[10px] tabular-nums {active
                  ? 'bg-black/20 text-[#161418]'
                  : hasErrors
                    ? 'bg-red-500/25 text-red-300'
                    : 'bg-amber-500/25 text-amber-300'}"
              >
                {issueCount}
              </span>
            {/if}
          </button>
        {/each}
      </nav>

      <!-- Bottom Quick Actions (Updates + Split Launch) -->
      <div class="space-y-1 border-t border-[#3d3842] p-2">
        <button
          onclick={() => store.openUpdatesModal()}
          class="flex h-7 w-full items-center justify-center gap-1.5 rounded-[3px] border border-[#4a4351] bg-[#332e38] text-xs text-[#e5e1e8] hover:bg-[#3f3946] cursor-pointer"
        >
          <ArrowUpCircle class="h-3.5 w-3.5 text-[#e69b35]" />
          Check Updates
        </button>

        <div class="relative flex" bind:this={launchMenuEl}>
          <button
            onclick={() => handleLaunch()}
            class="flex h-7 flex-1 items-center justify-center gap-1.5 rounded-l-[3px] bg-[#86d156] text-xs font-semibold text-[#161418] hover:bg-[#96dc68] cursor-pointer"
            title={`Launch Factorio (${defaultVia})`}
          >
            <Play class="h-3 w-3 fill-current" />
            Launch
          </button>
          <button
            onclick={() => (launchMenuOpen = !launchMenuOpen)}
            aria-label="Choose launch method"
            class="flex h-7 w-6 shrink-0 items-center justify-center rounded-r-[3px] border-l border-[#5fa336] bg-[#86d156] text-[#161418] hover:bg-[#96dc68] cursor-pointer"
            title="Auto / Steam / Direct"
          >
            <ChevronDown class="h-3 w-3" />
          </button>

          {#if launchMenuOpen}
            <div
              class="absolute bottom-full left-0 right-0 z-40 mb-1 rounded-[4px] border border-[#4a4351] bg-[#242027] p-1 shadow-xl"
            >
              <button
                onclick={() => handleLaunch('auto')}
                class="flex w-full items-center justify-between rounded-[3px] px-2 py-1 text-left text-[11px] text-[#ece8f0] hover:bg-[#36313b] cursor-pointer"
              >
                <span>Auto (steam-run)</span>
                {#if defaultVia === 'auto'}<span class="text-[9px] text-[#86d156]">●</span>{/if}
              </button>
              <button
                onclick={() => handleLaunch('steam')}
                class="flex w-full items-center justify-between rounded-[3px] px-2 py-1 text-left text-[11px] text-[#ece8f0] hover:bg-[#36313b] cursor-pointer"
              >
                <span>Via Steam</span>
                {#if defaultVia === 'steam'}<span class="text-[9px] text-[#86d156]">●</span>{/if}
              </button>
              <button
                onclick={() => handleLaunch('direct')}
                class="flex w-full items-center justify-between rounded-[3px] px-2 py-1 text-left text-[11px] text-[#ece8f0] hover:bg-[#36313b] cursor-pointer"
              >
                <span>Direct</span>
                {#if defaultVia === 'direct' || defaultVia === 'none'}<span class="text-[9px] text-[#86d156]">●</span>{/if}
              </button>
            </div>
          {/if}
        </div>
      </div>
    </aside>

    <!-- Main Editor Content -->
    <div class="min-w-0 flex-1 overflow-hidden">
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
  </div>
{/if}
