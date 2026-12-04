<script lang="ts">
  import {
    Cog,
    Compass,
    Database,
    FolderKanban,
    AlertTriangle,
  } from '@lucide/svelte';
  import { store } from '../lib/store.svelte';
  import type { NavSection } from '../lib/types';

  const navItems: Array<{ id: NavSection; label: string; icon: typeof FolderKanban }> = [
    { id: 'packs', label: 'Modpacks', icon: FolderKanban },
    { id: 'portal', label: 'Discover Portal', icon: Compass },
    { id: 'pool', label: 'Pool & Storage', icon: Database },
    { id: 'config', label: 'Config', icon: Cog },
  ];

  function selectSection(id: NavSection) {
    store.section = id;
    if (id === 'pool' || id === 'config') {
      store.closeInspector();
    }
  }
</script>

<aside
  class="flex h-full w-16 shrink-0 flex-col items-center border-r border-zinc-800/80 bg-[#0d0f14] py-3 select-none"
>
  <!-- FMM Brand Emblem -->
  <button
    onclick={() => selectSection('packs')}
    class="mb-5 flex h-10 w-10 items-center justify-center rounded-xl bg-gradient-to-br from-amber-400 to-orange-500 text-zinc-950 font-black text-sm shadow-lg shadow-orange-500/20 hover:brightness-110 transition cursor-pointer"
    title="Factorio ModPack Manager (FMM)"
  >
    FMM
  </button>

  <!-- Primary Rail Navigation -->
  <nav class="flex flex-1 flex-col items-center gap-2">
    {#each navItems as item}
      {@const active = store.section === item.id}
      {@const Icon = item.icon}
      <button
        onclick={() => selectSection(item.id)}
        title={item.label}
        class="group relative flex h-11 w-11 items-center justify-center rounded-xl transition cursor-pointer {active
          ? 'bg-amber-500/15 text-amber-400 ring-1 ring-amber-500/40'
          : 'text-zinc-400 hover:bg-zinc-800/70 hover:text-zinc-100'}"
      >
        {#if active}
          <span class="absolute -left-2.5 h-5 w-1 rounded-r-full bg-amber-400"></span>
        {/if}
        <Icon class="h-5 w-5" />
      </button>
    {/each}
  </nav>

  <!-- Bottom Status: Factorio Running / Version -->
  <div class="flex flex-col items-center gap-2 pt-2">
    {#if store.overview?.factorio_running}
      <div
        title={`Factorio is running (PID ${store.overview.factorio_pid}). Restart Factorio after toggling mods.`}
        class="flex h-9 w-9 items-center justify-center rounded-xl bg-amber-500/15 text-amber-400 ring-1 ring-amber-500/40 animate-pulse"
      >
        <AlertTriangle class="h-4 w-4" />
      </div>
    {/if}
    <span
      class="rounded-md bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-zinc-400 border border-zinc-800"
      title="Default Factorio version"
    >
      v{store.overview?.factorio_version || '2.0'}
    </span>
  </div>
</aside>
