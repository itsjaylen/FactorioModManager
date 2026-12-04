<script lang="ts">
  import { Search, Plus, Save, Trash2 } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';

  const ROW_HEIGHT = 34;
  const OVERSCAN = 12;

  let search = $state('');
  let scope = $state('');
  let drafts = $state<Record<string, string>>({});

  let scrollEl = $state<HTMLDivElement | null>(null);
  let scrollTop = $state(0);
  let viewportHeight = $state(640);

  const allSettings = $derived(store.pack?.settings || []);
  const filtered = $derived.by(() => {
    const q = search.trim().toLowerCase();
    if (!scope && !q) return allSettings;
    return allSettings.filter((s) => {
      if (scope && s.scope !== scope) return false;
      if (q && !s.name.toLowerCase().includes(q) && !String(s.value).toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
  });

  const totalHeight = $derived(filtered.length * ROW_HEIGHT);
  const startIdx = $derived(Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN));
  const endIdx = $derived(
    Math.min(filtered.length, Math.ceil((scrollTop + viewportHeight) / ROW_HEIGHT) + OVERSCAN)
  );
  const visibleSettings = $derived(filtered.slice(startIdx, endIdx));
  const offsetY = $derived(startIdx * ROW_HEIGHT);

  $effect(() => {
    void search;
    void scope;
    void store.selectedPackId;
    if (scrollEl) scrollEl.scrollTop = 0;
    scrollTop = 0;
  });

  function onScroll(e: Event) {
    const el = e.currentTarget as HTMLDivElement;
    scrollTop = el.scrollTop;
    viewportHeight = el.clientHeight || 640;
  }

  function keyOf(sc: string, nm: string): string {
    return `${sc}::${nm}`;
  }

  async function saveSetting(sc: string, nm: string, val: string, typ: string) {
    if (!store.selectedPackId) return;
    try {
      await api.setSetting(store.selectedPackId, sc, nm, val, typ);
      store.notify(`Saved ${nm} = ${val}`, 'success');
      await store.refreshPack();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function delSetting(sc: string, nm: string) {
    if (!store.selectedPackId) return;
    if (!confirm(`Delete setting "${nm}" from ${sc}?`)) return;
    try {
      await api.deleteSetting(store.selectedPackId, sc, nm);
      store.notify(`Deleted setting ${nm}.`, 'success');
      await store.refreshPack();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

<div class="flex h-full flex-col overflow-hidden bg-[var(--t-bg)]">
  <!-- Compact Toolbar -->
  <div class="flex flex-wrap items-center gap-2 border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3 py-1.5">
    <div class="relative min-w-[200px] flex-1 max-w-xs">
      <Search class="pointer-events-none absolute left-2.5 top-2 h-3 w-3 text-zinc-500" />
      <input
        type="search"
        bind:value={search}
        placeholder="Filter mod-settings.dat keys..."
        class="h-7 w-full rounded-md border border-[var(--t-border)] bg-[var(--t-well)] pl-7 pr-2.5 text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-amber-500/70 focus:outline-none"
      />
    </div>

    <select
      bind:value={scope}
      class="h-7 rounded-md border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-xs text-zinc-200 focus:border-amber-500/70 focus:outline-none"
    >
      <option value="">All Scopes</option>
      <option value="startup">startup</option>
      <option value="runtime-global">runtime-global</option>
      <option value="runtime-per-user">runtime-per-user</option>
    </select>

    <span class="font-mono text-[11px] text-zinc-500 tabular-nums">
      {filtered.length.toLocaleString()}/{allSettings.length.toLocaleString()}
      {#if store.pack?.settings_version} · v{store.pack.settings_version}{/if}
    </span>

    <button
      onclick={() => (store.modal = { type: 'add-setting' })}
      class="ml-auto inline-flex h-7 items-center gap-1 rounded-md bg-amber-500 px-2.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
    >
      <Plus class="h-3 w-3" />
      Add Override
    </button>
  </div>

  <!-- Column Header -->
  <div
    class="grid h-7 shrink-0 grid-cols-[124px_1fr_64px_220px_76px] items-center gap-2 border-b border-[var(--t-border)] bg-[var(--t-bg)] px-3 text-[10px] font-semibold uppercase tracking-wider text-zinc-500 select-none"
  >
    <div>Scope</div>
    <div>Setting Name</div>
    <div>Type</div>
    <div>Value</div>
    <div class="text-right">Actions</div>
  </div>

  <!-- Dense Virtualized Settings Rows -->
  <div
    bind:this={scrollEl}
    bind:clientHeight={viewportHeight}
    onscroll={onScroll}
    class="flex-1 overflow-y-auto"
  >
    {#if filtered.length === 0}
      <div class="py-12 text-center text-xs text-zinc-500">No mod settings found.</div>
    {:else}
      <div class="relative w-full" style={`height: ${totalHeight}px;`}>
        <div style={`transform: translateY(${offsetY}px);`}>
          {#each visibleSettings as s (`${s.scope}:${s.name}`)}
            {@const k = keyOf(s.scope, s.name)}
            {@const curVal = drafts[k] ?? s.value}
            <div
              style={`height: ${ROW_HEIGHT}px;`}
              class="grid grid-cols-[124px_1fr_64px_220px_76px] items-center gap-2 border-b border-[var(--t-divider)] px-3 text-xs hover:bg-[var(--t-elevated)]"
            >
              <div class="truncate font-mono text-[10px] text-zinc-400">{s.scope}</div>
              <div class="truncate font-mono text-[11px] text-zinc-100" title={s.name}>{s.name}</div>
              <div class="font-mono text-[10px] text-zinc-500">{s.type}</div>
              <div>
                {#if s.type === 'bool'}
                  <button
                    role="switch"
                    aria-checked={s.value === 'true'}
                    onclick={() => saveSetting(s.scope, s.name, s.value === 'true' ? 'false' : 'true', 'bool')}
                    class="inline-flex items-center gap-2 cursor-pointer"
                  >
                    <span
                      class="relative inline-flex h-4 w-7.5 items-center rounded-full transition {s.value === 'true'
                        ? 'bg-emerald-500'
                        : 'bg-zinc-700'}"
                    >
                      <span
                        class="inline-block h-3 w-3 transform rounded-full bg-white transition {s.value === 'true'
                          ? 'translate-x-4'
                          : 'translate-x-0.5'}"
                      ></span>
                    </span>
                    <span class="font-mono text-[11px] text-zinc-400">{s.value}</span>
                  </button>
                {:else}
                  <input
                    type="text"
                    value={curVal}
                    oninput={(e) => (drafts = { ...drafts, [k]: (e.currentTarget as HTMLInputElement).value })}
                    onkeydown={(e) => e.key === 'Enter' && saveSetting(s.scope, s.name, curVal, s.type)}
                    class="h-6 w-full rounded border border-[var(--t-border)] bg-[var(--t-well)] px-2 font-mono text-[11px] text-zinc-100 focus:border-amber-500/70 focus:outline-none"
                  />
                {/if}
              </div>
              <div class="flex justify-end gap-1">
                {#if s.type !== 'bool'}
                  <button
                    onclick={() => saveSetting(s.scope, s.name, curVal, s.type)}
                    class="inline-flex h-6 items-center gap-1 rounded bg-amber-500 px-1.5 text-[10px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                    title="Save value"
                  >
                    <Save class="h-3 w-3" />
                  </button>
                {/if}
                <button
                  onclick={() => delSetting(s.scope, s.name)}
                  class="inline-flex h-6 w-6 items-center justify-center rounded border border-red-500/25 bg-red-500/10 text-red-400 hover:bg-red-500/20 cursor-pointer"
                  title="Delete override"
                >
                  <Trash2 class="h-3 w-3" />
                </button>
              </div>
            </div>
          {/each}
        </div>
      </div>
    {/if}
  </div>
</div>
