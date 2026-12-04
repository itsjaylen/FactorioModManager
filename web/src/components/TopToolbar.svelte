<script lang="ts">
  import {
    PlusSquare,
    LayoutGrid,
    Compass,
    Database,
    Settings,
    User,
  } from '@lucide/svelte';
  import { store } from '../lib/store.svelte';
  import type { NavSection } from '../lib/types';

  const ov = $derived(store.overview);

  function go(sec: NavSection) {
    store.section = sec;
    if (sec !== 'portal' && sec !== 'edit') {
      store.closeInspector();
    }
  }
</script>

<header
  class="flex h-9 shrink-0 items-center justify-between gap-2 border-b border-[#3d3842] bg-[#2b272e] px-2 select-none"
>
  <!-- Left Prism-Style Flat Toolbar Buttons -->
  <div class="flex items-center gap-0.5">
    <button
      onclick={() => (store.modal = { type: 'create-pack' })}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2.5 text-xs text-[#e5e1e8] hover:bg-[#3a3540] transition cursor-pointer"
      title="Create a new isolated Factorio modpack"
    >
      <PlusSquare class="h-3.5 w-3.5 text-[#c6bfd0]" />
      <span>Add Instance</span>
    </button>

    <span class="mx-1 h-4 w-px bg-[#3d3842]"></span>

    <button
      onclick={() => go('instances')}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2.5 text-xs transition cursor-pointer {store.section === 'instances' || store.section === 'edit'
        ? 'bg-[#3d3743] text-white'
        : 'text-[#cfc8d6] hover:bg-[#36313b] hover:text-white'}"
      title="View all modpack instances"
    >
      <LayoutGrid class="h-3.5 w-3.5 text-[#c6bfd0]" />
      <span>Instances</span>
    </button>

    <button
      onclick={() => go('portal')}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2.5 text-xs transition cursor-pointer {store.section === 'portal'
        ? 'bg-[#3d3743] text-white'
        : 'text-[#cfc8d6] hover:bg-[#36313b] hover:text-white'}"
      title="Browse Factorio Mod Portal"
    >
      <Compass class="h-3.5 w-3.5 text-[#c6bfd0]" />
      <span>Discover</span>
    </button>

    <button
      onclick={() => go('pool')}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2.5 text-xs transition cursor-pointer {store.section === 'pool'
        ? 'bg-[#3d3743] text-white'
        : 'text-[#cfc8d6] hover:bg-[#36313b] hover:text-white'}"
      title="Mod Cache Pool, Thumbnails & SQLite Cache"
    >
      <Database class="h-3.5 w-3.5 text-[#c6bfd0]" />
      <span>Pool &amp; Folders</span>
    </button>

    <button
      onclick={() => go('config')}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2.5 text-xs transition cursor-pointer {store.section === 'config'
        ? 'bg-[#3d3743] text-white'
        : 'text-[#cfc8d6] hover:bg-[#36313b] hover:text-white'}"
      title="FMM Settings & NixOS Configuration"
    >
      <Settings class="h-3.5 w-3.5 text-[#c6bfd0]" />
      <span>Settings</span>
    </button>
  </div>

  <!-- Right Account / Runtime Indicator (Prism top-right style) -->
  <div class="flex items-center gap-2">
    {#if ov?.factorio_running}
      <span
        class="inline-flex items-center gap-1.5 rounded-[3px] bg-[#86d156]/15 px-2 py-0.5 font-mono text-[11px] text-[#9be06c]"
        title={`Factorio is running (PID ${ov.factorio_pid})`}
      >
        <span class="h-1.5 w-1.5 rounded-full bg-[#86d156] animate-pulse"></span>
        Running
      </span>
    {/if}

    <button
      onclick={() => go('config')}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2 text-xs text-[#cfc8d6] hover:bg-[#36313b] hover:text-white transition cursor-pointer"
      title={ov?.username ? `Factorio Portal account: ${ov.username} (${ov.credentials_src})` : 'Factorio credentials not configured'}
    >
      <span
        class="flex h-4 w-4 items-center justify-center rounded-[2px] bg-[#e69b35] font-mono text-[9px] font-black text-[#1a161c]"
      >
        <User class="h-3 w-3" />
      </span>
      <span class="font-mono text-[11px]">{ov?.username || 'offline'}</span>
    </button>
  </div>
</header>
