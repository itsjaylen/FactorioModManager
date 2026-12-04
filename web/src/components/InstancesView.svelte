<script lang="ts">
  import {
    Play,
    ChevronDown,
    ChevronRight,
    Star,
    SlidersHorizontal,
    ArrowUpCircle,
    Camera,
    Copy,
    HardDrive,
    Trash2,
    Plus,
    AlertTriangle,
    Wrench,
  } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';
  import type { PackSummary } from '../lib/types';

  const ov = $derived(store.overview);
  const packs = $derived(ov?.packs || []);
  const selectedPack = $derived(
    packs.find((p) => p.ID === store.selectedPackId) ?? packs[0] ?? null
  );
  const pkDetail = $derived(store.pack);
  const defaultVia = $derived((ov?.config?.launch_wrapper || '').trim() || 'auto');

  let collapsedGroups = $state<Record<string, boolean>>({});
  let launchMenuOpen = $state(false);
  let launchMenuEl = $state<HTMLDivElement | null>(null);

  $effect(() => {
    if (!launchMenuOpen) return;
    const onDocClick = (ev: MouseEvent) => {
      if (launchMenuEl && !launchMenuEl.contains(ev.target as Node)) {
        launchMenuOpen = false;
      }
    };
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') launchMenuOpen = false;
    };
    document.addEventListener('mousedown', onDocClick);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDocClick);
      document.removeEventListener('keydown', onKey);
    };
  });

  // Group packs cleanly by Factorio version (just like Prism collapsible groups)
  const groupedPacks = $derived.by(() => {
    const groups = new Map<string, PackSummary[]>();
    for (const p of packs) {
      const key = p.FactorioVersion ? `Factorio ${p.FactorioVersion}` : 'Ungrouped';
      const arr = groups.get(key) || [];
      arr.push(p);
      groups.set(key, arr);
    }
    return Array.from(groups.entries()).sort((a, b) =>
      b[0].localeCompare(a[0], undefined, { numeric: true })
    );
  });

  function toggleGroup(name: string) {
    collapsedGroups = { ...collapsedGroups, [name]: !collapsedGroups[name] };
  }

  // Deterministic warm icon tint per pack name so instances are visually distinct like Prism icons
  const tilePalettes = [
    { bg: '#3e3328', fg: '#e69b35', rim: '#6b5338' },
    { bg: '#2c3b2f', fg: '#86d156', rim: '#48664d' },
    { bg: '#283644', fg: '#6bb8f0', rim: '#3f5a73' },
    { bg: '#3a2d40', fg: '#c084fc', rim: '#5e4569' },
    { bg: '#422c2c', fg: '#f87171', rim: '#6e4545' },
  ];

  function paletteFor(id: string) {
    let h = 0;
    for (let i = 0; i < id.length; i++) h = (h * 31 + id.charCodeAt(i)) | 0;
    return tilePalettes[Math.abs(h) % tilePalettes.length];
  }

  function packAbbrev(name: string): string {
    const words = name.trim().split(/[\s+\-_]+/).filter(Boolean);
    if (words.length >= 2) return (words[0][0] + words[1][0]).toUpperCase();
    return name.slice(0, 2).toUpperCase();
  }

  async function handleLaunch(via?: string) {
    if (!selectedPack) return;
    launchMenuOpen = false;
    try {
      const res = await api.launchPack(selectedPack.ID, via);
      const viaText = res.via ? ` via ${res.via}` : '';
      store.notify(`Launched Factorio (PID ${res.pid}${viaText}).`, 'success');
      setTimeout(() => void store.refreshOverview(), 1500);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleActivate() {
    if (!selectedPack) return;
    try {
      await api.activatePack(selectedPack.ID);
      store.notify(`Activated "${selectedPack.Name}".`, 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleToggleIsolated() {
    if (!selectedPack) return;
    const next = !selectedPack.IsolatedSaves;
    try {
      await api.setIsolatedSaves(selectedPack.ID, next);
      store.notify(`Isolated saves ${next ? 'enabled' : 'disabled'} for ${selectedPack.Name}.`, 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleFixDeps() {
    if (!selectedPack) return;
    try {
      await api.fixDeps(selectedPack.ID);
      store.notify('Auto-fixing dependencies in background...', 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleDelete() {
    if (!selectedPack) return;
    if (!confirm(`Permanently delete modpack "${selectedPack.Name}"? (Cached zips remain in the pool.)`)) return;
    try {
      await api.deletePack(selectedPack.ID);
      store.notify(`Deleted modpack "${selectedPack.Name}".`, 'success');
      store.selectedPackId = null;
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  const issueCount = $derived(
    pkDetail?.manifest?.id === selectedPack?.ID ? (pkDetail?.health?.issues?.length ?? 0) : 0
  );
</script>

<div class="flex h-full min-h-0 flex-1 overflow-hidden bg-[#221f24]">
  <!-- Left/Center: Prism Instance Icon Grid -->
  <div class="flex-1 overflow-y-auto px-3 py-2.5 select-none">
    {#if packs.length === 0}
      <div class="flex h-full flex-col items-center justify-center gap-2 text-center">
        <p class="text-xs text-[#a9a2b0]">No modpack instances yet.</p>
        <button
          onclick={() => (store.modal = { type: 'create-pack' })}
          class="inline-flex h-7 items-center gap-1.5 rounded-[3px] border border-[#4a4351] bg-[#312c36] px-3 text-xs text-[#e5e1e8] hover:bg-[#3d3743] cursor-pointer"
        >
          <Plus class="h-3.5 w-3.5" />
          Add Instance
        </button>
      </div>
    {:else}
      <div class="space-y-4">
        {#each groupedPacks as [groupName, list] (groupName)}
          {@const collapsed = !!collapsedGroups[groupName]}
          <section>
            <!-- Prism Collapsible Group Header with Full-Width Rule -->
            <button
              onclick={() => toggleGroup(groupName)}
              class="mb-2.5 flex w-full items-center gap-1.5 text-left text-xs text-[#b7b0be] hover:text-white cursor-pointer"
            >
              {#if collapsed}
                <ChevronRight class="h-3.5 w-3.5 shrink-0 text-[#968f9e]" />
              {:else}
                <ChevronDown class="h-3.5 w-3.5 shrink-0 text-[#968f9e]" />
              {/if}
              <span class="shrink-0 font-mono text-[11px]">{groupName}</span>
              <span class="ml-1 h-px flex-1 bg-[#38323d]"></span>
            </button>

            {#if !collapsed}
              <div class="grid grid-cols-[repeat(auto-fill,minmax(94px,94px))] gap-x-2 gap-y-3 pl-1">
                {#each list as pack (pack.ID)}
                  {@const isSelected = selectedPack?.ID === pack.ID}
                  {@const pal = paletteFor(pack.ID)}
                  <button
                    onclick={() => store.highlightPack(pack.ID)}
                    ondblclick={() => store.openPackEditor(pack.ID)}
                    class="group flex flex-col items-center rounded-[4px] p-1.5 text-center transition cursor-pointer hover:bg-[#2c2830]"
                    title={`${pack.Name} — ${pack.EnabledMods}/${pack.TotalMods} mods (double-click to edit)`}
                  >
                    <!-- 48x48 Crisp Factorio Gear/Instance Tile Icon -->
                    <div
                      class="relative flex h-12 w-12 items-center justify-center rounded-[4px] border font-mono text-sm font-bold shadow-xs"
                      style={`background: ${pal.bg}; color: ${pal.fg}; border-color: ${pal.rim};`}
                    >
                      <svg
                        viewBox="0 0 24 24"
                        class="absolute inset-0 h-full w-full opacity-15"
                        fill="currentColor"
                        aria-hidden="true"
                      >
                        <path
                          d="M12 8.5a3.5 3.5 0 1 0 0 7 3.5 3.5 0 0 0 0-7Zm9.4 2.4-1.8-.4a7.6 7.6 0 0 0-.7-1.7l1-1.5a.8.8 0 0 0-.1-1l-1.5-1.5a.8.8 0 0 0-1-.1l-1.5 1a7.6 7.6 0 0 0-1.7-.7l-.4-1.8a.8.8 0 0 0-.8-.6h-2.1a.8.8 0 0 0-.8.6l-.4 1.8a7.6 7.6 0 0 0-1.7.7l-1.5-1a.8.8 0 0 0-1 .1L4.2 6.3a.8.8 0 0 0-.1 1l1 1.5a7.6 7.6 0 0 0-.7 1.7l-1.8.4a.8.8 0 0 0-.6.8v2.1c0 .4.3.7.6.8l1.8.4c.2.6.4 1.2.7 1.7l-1 1.5a.8.8 0 0 0 .1 1l1.5 1.5c.3.3.7.3 1 .1l1.5-1c.5.3 1.1.5 1.7.7l.4 1.8c.1.3.4.6.8.6h2.1c.4 0 .7-.3.8-.6l.4-1.8c.6-.2 1.2-.4 1.7-.7l1.5 1c.3.2.7.2 1-.1l1.5-1.5c.3-.3.3-.7.1-1l-1-1.5c.3-.5.5-1.1.7-1.7l1.8-.4c.3-.1.6-.4.6-.8v-2.1a.8.8 0 0 0-.6-.8Z"
                        />
                      </svg>
                      <span class="relative tracking-tight">{packAbbrev(pack.Name)}</span>

                      {#if pack.IsActive}
                        <span
                          class="absolute -top-1 -right-1 flex h-4 w-4 items-center justify-center rounded-full bg-[#221f24] ring-1 ring-[#3d3842]"
                          title="Active modpack"
                        >
                          <Star class="h-2.5 w-2.5 fill-[#e69b35] text-[#e69b35]" />
                        </span>
                      {/if}
                      {#if pack.IsolatedSaves}
                        <span
                          class="absolute -bottom-1 -right-1 flex h-4 w-4 items-center justify-center rounded-full bg-[#221f24] text-purple-300 ring-1 ring-[#3d3842]"
                          title="Isolated saves"
                        >
                          <HardDrive class="h-2.5 w-2.5" />
                        </span>
                      {/if}
                    </div>

                    <!-- Prism-Style Label (Green Highlight Pill when Selected!) -->
                    <span
                      class="mt-1.5 max-w-full break-words rounded-[2px] px-1.5 py-0.5 font-mono text-[11px] leading-tight {isSelected
                        ? 'bg-[#86d156] font-semibold text-[#161418]'
                        : 'text-[#ddd7e2]'}"
                    >
                      {pack.Name}
                    </span>
                    <span class="mt-0.5 font-mono text-[10px] text-[#8d8595] tabular-nums">
                      {pack.EnabledMods}/{pack.TotalMods}
                    </span>
                  </button>
                {/each}
              </div>
            {/if}
          </section>
        {/each}
      </div>
    {/if}
  </div>

  <!-- Right Panel: Exact Prism Launcher Vertical Action Sidebar -->
  <aside
    class="flex h-full w-[212px] shrink-0 flex-col border-l border-[#3d3842] bg-[#2b272e] select-none"
  >
    {#if selectedPack}
      {@const pal = paletteFor(selectedPack.ID)}
      <!-- Selected Instance Preview -->
      <div class="flex flex-col items-center border-b border-[#3d3842] px-3 py-4 text-center">
        <div
          class="relative flex h-14 w-14 items-center justify-center rounded-[4px] border font-mono text-lg font-bold"
          style={`background: ${pal.bg}; color: ${pal.fg}; border-color: ${pal.rim};`}
        >
          {packAbbrev(selectedPack.Name)}
          {#if selectedPack.IsActive}
            <span
              class="absolute -top-1 -right-1 flex h-4 w-4 items-center justify-center rounded-full bg-[#2b272e] ring-1 ring-[#4a4351]"
              title="Active modpack"
            >
              <Star class="h-2.5 w-2.5 fill-[#e69b35] text-[#e69b35]" />
            </span>
          {/if}
        </div>
        <div class="mt-2 max-w-full truncate font-mono text-xs font-semibold text-[#f0ecf4]" title={selectedPack.Name}>
          {selectedPack.Name}
        </div>
        <div class="mt-0.5 font-mono text-[10px] text-[#9b93a3] tabular-nums">
          Factorio {selectedPack.FactorioVersion} · {selectedPack.EnabledMods}/{selectedPack.TotalMods} mods
        </div>
      </div>

      <!-- Prism Vertical Action List -->
      <div class="flex-1 overflow-y-auto py-1.5">
        <!-- Split Launch Action with Dropdown -->
        <div class="relative" bind:this={launchMenuEl}>
          <div class="flex items-center">
            <button
              onclick={() => handleLaunch()}
              class="flex h-7 flex-1 items-center gap-2.5 px-3 text-left font-mono text-xs text-[#e5e1e8] hover:bg-[#3a3440] transition cursor-pointer"
              title={`Launch Factorio (${defaultVia})`}
            >
              <Play class="h-3.5 w-3.5 shrink-0 text-[#86d156]" />
              <span>Launch</span>
            </button>
            <button
              onclick={() => (launchMenuOpen = !launchMenuOpen)}
              aria-label="Choose launch method"
              aria-expanded={launchMenuOpen}
              class="flex h-7 w-7 shrink-0 items-center justify-center text-[#a9a2b0] hover:bg-[#3a3440] hover:text-white transition cursor-pointer"
              title="Launch method (Auto, Steam, Direct)"
            >
              <ChevronDown class="h-3.5 w-3.5" />
            </button>
          </div>

          {#if launchMenuOpen}
            <div
              class="absolute right-2 left-2 top-full z-40 mt-0.5 rounded-[4px] border border-[#4a4351] bg-[#242027] p-1 shadow-xl"
            >
              <button
                onclick={() => handleLaunch('auto')}
                class="flex w-full flex-col rounded-[3px] px-2 py-1.5 text-left hover:bg-[#36313b] cursor-pointer"
              >
                <div class="flex items-center justify-between text-[11px] font-medium text-[#ece8f0]">
                  <span>Auto (steam-run)</span>
                  {#if defaultVia === 'auto'}
                    <span class="font-mono text-[9px] text-[#86d156]">default</span>
                  {/if}
                </div>
                <span class="text-[10px] text-[#9b93a3]">Instant, FHS libs, no popup</span>
              </button>
              <button
                onclick={() => handleLaunch('steam')}
                class="flex w-full flex-col rounded-[3px] px-2 py-1.5 text-left hover:bg-[#36313b] cursor-pointer"
              >
                <div class="flex items-center justify-between text-[11px] font-medium text-[#ece8f0]">
                  <span>Launch via Steam</span>
                  {#if defaultVia === 'steam'}
                    <span class="font-mono text-[9px] text-[#86d156]">default</span>
                  {/if}
                </div>
                <span class="text-[10px] text-[#9b93a3]">Overlay, Cloud &amp; Steam options</span>
              </button>
              <button
                onclick={() => handleLaunch('direct')}
                class="flex w-full flex-col rounded-[3px] px-2 py-1.5 text-left hover:bg-[#36313b] cursor-pointer"
              >
                <div class="flex items-center justify-between text-[11px] font-medium text-[#ece8f0]">
                  <span>Launch Direct</span>
                  {#if defaultVia === 'direct' || defaultVia === 'none'}
                    <span class="font-mono text-[9px] text-[#86d156]">default</span>
                  {/if}
                </div>
                <span class="text-[10px] text-[#9b93a3]">Native binary directly</span>
              </button>
            </div>
          {/if}
        </div>

        <button
          onclick={handleActivate}
          disabled={selectedPack.IsActive}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs transition {selectedPack.IsActive
            ? 'text-[#7c7484] cursor-default'
            : 'text-[#e5e1e8] hover:bg-[#3a3440] cursor-pointer'}"
        >
          <Star class="h-3.5 w-3.5 shrink-0 {selectedPack.IsActive ? 'fill-[#e69b35] text-[#e69b35]' : 'text-[#b7b0be]'}" />
          <span>{selectedPack.IsActive ? 'Active' : 'Activate'}</span>
        </button>

        <div class="my-1.5 border-t border-[#3d3842]"></div>

        <button
          onclick={() => store.openPackEditor(selectedPack.ID, 'mods')}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[#e5e1e8] hover:bg-[#3a3440] transition cursor-pointer"
        >
          <SlidersHorizontal class="h-3.5 w-3.5 shrink-0 text-[#b7b0be]" />
          <span>Edit</span>
        </button>

        <button
          onclick={() => store.openUpdatesModal()}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[#e5e1e8] hover:bg-[#3a3440] transition cursor-pointer"
        >
          <ArrowUpCircle class="h-3.5 w-3.5 shrink-0 text-[#e69b35]" />
          <span>Check Updates</span>
        </button>

        <button
          onclick={() => (store.modal = { type: 'create-snapshot' })}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[#e5e1e8] hover:bg-[#3a3440] transition cursor-pointer"
        >
          <Camera class="h-3.5 w-3.5 shrink-0 text-[#b7b0be]" />
          <span>Snapshot</span>
        </button>

        <button
          onclick={() => (store.modal = { type: 'clone-pack' })}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[#e5e1e8] hover:bg-[#3a3440] transition cursor-pointer"
        >
          <Copy class="h-3.5 w-3.5 shrink-0 text-[#b7b0be]" />
          <span>Copy</span>
        </button>

        <button
          onclick={handleToggleIsolated}
          class="flex h-7 w-full items-center justify-between gap-2 px-3 text-left font-mono text-xs text-[#e5e1e8] hover:bg-[#3a3440] transition cursor-pointer"
          title="Toggle Steam Cloud-safe isolated saves (--config)"
        >
          <span class="flex items-center gap-2.5">
            <HardDrive class="h-3.5 w-3.5 shrink-0 {selectedPack.IsolatedSaves ? 'text-purple-300' : 'text-[#b7b0be]'}" />
            <span>Isolated Saves</span>
          </span>
          <span class="text-[10px] {selectedPack.IsolatedSaves ? 'text-purple-300' : 'text-[#7c7484]'}">
            {selectedPack.IsolatedSaves ? 'On' : 'Off'}
          </span>
        </button>

        <div class="my-1.5 border-t border-[#3d3842]"></div>

        <button
          onclick={handleDelete}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[#e5e1e8] hover:bg-red-500/20 hover:text-red-300 transition cursor-pointer"
        >
          <Trash2 class="h-3.5 w-3.5 shrink-0 text-[#b7b0be]" />
          <span>Delete</span>
        </button>

        {#if issueCount > 0}
          <div class="mx-2.5 mt-3 rounded-[3px] border border-amber-500/35 bg-amber-500/10 p-2 text-[11px] text-amber-200">
            <div class="flex items-center gap-1.5 font-medium">
              <AlertTriangle class="h-3 w-3 shrink-0 text-amber-400" />
              <span>{issueCount} dep issue(s)</span>
            </div>
            <button
              onclick={handleFixDeps}
              class="mt-1.5 inline-flex h-6 w-full items-center justify-center gap-1 rounded-[3px] bg-[#e69b35] text-[11px] font-semibold text-[#1a161c] hover:brightness-110 cursor-pointer"
            >
              <Wrench class="h-3 w-3" />
              Auto-Fix
            </button>
          </div>
        {/if}
      </div>
    {:else}
      <div class="p-4 text-center text-xs text-[#8d8595]">Select an instance</div>
    {/if}
  </aside>
</div>
