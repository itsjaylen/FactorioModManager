<script lang="ts">
  import {
    Activity,
    AlertTriangle,
    Camera,
    Database,
    GitCompare,
    Layers,
    Pin,
    Plus,
    Trash2,
    Wrench,
  } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { fmtBytes, fmtDate } from '../lib/format';
  import { store } from '../lib/store.svelte';

  const pk = $derived(store.pack);
  const ov = $derived(store.overview);
  const mods = $derived(pk?.mods || []);
  const enabledCount = $derived(mods.filter((m) => m.enabled).length);
  const disabledCount = $derived(mods.length - enabledCount);
  const pinnedCount = $derived(mods.filter((m) => m.pinned).length);
  const localCount = $derived(mods.filter((m) => m.source === 'local').length);
  const enabledPct = $derived(mods.length > 0 ? Math.round((enabledCount / mods.length) * 100) : 0);

  const strayLibs = $derived(pk?.stray_libs || []);
  const issues = $derived(pk?.health?.issues || []);
  const presets = $derived(pk?.presets || []);
  const recentSnaps = $derived((pk?.snapshots || []).slice(0, 3));
  const poolBytes = $derived((ov?.pool?.TotalBytes ?? 0) + (ov?.pool?.BlobBytes ?? 0));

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

  async function pruneOrphans() {
    if (!store.selectedPackId) return;
    try {
      const res = await api.pruneOrphans(store.selectedPackId, false);
      store.notify(`Disabled ${res.orphans?.length ?? 0} stray library mod(s).`, 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function fixDeps() {
    if (!store.selectedPackId) return;
    try {
      await api.fixDeps(store.selectedPackId);
      store.notify('Auto-fixing dependencies in background...', 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

{#if pk}
  <aside
    class="hidden h-full w-[340px] shrink-0 flex-col gap-3.5 overflow-y-auto border-l border-zinc-800/80 bg-[#13161e] p-4 xl:flex"
  >
    <!-- Pack Health & Composition -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#171b24] p-3.5">
      <div class="flex items-center justify-between">
        <div class="flex items-center gap-1.5 text-xs font-bold text-zinc-100">
          <Activity class="h-3.5 w-3.5 text-amber-400" />
          Pack Overview
        </div>
        <span class="font-mono text-[11px] text-zinc-400">{enabledPct}% active</span>
      </div>

      <div class="mt-2.5 h-2 overflow-hidden rounded-full bg-zinc-900">
        <div
          class="h-full rounded-full bg-gradient-to-r from-emerald-500 to-amber-400 transition-all"
          style={`width: ${enabledPct}%`}
        ></div>
      </div>

      <div class="mt-3 grid grid-cols-2 gap-2 text-xs">
        <div class="rounded-xl border border-zinc-800/80 bg-[#12151d] px-2.5 py-2">
          <div class="text-[10px] uppercase tracking-wider text-zinc-500">Enabled</div>
          <div class="mt-0.5 font-mono text-sm font-bold text-emerald-400">{enabledCount}</div>
        </div>
        <div class="rounded-xl border border-zinc-800/80 bg-[#12151d] px-2.5 py-2">
          <div class="text-[10px] uppercase tracking-wider text-zinc-500">Disabled</div>
          <div class="mt-0.5 font-mono text-sm font-bold text-zinc-300">{disabledCount}</div>
        </div>
        <div class="rounded-xl border border-zinc-800/80 bg-[#12151d] px-2.5 py-2">
          <div class="text-[10px] uppercase tracking-wider text-zinc-500">Pinned</div>
          <div class="mt-0.5 flex items-center gap-1 font-mono text-sm font-bold text-amber-300">
            <Pin class="h-3 w-3" />
            {pinnedCount}
          </div>
        </div>
        <div class="rounded-xl border border-zinc-800/80 bg-[#12151d] px-2.5 py-2">
          <div class="text-[10px] uppercase tracking-wider text-zinc-500">Local Mods</div>
          <div class="mt-0.5 font-mono text-sm font-bold text-purple-300">{localCount}</div>
        </div>
      </div>

      {#if issues.length > 0}
        <div class="mt-3 rounded-xl border border-red-500/30 bg-red-500/10 p-2.5 text-xs">
          <div class="flex items-center justify-between gap-2">
            <span class="inline-flex items-center gap-1.5 font-semibold text-red-300">
              <AlertTriangle class="h-3.5 w-3.5" />
              {issues.length} dependency issue(s)
            </span>
            <button
              onclick={fixDeps}
              class="inline-flex items-center gap-1 rounded-lg bg-amber-500 px-2 py-1 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
            >
              <Wrench class="h-3 w-3" />
              Fix
            </button>
          </div>
        </div>
      {/if}
    </section>

    <!-- Stray Libraries Quick Cleanup -->
    {#if strayLibs.length > 0}
      <section class="rounded-2xl border border-red-500/30 bg-red-500/5 p-3.5 text-xs">
        <div class="flex items-center justify-between gap-2">
          <span class="font-bold text-red-300">Stray Libraries ({strayLibs.length})</span>
          <button
            onclick={pruneOrphans}
            class="inline-flex items-center gap-1 rounded-lg bg-red-500/20 px-2 py-1 text-[11px] font-semibold text-red-200 hover:bg-red-500/30 cursor-pointer"
          >
            <Trash2 class="h-3 w-3" />
            Disable All
          </button>
        </div>
        <div class="mt-2 flex flex-wrap gap-1">
          {#each strayLibs.slice(0, 8) as lib}
            <button
              onclick={() => store.inspectByName(lib)}
              class="rounded border border-red-500/30 bg-[#14171f] px-1.5 py-0.5 font-mono text-[10px] text-red-200 hover:border-red-400 cursor-pointer"
            >
              {lib}
            </button>
          {/each}
          {#if strayLibs.length > 8}
            <span class="text-[10px] text-zinc-400">+{strayLibs.length - 8} more</span>
          {/if}
        </div>
      </section>
    {/if}

    <!-- Quick Toggle Presets -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#171b24] p-3.5 text-xs">
      <div class="mb-2 flex items-center justify-between">
        <div class="flex items-center gap-1.5 font-bold text-zinc-100">
          <Layers class="h-3.5 w-3.5 text-sky-400" />
          Toggle Presets
        </div>
        <button
          onclick={() => (store.modal = { type: 'save-preset' })}
          class="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-800 px-2 py-0.5 text-[11px] text-zinc-200 hover:bg-zinc-700 cursor-pointer"
        >
          <Plus class="h-3 w-3" />
          Save
        </button>
      </div>
      {#if presets.length === 0}
        <p class="text-[11px] text-zinc-500">
          Save lightweight toggle sets (e.g. solo / co-op) to switch mod groups in 1 click.
        </p>
      {:else}
        <div class="space-y-1.5">
          {#each presets as p (p.name)}
            {@const cnt = Object.values(p.enabled || {}).filter(Boolean).length}
            <div
              class="flex items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-[#12151d] px-2.5 py-1.5"
            >
              <div class="min-w-0">
                <div class="truncate font-semibold text-zinc-200">{p.name}</div>
                <div class="text-[10px] text-zinc-500">{cnt} enabled</div>
              </div>
              <button
                onclick={() => applyPreset(p.name)}
                class="shrink-0 rounded-lg bg-amber-500/15 px-2 py-1 text-[11px] font-semibold text-amber-300 hover:bg-amber-500/25 cursor-pointer"
              >
                Apply
              </button>
            </div>
          {/each}
        </div>
      {/if}
    </section>

    <!-- Recent CoW Snapshots -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#171b24] p-3.5 text-xs">
      <div class="mb-2 flex items-center justify-between">
        <div class="flex items-center gap-1.5 font-bold text-zinc-100">
          <Camera class="h-3.5 w-3.5 text-amber-400" />
          Recent Snapshots
        </div>
        <button
          onclick={() => (store.modal = { type: 'create-snapshot' })}
          class="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-800 px-2 py-0.5 text-[11px] text-zinc-200 hover:bg-zinc-700 cursor-pointer"
        >
          <Plus class="h-3 w-3" />
          New
        </button>
      </div>
      {#if recentSnaps.length === 0}
        <p class="text-[11px] text-zinc-500">No snapshots yet. Snapshots use CoW reflinks for near-zero disk cost.</p>
      {:else}
        <div class="space-y-1.5">
          {#each recentSnaps as s (s.id)}
            <div
              class="flex items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-[#12151d] px-2.5 py-1.5"
            >
              <div class="min-w-0">
                <div class="truncate font-semibold text-zinc-200">{s.label || s.id}</div>
                <div class="truncate text-[10px] text-zinc-500">{s.mod_count} mods • {fmtDate(s.created_at)}</div>
              </div>
              <button
                onclick={() => store.openSnapshotDiffModal(s.id)}
                class="shrink-0 rounded-lg border border-zinc-700 bg-zinc-800 p-1 text-zinc-300 hover:bg-zinc-700 cursor-pointer"
                title="Diff against current state"
              >
                <GitCompare class="h-3 w-3" />
              </button>
            </div>
          {/each}
        </div>
      {/if}
    </section>

    <!-- Storage Pulse -->
    <button
      onclick={() => (store.section = 'pool')}
      class="rounded-2xl border border-zinc-800/80 bg-[#171b24] p-3.5 text-left text-xs hover:border-zinc-700 transition cursor-pointer"
    >
      <div class="flex items-center justify-between">
        <span class="inline-flex items-center gap-1.5 font-bold text-zinc-200">
          <Database class="h-3.5 w-3.5 text-emerald-400" />
          Cache Pool Pulse
        </span>
        <span class="font-mono text-[11px] text-zinc-400">{fmtBytes(poolBytes)}</span>
      </div>
      <div class="mt-1.5 flex items-center justify-between text-[11px] text-zinc-400">
        <span>Saved: <strong class="text-emerald-400">{fmtBytes(ov?.pool?.SavedBytes)}</strong></span>
        <span>Icons: <strong class="text-zinc-200">{ov?.thumbnails?.count ?? 0}</strong></span>
      </div>
    </button>
  </aside>
{/if}
