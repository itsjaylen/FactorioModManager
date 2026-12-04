<script lang="ts">
  import { Plus, Star, HardDrive, Search } from '@lucide/svelte';
  import { store } from '../lib/store.svelte';

  let query = $state('');

  const filteredPacks = $derived.by(() => {
    const list = store.overview?.packs || [];
    const q = query.trim().toLowerCase();
    if (!q) return list;
    return list.filter(
      (p) => p.Name.toLowerCase().includes(q) || p.ID.toLowerCase().includes(q)
    );
  });
</script>

<aside
  class="flex h-full w-60 shrink-0 flex-col border-r border-zinc-800/80 bg-[#14171f]"
>
  <div class="flex items-center justify-between px-3.5 pt-3.5 pb-2">
    <span class="text-[11px] font-bold uppercase tracking-wider text-zinc-400">
      Modpacks ({store.overview?.packs?.length ?? 0})
    </span>
    <button
      onclick={() => (store.modal = { type: 'create-pack' })}
      class="inline-flex items-center gap-1 rounded-lg bg-amber-500 px-2.5 py-1 text-xs font-semibold text-zinc-950 hover:bg-amber-400 transition cursor-pointer"
    >
      <Plus class="h-3.5 w-3.5" />
      New
    </button>
  </div>

  {#if (store.overview?.packs?.length ?? 0) > 6}
    <div class="px-3 pb-2">
      <div class="relative">
        <Search class="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-zinc-500" />
        <input
          type="search"
          bind:value={query}
          placeholder="Filter packs..."
          class="w-full rounded-lg border border-zinc-800 bg-[#0e1016] py-1.5 pl-8 pr-2.5 text-xs text-zinc-200 placeholder:text-zinc-500 focus:border-amber-500/70 focus:outline-none"
        />
      </div>
    </div>
  {/if}

  <div class="flex-1 overflow-y-auto px-2 pb-3 space-y-1">
    {#if filteredPacks.length === 0}
      <div class="px-3 py-8 text-center text-xs text-zinc-500">
        No modpacks yet.
      </div>
    {:else}
      {#each filteredPacks as pack (pack.ID)}
        {@const selected = store.selectedPackId === pack.ID}
        <button
          onclick={() => store.selectPack(pack.ID)}
          class="w-full rounded-xl p-2.5 text-left transition cursor-pointer border {selected
            ? 'border-amber-500/50 bg-[#1d222e] shadow-sm'
            : 'border-transparent hover:bg-[#1a1e28]'}"
        >
          <div class="flex items-center justify-between gap-1.5">
            <div class="flex min-w-0 items-center gap-1.5">
              {#if pack.IsActive}
                <Star class="h-3.5 w-3.5 shrink-0 fill-amber-400 text-amber-400" />
              {/if}
              <span class="truncate text-sm font-semibold text-zinc-100">
                {pack.Name}
              </span>
            </div>
            <span
              class="shrink-0 rounded-md bg-zinc-800/90 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400"
            >
              {pack.FactorioVersion}
            </span>
          </div>
          <div class="mt-1.5 flex items-center justify-between text-[11px] text-zinc-400">
            <span>{pack.EnabledMods}/{pack.TotalMods} mods</span>
            {#if pack.IsolatedSaves}
              <span
                class="inline-flex items-center gap-1 text-purple-300"
                title="Steam Cloud-safe isolated saves"
              >
                <HardDrive class="h-3 w-3" />
                iso
              </span>
            {/if}
          </div>
        </button>
      {/each}
    {/if}
  </div>
</aside>
