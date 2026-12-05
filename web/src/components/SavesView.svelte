<script lang="ts">
  import {
    HardDrive,
    Play,
    RefreshCw,
    FolderOpen,
    Copy,
    Trash2,
    CheckCircle2,
    AlertTriangle,
    ChevronDown,
    ChevronRight,
    Search,
  } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { fmtBytes, fmtDate } from '../lib/format';
  import { store } from '../lib/store.svelte';
  import type { SaveDetail } from '../lib/types';

  const pk = $derived(store.pack);
  const mf = $derived(pk?.manifest);

  let saves = $state<SaveDetail[]>([]);
  let savesDir = $state('');
  let isolated = $state(false);
  let loading = $state(false);
  let search = $state('');
  let expanded = $state<Record<string, boolean>>({});
  let lastPackId = $state<string | null>(null);

  const filtered = $derived.by(() => {
    const q = search.trim().toLowerCase();
    if (!q) return saves;
    return saves.filter((s) => s.name.toLowerCase().includes(q));
  });

  async function loadSaves() {
    if (!mf) return;
    loading = true;
    try {
      const res = await api.inspectPackSaves(mf.id);
      saves = res.saves || [];
      savesDir = res.saves_dir || '';
      isolated = !!res.isolated_saves;
    } catch (e) {
      store.notify((e as Error).message, 'error');
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    const id = mf?.id ?? null;
    if (id && id !== lastPackId) {
      lastPackId = id;
      expanded = {};
      void loadSaves();
    }
  });

  function diffCount(s: SaveDetail): number {
    const c = s.compat;
    if (!c.parsed) return 0;
    return (
      (c.missing?.length ?? 0) +
      (c.disabled?.length ?? 0) +
      (c.extra?.length ?? 0) +
      (c.version_mismatch?.length ?? 0)
    );
  }

  function toggleExpand(name: string) {
    expanded = { ...expanded, [name]: !expanded[name] };
  }

  async function handleLaunchSave(s: SaveDetail) {
    if (!mf) return;
    try {
      const res = await api.launchPack(mf.id, undefined, s.path);
      const viaText = res.via ? ` via ${res.via}` : '';
      store.notify(`Launching "${s.name}" (PID ${res.pid}${viaText})...`, 'success');
      setTimeout(() => void store.refreshOverview(), 1200);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleSyncSave(s: SaveDetail) {
    if (!mf) return;
    if (!confirm(`Sync "${mf.name}" mods & versions to match "${s.name}"? (A CoW snapshot will be saved first.)`)) {
      return;
    }
    try {
      await api.syncSave(mf.id, {
        save_path: s.path,
        exact_versions: true,
        download_missing: true,
        pin_matched: false,
      });
      store.notify(`Syncing pack to ${s.name}...`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleBackupSave(s: SaveDetail) {
    if (!mf) return;
    try {
      const res = await api.backupPackSave(mf.id, s.name);
      store.notify(`Created backup ${res.backup_name}.`, 'success');
      await loadSaves();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleDeleteSave(s: SaveDetail) {
    if (!mf) return;
    if (!confirm(`Permanently delete save file "${s.name}"?`)) return;
    try {
      await api.deletePackSave(mf.id, s.name);
      store.notify(`Deleted ${s.name}.`, 'success');
      await loadSaves();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function openSavesFolder() {
    if (!mf) return;
    try {
      const res = await api.openPackFolder(mf.id, 'saves');
      store.notify(`Opened ${res.opened}`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

{#if pk && mf}
  <div class="flex h-full flex-col overflow-hidden bg-[var(--t-bg)]">
    <!-- Toolbar -->
    <div class="flex flex-wrap items-center gap-2 border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3 py-1.5">
      <div class="flex items-center gap-2">
        <HardDrive class="h-3.5 w-3.5 text-[var(--t-accent)]" />
        <span class="text-xs font-semibold text-[var(--t-text)]">Saves</span>
        <span
          class="rounded-[2px] border px-1.5 py-0.5 font-mono text-[10px] {isolated
            ? 'border-purple-500/35 bg-purple-500/15 text-purple-300'
            : 'border-[var(--t-border)] bg-[var(--t-well)] text-[var(--t-muted)]'}"
        >
          {isolated ? 'Isolated Saves' : 'Global Factorio Saves'}
        </span>
      </div>

      <div class="relative min-w-[160px] max-w-xs flex-1">
        <Search class="pointer-events-none absolute left-2 top-2 h-3 w-3 text-[var(--t-muted)]" />
        <input
          type="search"
          bind:value={search}
          placeholder="Filter saves..."
          class="h-7 w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] pl-7 pr-2 text-xs text-[var(--t-text)] placeholder:text-[var(--t-muted)]/60"
        />
      </div>

      <div class="ml-auto flex items-center gap-1.5">
        <button
          onclick={openSavesFolder}
          class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
          title={savesDir || 'Open saves folder'}
        >
          <FolderOpen class="h-3 w-3" />
          Folder
        </button>
        <button
          onclick={loadSaves}
          disabled={loading}
          class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] disabled:opacity-50 cursor-pointer"
        >
          <RefreshCw class="h-3 w-3 {loading ? 'animate-spin' : ''}" />
          Refresh
        </button>
      </div>
    </div>

    {#if savesDir}
      <div class="border-b border-[var(--t-divider)] bg-[var(--t-well)] px-3 py-1 font-mono text-[10px] text-[var(--t-muted)] truncate">
        {savesDir}
      </div>
    {/if}

    <div class="flex-1 overflow-y-auto p-3">
      {#if loading && saves.length === 0}
        <div class="py-12 text-center text-xs text-[var(--t-muted)]">Inspecting save headers...</div>
      {:else if filtered.length === 0}
        <div class="rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)] p-6 text-center text-xs text-[var(--t-muted)]">
          {#if saves.length === 0}
            No <code class="font-mono">.zip</code> saves found in this {isolated ? 'isolated' : 'Factorio'} saves folder.
          {:else}
            No saves match "{search}".
          {/if}
        </div>
      {:else}
        <div class="space-y-1.5">
          {#each filtered as s (s.path)}
            {@const diffs = diffCount(s)}
            {@const isOpen = !!expanded[s.name]}
            <div class="rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
              <div class="flex flex-wrap items-center gap-2.5 px-3 py-2">
                <!-- Expand toggle for compat details -->
                <button
                  onclick={() => toggleExpand(s.name)}
                  disabled={!s.compat.parsed || diffs === 0}
                  class="flex h-5 w-5 shrink-0 items-center justify-center rounded text-[var(--t-muted)] hover:text-[var(--t-text)] disabled:opacity-30 cursor-pointer"
                  title={diffs > 0 ? 'Show mod differences' : 'Mod list matches'}
                >
                  {#if isOpen}
                    <ChevronDown class="h-3.5 w-3.5" />
                  {:else}
                    <ChevronRight class="h-3.5 w-3.5" />
                  {/if}
                </button>

                <!-- Save name + metadata -->
                <div class="min-w-0 flex-1">
                  <div class="flex flex-wrap items-center gap-2">
                    <span class="truncate font-mono text-xs font-semibold text-[var(--t-text)]" title={s.name}>
                      {s.name.replace(/\.zip$/i, '')}
                    </span>
                    {#if s.compat.parsed}
                      {#if s.compat.compatible}
                        <span
                          class="inline-flex items-center gap-1 rounded-[2px] border border-emerald-500/35 bg-emerald-500/15 px-1.5 py-0.5 font-mono text-[10px] text-emerald-300"
                        >
                          <CheckCircle2 class="h-2.5 w-2.5" />
                          Compatible ({s.compat.save_mod_count} mods)
                        </span>
                      {:else}
                        <button
                          onclick={() => toggleExpand(s.name)}
                          class="inline-flex items-center gap-1 rounded-[2px] border border-amber-500/35 bg-amber-500/15 px-1.5 py-0.5 font-mono text-[10px] text-amber-300 hover:bg-amber-500/25 cursor-pointer"
                        >
                          <AlertTriangle class="h-2.5 w-2.5" />
                          {diffs} mod diff{diffs === 1 ? '' : 's'}
                        </button>
                      {/if}
                    {:else}
                      <span
                        class="rounded-[2px] border border-[var(--t-border)] bg-[var(--t-well)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--t-muted)]"
                        title={s.compat.parse_error || 'Could not parse save header'}
                      >
                        Unparsed
                      </span>
                    {/if}
                  </div>
                  <div class="mt-0.5 flex flex-wrap items-center gap-2 font-mono text-[10px] text-[var(--t-muted)]">
                    {#if s.compat.factorio_version}
                      <span>v{s.compat.factorio_version}</span>
                      <span>·</span>
                    {/if}
                    <span>{fmtBytes(s.size)}</span>
                    <span>·</span>
                    <span>{fmtDate(s.mod_time)}</span>
                  </div>
                </div>

                <!-- Actions -->
                <div class="flex items-center gap-1">
                  <button
                    onclick={() => handleLaunchSave(s)}
                    class="inline-flex h-7 items-center gap-1 rounded-[3px] bg-[var(--t-accent)] px-2.5 text-[11px] font-semibold text-[var(--t-accent-text)] hover:brightness-110 cursor-pointer"
                    title="Launch Factorio directly into this save (--load-game)"
                  >
                    <Play class="h-3 w-3" />
                    Launch
                  </button>
                  {#if s.compat.parsed && !s.compat.compatible}
                    <button
                      onclick={() => handleSyncSave(s)}
                      class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                      title="Match this pack's mods and versions to this save"
                    >
                      <RefreshCw class="h-3 w-3" />
                      Sync Pack
                    </button>
                  {/if}
                  <button
                    onclick={() => handleBackupSave(s)}
                    class="inline-flex h-7 w-7 items-center justify-center rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] cursor-pointer"
                    title="Create timestamped backup copy"
                  >
                    <Copy class="h-3 w-3" />
                  </button>
                  <button
                    onclick={() => handleDeleteSave(s)}
                    class="inline-flex h-7 w-7 items-center justify-center rounded-[3px] border border-red-500/25 bg-red-500/10 text-red-300 hover:bg-red-500/20 cursor-pointer"
                    title="Delete save file"
                  >
                    <Trash2 class="h-3 w-3" />
                  </button>
                </div>
              </div>

              {#if isOpen && diffs > 0}
                <div class="border-t border-[var(--t-divider)] bg-[var(--t-well)] px-3 py-2 font-mono text-[11px] space-y-1.5">
                  {#if s.compat.missing && s.compat.missing.length > 0}
                    <div>
                      <span class="text-red-400 font-semibold">Missing from pack ({s.compat.missing.length}):</span>
                      <span class="text-[var(--t-text)] ml-1">{s.compat.missing.join(', ')}</span>
                    </div>
                  {/if}
                  {#if s.compat.disabled && s.compat.disabled.length > 0}
                    <div>
                      <span class="text-amber-300 font-semibold">Disabled in pack ({s.compat.disabled.length}):</span>
                      <span class="text-[var(--t-text)] ml-1">{s.compat.disabled.join(', ')}</span>
                    </div>
                  {/if}
                  {#if s.compat.version_mismatch && s.compat.version_mismatch.length > 0}
                    <div>
                      <span class="text-sky-300 font-semibold">Version mismatch ({s.compat.version_mismatch.length}):</span>
                      <span class="text-[var(--t-text)] ml-1">{s.compat.version_mismatch.join(', ')}</span>
                    </div>
                  {/if}
                  {#if s.compat.extra && s.compat.extra.length > 0}
                    <div>
                      <span class="text-[var(--t-muted)] font-semibold">Extra enabled in pack ({s.compat.extra.length}):</span>
                      <span class="text-[var(--t-muted)] ml-1">{s.compat.extra.join(', ')}</span>
                    </div>
                  {/if}
                </div>
              {/if}
            </div>
          {/each}
        </div>
      {/if}
    </div>
  </div>
{/if}
