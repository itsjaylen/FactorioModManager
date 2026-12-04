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
  class="flex h-9 shrink-0 items-center justify-between gap-2 border-b border-[var(--t-border)] bg-[var(--t-surface)] px-2 select-none"
>
  <!-- Left Prism-Style Flat Toolbar Buttons -->
  <div class="flex items-center gap-0.5">
    <button
      onclick={() => (store.modal = { type: 'create-pack' })}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2.5 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
      title="Create a new isolated Factorio modpack"
    >
      <PlusSquare class="h-3.5 w-3.5 text-[var(--t-muted)]" />
      <span>Add Instance</span>
    </button>

    <span class="mx-1 h-4 w-px bg-[var(--t-border)]"></span>

    <button
      onclick={() => go('instances')}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2.5 text-xs transition cursor-pointer {store.section === 'instances' || store.section === 'edit'
        ? 'bg-[var(--t-hover)] text-white'
        : 'text-[var(--t-text)] hover:bg-[var(--t-hover)] hover:text-white'}"
      title="View all modpack instances"
    >
      <LayoutGrid class="h-3.5 w-3.5 text-[var(--t-muted)]" />
      <span>Instances</span>
    </button>

    <button
      onclick={() => go('portal')}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2.5 text-xs transition cursor-pointer {store.section === 'portal'
        ? 'bg-[var(--t-hover)] text-white'
        : 'text-[var(--t-text)] hover:bg-[var(--t-hover)] hover:text-white'}"
      title="Browse Factorio Mod Portal"
    >
      <Compass class="h-3.5 w-3.5 text-[var(--t-muted)]" />
      <span>Discover</span>
    </button>

    <button
      onclick={() => go('pool')}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2.5 text-xs transition cursor-pointer {store.section === 'pool'
        ? 'bg-[var(--t-hover)] text-white'
        : 'text-[var(--t-text)] hover:bg-[var(--t-hover)] hover:text-white'}"
      title="Mod Cache Pool, Thumbnails & SQLite Cache"
    >
      <Database class="h-3.5 w-3.5 text-[var(--t-muted)]" />
      <span>Pool &amp; Folders</span>
    </button>

    <button
      onclick={() => go('config')}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2.5 text-xs transition cursor-pointer {store.section === 'config'
        ? 'bg-[var(--t-hover)] text-white'
        : 'text-[var(--t-text)] hover:bg-[var(--t-hover)] hover:text-white'}"
      title="FMM Settings & NixOS Configuration"
    >
      <Settings class="h-3.5 w-3.5 text-[var(--t-muted)]" />
      <span>Settings</span>
    </button>
  </div>

  <!-- Right Account / Runtime Indicator (Prism top-right style) -->
  <div class="flex items-center gap-2">
    {#if ov?.factorio_running}
      <span
        class="inline-flex items-center gap-1.5 rounded-[3px] bg-[var(--t-accent)]/15 px-2 py-0.5 font-mono text-[11px] text-[var(--t-accent)]"
        title={`Factorio is running (PID ${ov.factorio_pid})`}
      >
        <span class="h-1.5 w-1.5 rounded-full bg-[var(--t-accent)] animate-pulse"></span>
        Running
      </span>
    {/if}

    <button
      onclick={() => go('config')}
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] px-2 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] hover:text-white transition cursor-pointer"
      title={ov?.username ? `Factorio Portal account: ${ov.username} (${ov.credentials_src})` : 'Factorio credentials not configured'}
    >
      <span
        class="flex h-4 w-4 items-center justify-center rounded-[2px] bg-[var(--t-secondary)] font-mono text-[9px] font-black text-[#1a161c]"
      >
        <User class="h-3 w-3" />
      </span>
      <span class="font-mono text-[11px]">{ov?.username || 'offline'}</span>
    </button>
  </div>
</header>
