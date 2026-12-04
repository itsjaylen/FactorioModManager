<script lang="ts">
  import { Camera, Plus, Trash2, RotateCcw, GitCompare, HardDrive, Layers } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { fmtBytes, fmtDate } from '../lib/format';
  import { store } from '../lib/store.svelte';

  const snaps = $derived(store.pack?.snapshots || []);
  const presets = $derived(store.pack?.presets || []);
  const saves = $derived(store.pack?.saves || []);
  const isolated = $derived(!!store.pack?.isolated_saves);

  async function createSnap() {
    if (!store.selectedPackId) return;
    const label = prompt('Snapshot label (optional):', '');
    if (label === null) return;
    try {
      await api.createSnapshot(store.selectedPackId, label);
      store.notify('Creating CoW snapshot...', 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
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

  async function savePreset() {
    if (!store.selectedPackId) return;
    const name = prompt('Preset name (e.g. solo, coop, debug):');
    if (!name) return;
    const desc = prompt('Short description (optional):', '') || '';
    try {
      await api.savePreset(store.selectedPackId, name, desc);
      store.notify(`Saved preset "${name}".`, 'success');
      await store.refreshPack();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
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

<div class="h-full overflow-y-auto p-5">
  <div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
    <!-- CoW Snapshots -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-4">
      <div class="mb-3 flex items-center justify-between">
        <div class="flex items-center gap-2">
          <Camera class="h-4 w-4 text-amber-400" />
          <h2 class="text-sm font-bold text-zinc-100">CoW Snapshots ({snaps.length})</h2>
        </div>
        <button
          onclick={createSnap}
          class="inline-flex items-center gap-1 rounded-lg bg-amber-500 px-2.5 py-1 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
        >
          <Plus class="h-3.5 w-3.5" />
          Snapshot
        </button>
      </div>

      {#if snaps.length === 0}
        <p class="py-10 text-center text-xs text-zinc-500">
          No snapshots yet. Create one before large mod updates for instant rollback.
        </p>
      {:else}
        <div class="space-y-2">
          {#each snaps as s (s.id)}
            <div
              class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#1b202b] px-3 py-2.5"
            >
              <div class="min-w-0">
                <div class="truncate text-xs font-semibold text-zinc-100">{s.label || s.id}</div>
                <div class="mt-0.5 font-mono text-[11px] text-zinc-400">
                  {s.id} • {s.mod_count} mods ({s.cow_files} CoW) • {fmtDate(s.created_at)}
                </div>
              </div>
              <div class="flex shrink-0 items-center gap-1">
                <button
                  onclick={() => store.openSnapshotDiffModal(s.id)}
                  class="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-800 px-2 py-1 text-[11px] text-zinc-200 hover:bg-zinc-700 cursor-pointer"
                  title="Diff snapshot against current pack state"
                >
                  <GitCompare class="h-3 w-3" />
                  Diff
                </button>
                <button
                  onclick={() => restoreSnap(s.id)}
                  class="inline-flex items-center gap-1 rounded-lg bg-amber-500 px-2 py-1 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                >
                  <RotateCcw class="h-3 w-3" />
                  Restore
                </button>
                <button
                  onclick={() => deleteSnap(s.id)}
                  class="rounded-lg border border-red-500/30 bg-red-500/10 p-1 text-red-400 hover:bg-red-500/20 cursor-pointer"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </section>

    <div class="space-y-5">
      <!-- Toggle Presets -->
      <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-4">
        <div class="mb-1 flex items-center justify-between">
          <div class="flex items-center gap-2">
            <Layers class="h-4 w-4 text-sky-400" />
            <h2 class="text-sm font-bold text-zinc-100">Toggle Presets ({presets.length})</h2>
          </div>
          <button
            onclick={savePreset}
            class="inline-flex items-center gap-1 rounded-lg bg-amber-500 px-2.5 py-1 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
          >
            <Plus class="h-3.5 w-3.5" />
            Save Current
          </button>
        </div>
        <p class="mb-3 text-xs text-zinc-400">
          Zero-copy named enabled/disabled mod sets saved inside <code class="font-mono text-zinc-300">pack.json</code>.
        </p>

        {#if presets.length === 0}
          <p class="py-6 text-center text-xs text-zinc-500">
            No presets saved. Save toggle sets like "solo", "co-op", or "debug".
          </p>
        {:else}
          <div class="space-y-2">
            {#each presets as p (p.name)}
              {@const enCnt = Object.values(p.enabled || {}).filter(Boolean).length}
              <div
                class="flex items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-[#1b202b] px-3 py-2.5"
              >
                <div class="min-w-0">
                  <div class="truncate text-xs font-semibold text-zinc-100">{p.name}</div>
                  <div class="text-[11px] text-zinc-400">
                    {enCnt} enabled{#if p.description} • {p.description}{/if}
                  </div>
                </div>
                <div class="flex shrink-0 items-center gap-1">
                  <button
                    onclick={() => applyPreset(p.name)}
                    class="rounded-lg bg-amber-500 px-2.5 py-1 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                  >
                    Apply
                  </button>
                  <button
                    onclick={() => deletePreset(p.name)}
                    class="rounded-lg border border-red-500/30 bg-red-500/10 p-1 text-red-400 hover:bg-red-500/20 cursor-pointer"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            {/each}
          </div>
        {/if}
      </section>

      <!-- Isolated Saves -->
      <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-4">
        <div class="mb-1 flex items-center justify-between">
          <div class="flex items-center gap-2">
            <HardDrive class="h-4 w-4 text-purple-400" />
            <h2 class="text-sm font-bold text-zinc-100">Isolated Saves</h2>
          </div>
          <span
            class="rounded-full px-2 py-0.5 text-[10px] font-semibold {isolated
              ? 'bg-purple-500/15 text-purple-300'
              : 'bg-zinc-800 text-zinc-400'}"
          >
            {isolated ? 'Enabled' : 'Disabled'}
          </span>
        </div>
        <p class="mb-3 text-xs text-zinc-400">
          Steam Cloud-safe per-pack saves via <code class="font-mono text-zinc-300">--config</code> (never touches
          <code class="font-mono text-zinc-300">~/.factorio/saves</code>).
        </p>

        {#if saves.length === 0}
          <p class="py-4 text-center text-xs text-zinc-500">
            {isolated ? 'No saves inside this pack yet.' : 'Toggle Isolated Saves in the pack header to enable.'}
          </p>
        {:else}
          <div class="space-y-1.5">
            {#each saves as sv}
              <div
                class="flex items-center justify-between rounded-lg border border-zinc-800 bg-[#1b202b] px-3 py-2 text-xs"
              >
                <span class="truncate font-mono text-zinc-200">{sv.Name}</span>
                <span class="shrink-0 text-[11px] text-zinc-400">
                  {fmtBytes(sv.Size)} • {fmtDate(sv.ModTime)}
                </span>
              </div>
            {/each}
          </div>
        {/if}
      </section>
    </div>
  </div>
</div>
