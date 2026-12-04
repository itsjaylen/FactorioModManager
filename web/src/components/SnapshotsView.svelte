<script lang="ts">
  import { Camera, Plus, Trash2, RotateCcw, GitCompare, HardDrive, Layers } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { fmtBytes, fmtDate } from '../lib/format';
  import { store } from '../lib/store.svelte';

  const snaps = $derived(store.pack?.snapshots || []);
  const presets = $derived(store.pack?.presets || []);
  const saves = $derived(store.pack?.saves || []);
  const isolated = $derived(!!store.pack?.isolated_saves);

  function createSnap() {
    if (!store.selectedPackId) return;
    store.modal = { type: 'create-snapshot' };
  }

  async function restoreSnap(snapId: string) {
    if (!store.selectedPackId) return;
    if (!confirm(`Restore pack to snapshot ${snapId}?`)) return;
    try {
      await api.restoreSnapshot(store.selectedPackId, snapId);
      store.notify(`Restoring snapshot ${snapId}...`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function deleteSnap(snapId: string) {
    if (!store.selectedPackId) return;
    if (!confirm(`Delete snapshot ${snapId}?`)) return;
    try {
      await api.deleteSnapshot(store.selectedPackId, snapId);
      store.notify(`Deleted snapshot ${snapId}.`, 'success');
      await store.refreshPack();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  function savePreset() {
    if (!store.selectedPackId) return;
    store.modal = { type: 'save-preset' };
  }

  async function applyPreset(name: string) {
    if (!store.selectedPackId) return;
    try {
      const res = await api.applyPreset(store.selectedPackId, name);
      store.notify(
        `Applied preset "${name}" (${res.enabled?.length ?? 0} enabled, ${res.disabled?.length ?? 0} disabled).`,
        'success'
      );
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function deletePreset(name: string) {
    if (!store.selectedPackId) return;
    if (!confirm(`Delete preset "${name}"?`)) return;
    try {
      await api.deletePreset(store.selectedPackId, name);
      store.notify(`Deleted preset "${name}".`, 'success');
      await store.refreshPack();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

<div class="h-full overflow-y-auto bg-[var(--t-bg)] p-3">
  <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
    <!-- CoW Snapshots -->
    <section class="flex flex-col overflow-hidden rounded-md border border-[var(--t-border)] bg-[var(--t-surface)]">
      <div class="flex h-9 items-center justify-between border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3">
        <div class="flex items-center gap-1.5">
          <Camera class="h-3.5 w-3.5 text-amber-400" />
          <h2 class="text-xs font-semibold text-zinc-100">
            CoW Snapshots <span class="font-mono text-zinc-500 tabular-nums">({snaps.length})</span>
          </h2>
        </div>
        <button
          onclick={createSnap}
          class="inline-flex h-6 items-center gap-1 rounded bg-amber-500 px-2 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
        >
          <Plus class="h-3 w-3" />
          Snapshot
        </button>
      </div>

      {#if snaps.length === 0}
        <p class="p-4 text-xs text-zinc-500">
          No snapshots yet. Create one before large mod updates for instant CoW rollback.
        </p>
      {:else}
        <div class="divide-y divide-[var(--t-divider)]">
          {#each snaps as s (s.id)}
            <div class="flex items-center justify-between gap-2 px-3 py-2 hover:bg-[var(--t-elevated)]">
              <div class="min-w-0">
                <div class="truncate text-xs font-medium text-zinc-100">{s.label || s.id}</div>
                <div class="font-mono text-[10px] text-zinc-500 tabular-nums">
                  {s.id} · {s.mod_count} mods ({s.cow_files} CoW) · {fmtDate(s.created_at)}
                </div>
              </div>
              <div class="flex shrink-0 items-center gap-1">
                <button
                  onclick={() => store.openSnapshotDiffModal(s.id)}
                  class="inline-flex h-6 items-center gap-1 rounded border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-zinc-200 hover:bg-[var(--t-hover)] cursor-pointer"
                  title="Diff snapshot against current state"
                >
                  <GitCompare class="h-3 w-3" />
                  Diff
                </button>
                <button
                  onclick={() => restoreSnap(s.id)}
                  class="inline-flex h-6 items-center gap-1 rounded bg-amber-500 px-2 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                >
                  <RotateCcw class="h-3 w-3" />
                  Restore
                </button>
                <button
                  onclick={() => deleteSnap(s.id)}
                  class="inline-flex h-6 w-6 items-center justify-center rounded border border-red-500/25 bg-red-500/10 text-red-400 hover:bg-red-500/20 cursor-pointer"
                  title="Delete snapshot"
                >
                  <Trash2 class="h-3 w-3" />
                </button>
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </section>

    <div class="space-y-3">
      <!-- Toggle Presets -->
      <section class="overflow-hidden rounded-md border border-[var(--t-border)] bg-[var(--t-surface)]">
        <div class="flex h-9 items-center justify-between border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3">
          <div class="flex items-center gap-1.5">
            <Layers class="h-3.5 w-3.5 text-sky-400" />
            <h2 class="text-xs font-semibold text-zinc-100">
              Toggle Presets <span class="font-mono text-zinc-500 tabular-nums">({presets.length})</span>
            </h2>
          </div>
          <button
            onclick={savePreset}
            class="inline-flex h-6 items-center gap-1 rounded bg-amber-500 px-2 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
          >
            <Plus class="h-3 w-3" />
            Save Current
          </button>
        </div>

        {#if presets.length === 0}
          <p class="p-4 text-xs text-zinc-500">
            No presets saved. Save zero-copy mod toggle sets (e.g. solo, co-op, debug) in <code class="font-mono text-zinc-400">pack.json</code>.
          </p>
        {:else}
          <div class="divide-y divide-[var(--t-divider)]">
            {#each presets as p (p.name)}
              {@const enCnt = Object.values(p.enabled || {}).filter(Boolean).length}
              <div class="flex items-center justify-between gap-2 px-3 py-2 hover:bg-[var(--t-elevated)]">
                <div class="min-w-0">
                  <div class="truncate text-xs font-medium text-zinc-100">{p.name}</div>
                  <div class="text-[11px] text-zinc-500">
                    <span class="font-mono tabular-nums">{enCnt}</span> enabled{#if p.description} · {p.description}{/if}
                  </div>
                </div>
                <div class="flex shrink-0 items-center gap-1">
                  <button
                    onclick={() => applyPreset(p.name)}
                    class="h-6 rounded bg-amber-500 px-2 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                  >
                    Apply
                  </button>
                  <button
                    onclick={() => deletePreset(p.name)}
                    class="inline-flex h-6 w-6 items-center justify-center rounded border border-red-500/25 bg-red-500/10 text-red-400 hover:bg-red-500/20 cursor-pointer"
                  >
                    <Trash2 class="h-3 w-3" />
                  </button>
                </div>
              </div>
            {/each}
          </div>
        {/if}
      </section>

      <!-- Isolated Saves -->
      <section class="overflow-hidden rounded-md border border-[var(--t-border)] bg-[var(--t-surface)]">
        <div class="flex h-9 items-center justify-between border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3">
          <div class="flex items-center gap-1.5">
            <HardDrive class="h-3.5 w-3.5 text-purple-400" />
            <h2 class="text-xs font-semibold text-zinc-100">Isolated Saves</h2>
          </div>
          <span
            class="rounded px-1.5 py-0.5 font-mono text-[10px] font-medium {isolated
              ? 'bg-purple-500/15 text-purple-300'
              : 'bg-[var(--t-hover)] text-zinc-400'}"
          >
            {isolated ? 'ENABLED' : 'SHARED'}
          </span>
        </div>

        {#if saves.length === 0}
          <p class="p-4 text-xs text-zinc-500">
            {isolated
              ? 'No saves inside this pack yet (uses --config, never touches ~/.factorio/saves).'
              : 'Toggle the drive icon in the pack header to isolate saves per pack.'}
          </p>
        {:else}
          <div class="divide-y divide-[var(--t-divider)]">
            {#each saves as sv}
              <div class="flex items-center justify-between px-3 py-1.5 text-xs hover:bg-[var(--t-elevated)]">
                <span class="truncate font-mono text-[11px] text-zinc-200">{sv.Name}</span>
                <span class="shrink-0 font-mono text-[10px] text-zinc-500 tabular-nums">
                  {fmtBytes(sv.Size)} · {fmtDate(sv.ModTime)}
                </span>
              </div>
            {/each}
          </div>
        {/if}
      </section>
    </div>
  </div>
</div>
