<script lang="ts">
  import { Search, Plus, Save, Trash2 } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';

  const ROW_HEIGHT = 48;
  const OVERSCAN = 10;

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

<div class="flex h-full flex-col overflow-hidden">
  <!-- Toolbar -->
  <div class="flex flex-wrap items-center gap-2 border-b border-zinc-800/80 bg-[#12151d] px-5 py-3">
    <div class="relative min-w-[220px] flex-1 max-w-sm">
      <Search class="pointer-events-none absolute left-3 top-2.5 h-3.5 w-3.5 text-zinc-500" />
      <input
        type="search"
        bind:value={search}
        placeholder="Search mod-settings.dat keys..."
        class="w-full rounded-lg border border-zinc-800 bg-[#0c0e13] py-1.5 pl-8.5 pr-3 text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-amber-500/70 focus:outline-none"
      />
    </div>

    <select
      bind:value={scope}
      class="rounded-lg border border-zinc-800 bg-[#0c0e13] px-2.5 py-1.5 text-xs text-zinc-200 focus:border-amber-500/70 focus:outline-none"
    >
      <option value="">All Scopes</option>
      <option value="startup">startup</option>
      <option value="runtime-global">runtime-global</option>
      <option value="runtime-per-user">runtime-per-user</option>
    </select>

    <span class="rounded-full bg-zinc-800 px-2.5 py-1 font-mono text-[11px] text-zinc-400">
      {filtered.length.toLocaleString()} / {allSettings.length.toLocaleString()} keys
      {#if store.pack?.settings_version} • v{store.pack.settings_version}{/if}
    </span>

    <button
      onclick={() => (store.modal = { type: 'add-setting' })}
      class="ml-auto inline-flex items-center gap-1 rounded-lg bg-amber-500 px-3 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
    >
      <Plus class="h-3.5 w-3.5" />
      Add Override
    </button>
  </div>

  <!-- Column Header -->
  <div
    class="grid shrink-0 grid-cols-[140px_1fr_80px_250px_110px] items-center gap-3 border-b border-zinc-800 bg-[#11141c] px-5 py-2 text-[11px] font-semibold uppercase tracking-wider text-zinc-400"
  >
    <div>Scope</div>
    <div>Setting Name</div>
    <div>Type</div>
    <div>Value</div>
    <div class="text-right">Actions</div>
  </div>

  <!-- Virtualized Settings Rows (renders only ~25 visible rows out of 3,000+ for <5ms open!) -->
  <div
    bind:this={scrollEl}
    bind:clientHeight={viewportHeight}
    onscroll={onScroll}
    class="flex-1 overflow-y-auto"
  >
    {#if filtered.length === 0}
      <div class="py-16 text-center text-sm text-zinc-500">
        No mod settings found.
      </div>
    {:else}
      <div class="relative w-full" style={`height: ${totalHeight}px;`}>
        <div style={`transform: translateY(${offsetY}px);`}>
          {#each visibleSettings as s (`${s.scope}:${s.name}`)}
            {@const k = keyOf(s.scope, s.name)}
            {@const curVal = drafts[k] ?? s.value}
            <div
              style={`height: ${ROW_HEIGHT}px;`}
              class="grid grid-cols-[140px_1fr_80px_250px_110px] items-center gap-3 border-b border-zinc-800/50 px-5 text-xs hover:bg-zinc-800/25"
            >
              <div>
                <span class="rounded-md bg-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-300">
                  {s.scope}
                </span>
              </div>
              <div class="truncate font-mono text-zinc-100" title={s.name}>{s.name}</div>
              <div class="font-mono text-zinc-400">{s.type}</div>
              <div>
                {#if s.type === 'bool'}
                  <button
                    role="switch"
                    aria-checked={s.value === 'true'}
                    onclick={() => saveSetting(s.scope, s.name, s.value === 'true' ? 'false' : 'true', 'bool')}
                    class="inline-flex items-center gap-2 cursor-pointer"
                  >
                    <span
                      class="relative inline-flex h-5 w-9 items-center rounded-full transition {s.value === 'true'
                        ? 'bg-emerald-500'
                        : 'bg-zinc-700'}"
                    >
                      <span
                        class="inline-block h-3.5 w-3.5 transform rounded-full bg-white transition {s.value === 'true'
                          ? 'translate-x-4.5'
                          : 'translate-x-1'}"
                      ></span>
                    </span>
                    <span class="font-mono text-zinc-300">{s.value}</span>
                  </button>
                {:else}
                  <input
                    type="text"
                    value={curVal}
                    oninput={(e) => (drafts = { ...drafts, [k]: (e.currentTarget as HTMLInputElement).value })}
                    class="w-full rounded-lg border border-zinc-800 bg-[#0c0e13] px-2.5 py-1 font-mono text-xs text-zinc-100 focus:border-amber-500/70 focus:outline-none"
                  />
                {/if}
              </div>
              <div class="flex justify-end gap-1">
                {#if s.type !== 'bool'}
                  <button
                    onclick={() => saveSetting(s.scope, s.name, curVal, s.type)}
                    class="inline-flex items-center gap-1 rounded-lg bg-amber-500 px-2 py-1 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                  >
                    <Save class="h-3 w-3" />
                    Save
                  </button>
                {/if}
                <button
                  onclick={() => delSetting(s.scope, s.name)}
                  class="rounded-lg border border-red-500/30 bg-red-500/10 p-1 text-red-400 hover:bg-red-500/20 cursor-pointer"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          {/each}
        </div>
      </div>
    {/if}
  </div>
</div>
