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
    ImagePlus,
    FolderTree,
    FolderOpen,
    Upload,
    GitCompare,
    RefreshCw,
    ScrollText,
    FileText,
    X,
  } from '@lucide/svelte';
  import { api, packIconUrl } from '../lib/api';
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
  let folderMenuOpen = $state(false);
  let folderMenuEl = $state<HTMLDivElement | null>(null);
  let iconInputEl = $state<HTMLInputElement | null>(null);
  let brokenPackIcons = $state<Record<string, boolean>>({});

  $effect(() => {
    if (!launchMenuOpen && !folderMenuOpen) return;
    const onDocClick = (ev: MouseEvent) => {
      if (launchMenuOpen && launchMenuEl && !launchMenuEl.contains(ev.target as Node)) {
        launchMenuOpen = false;
      }
      if (folderMenuOpen && folderMenuEl && !folderMenuEl.contains(ev.target as Node)) {
        folderMenuOpen = false;
      }
    };
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') {
        launchMenuOpen = false;
        folderMenuOpen = false;
      }
    };
    document.addEventListener('mousedown', onDocClick);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDocClick);
      document.removeEventListener('keydown', onKey);
    };
  });

  async function handleOpenFolder(target: 'pack' | 'mods' | 'logs' | 'saves' = 'pack') {
    if (!selectedPack) return;
    folderMenuOpen = false;
    try {
      const res = await api.openPackFolder(selectedPack.ID, target);
      store.notify(`Opened ${res.opened}`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  // Group packs by custom Prism Group first, or fall back to Factorio version
  const groupedPacks = $derived.by(() => {
    const groups = new Map<string, PackSummary[]>();
    for (const p of packs) {
      const custom = (p.Group || '').trim();
      const key = custom || (p.FactorioVersion ? `Factorio ${p.FactorioVersion}` : 'Ungrouped');
      const arr = groups.get(key) || [];
      arr.push(p);
      groups.set(key, arr);
    }
    return Array.from(groups.entries()).sort((a, b) => {
      if (a[0] === 'Ungrouped') return 1;
      if (b[0] === 'Ungrouped') return -1;
      return a[0].localeCompare(b[0], undefined, { numeric: true });
    });
  });

  function toggleGroup(name: string) {
    collapsedGroups = { ...collapsedGroups, [name]: !collapsedGroups[name] };
  }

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

  function triggerIconUpload() {
    if (!selectedPack || !iconInputEl) return;
    iconInputEl.value = '';
    iconInputEl.click();
  }

  async function onIconFileChange(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    if (!file || !selectedPack) return;
    if (file.size > 8 * 1024 * 1024) {
      store.notify('Pack image must be 8 MiB or smaller.', 'error');
      return;
    }
    const reader = new FileReader();
    reader.onload = async () => {
      const dataUrl = typeof reader.result === 'string' ? reader.result : '';
      if (!dataUrl || !selectedPack) return;
      try {
        await api.setPackIcon(selectedPack.ID, dataUrl);
        brokenPackIcons = { ...brokenPackIcons, [selectedPack.ID]: false };
        store.notify(`Updated icon for "${selectedPack.Name}".`, 'success');
        await store.refreshAll();
      } catch (err) {
        store.notify((err as Error).message, 'error');
      }
    };
    reader.readAsDataURL(file);
  }

  async function handleClearIcon() {
    if (!selectedPack) return;
    try {
      await api.deletePackIcon(selectedPack.ID);
      store.notify(`Reset icon for "${selectedPack.Name}".`, 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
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

<input
  bind:this={iconInputEl}
  type="file"
  accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml"
  onchange={onIconFileChange}
  class="hidden"
/>

<div class="flex h-full min-h-0 flex-1 overflow-hidden bg-[var(--t-bg)]">
  <!-- Left/Center: Prism Instance Icon Grid -->
  <div class="flex-1 overflow-y-auto px-3 py-2.5 select-none">
    {#if packs.length === 0}
      <div class="flex h-full flex-col items-center justify-center gap-2 text-center">
        <p class="text-xs text-[var(--t-muted)]">No modpack instances yet.</p>
        <button
          onclick={() => (store.modal = { type: 'create-pack' })}
          class="inline-flex h-7 items-center gap-1.5 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-3 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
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
              class="mb-2.5 flex w-full items-center gap-1.5 text-left text-xs text-[var(--t-muted)] hover:text-[var(--t-text)] cursor-pointer"
            >
              {#if collapsed}
                <ChevronRight class="h-3.5 w-3.5 shrink-0" />
              {:else}
                <ChevronDown class="h-3.5 w-3.5 shrink-0" />
              {/if}
              <span class="shrink-0 font-mono text-[11px]">{groupName}</span>
              <span class="ml-1 h-px flex-1 bg-[var(--t-border)]"></span>
            </button>

            {#if !collapsed}
              <div class="grid grid-cols-[repeat(auto-fill,minmax(94px,94px))] gap-x-2 gap-y-3 pl-1">
                {#each list as pack (pack.ID)}
                  {@const isSelected = selectedPack?.ID === pack.ID}
                  {@const pal = paletteFor(pack.ID)}
                  {@const hasCustomIcon = pack.HasIcon && !brokenPackIcons[pack.ID]}
                  <button
                    onclick={() => store.highlightPack(pack.ID)}
                    ondblclick={() => store.openPackEditor(pack.ID)}
                    class="group flex flex-col items-center rounded-[4px] p-1.5 text-center transition cursor-pointer hover:bg-[var(--t-hover)]/60"
                    title={`${pack.Name} — ${pack.EnabledMods}/${pack.TotalMods} mods (double-click to edit)`}
                  >
                    <!-- 48x48 Custom Pack Image OR Crisp Factorio Gear Tile -->
                    <div
                      class="relative flex h-12 w-12 items-center justify-center rounded-[4px] border font-mono text-sm font-bold overflow-visible"
                      style={hasCustomIcon
                        ? `background: var(--t-well); border-color: var(--t-border);`
                        : `background: ${pal.bg}; color: ${pal.fg}; border-color: ${pal.rim};`}
                    >
                      {#if hasCustomIcon}
                        <img
                          src={packIconUrl(pack.ID, pack.IconUpdatedAt)}
                          alt=""
                          onerror={() => (brokenPackIcons = { ...brokenPackIcons, [pack.ID]: true })}
                          class="h-full w-full rounded-[3px] object-cover"
                        />
                      {:else}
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
                      {/if}

                      {#if pack.IsActive}
                        <span
                          class="absolute -top-1 -right-1 flex h-4 w-4 items-center justify-center rounded-full bg-[var(--t-bg)] ring-1 ring-[var(--t-border)]"
                          title="Active modpack"
                        >
                          <Star class="h-2.5 w-2.5 fill-[var(--t-secondary)] text-[var(--t-secondary)]" />
                        </span>
                      {/if}
                      {#if pack.IsolatedSaves}
                        <span
                          class="absolute -bottom-1 -right-1 flex h-4 w-4 items-center justify-center rounded-full bg-[var(--t-bg)] text-purple-300 ring-1 ring-[var(--t-border)]"
                          title="Isolated saves"
                        >
                          <HardDrive class="h-2.5 w-2.5" />
                        </span>
                      {/if}
                    </div>

                    <!-- Prism-Style Label -->
                    <span
                      class="mt-1.5 max-w-full break-words rounded-[2px] px-1.5 py-0.5 font-mono text-[11px] leading-tight {isSelected
                        ? 'bg-[var(--t-accent)] font-semibold text-[var(--t-accent-text)]'
                        : 'text-[var(--t-text)]'}"
                    >
                      {pack.Name}
                    </span>
                    <span class="mt-0.5 font-mono text-[10px] text-[var(--t-muted)] tabular-nums">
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
    class="flex h-full w-[212px] shrink-0 flex-col border-l border-[var(--t-border)] bg-[var(--t-surface)] select-none"
  >
    {#if selectedPack}
      {@const pal = paletteFor(selectedPack.ID)}
      {@const hasCustomIcon = selectedPack.HasIcon && !brokenPackIcons[selectedPack.ID]}
      <!-- Selected Instance Preview (click icon to change custom image!) -->
      <div class="flex flex-col items-center border-b border-[var(--t-border)] px-3 py-3.5 text-center">
        <button
          onclick={triggerIconUpload}
          class="group relative flex h-14 w-14 items-center justify-center rounded-[4px] border font-mono text-lg font-bold cursor-pointer overflow-hidden"
          style={hasCustomIcon
            ? `background: var(--t-well); border-color: var(--t-border);`
            : `background: ${pal.bg}; color: ${pal.fg}; border-color: ${pal.rim};`}
          title="Click to set a custom pack image"
        >
          {#if hasCustomIcon}
            <img
              src={packIconUrl(selectedPack.ID, selectedPack.IconUpdatedAt)}
              alt=""
              onerror={() => (brokenPackIcons = { ...brokenPackIcons, [selectedPack.ID]: true })}
              class="h-full w-full object-cover"
            />
          {:else}
            <span>{packAbbrev(selectedPack.Name)}</span>
          {/if}
          <span
            class="absolute inset-0 flex items-center justify-center bg-black/60 opacity-0 group-hover:opacity-100 transition"
          >
            <ImagePlus class="h-4 w-4 text-white" />
          </span>
        </button>

        <div class="mt-2 max-w-full truncate font-mono text-xs font-semibold text-[var(--t-text)]" title={selectedPack.Name}>
          {selectedPack.Name}
        </div>
        <div class="mt-0.5 font-mono text-[10px] text-[var(--t-muted)] tabular-nums">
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
              class="flex h-7 flex-1 items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
              title={`Launch Factorio (${defaultVia})`}
            >
              <Play class="h-3.5 w-3.5 shrink-0 text-[var(--t-accent)]" />
              <span>Launch</span>
            </button>
            <button
              onclick={() => (launchMenuOpen = !launchMenuOpen)}
              aria-label="Choose launch method"
              aria-expanded={launchMenuOpen}
              class="flex h-7 w-7 shrink-0 items-center justify-center text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] transition cursor-pointer"
              title="Launch method (Auto, Steam, Direct)"
            >
              <ChevronDown class="h-3.5 w-3.5" />
            </button>
          </div>

          {#if launchMenuOpen}
            <div
              class="absolute right-2 left-2 top-full z-40 mt-0.5 rounded-[4px] border border-[var(--t-border)] bg-[var(--t-bg)] p-1 shadow-xl"
            >
              <button
                onclick={() => handleLaunch('auto')}
                class="flex w-full flex-col rounded-[3px] px-2 py-1.5 text-left hover:bg-[var(--t-hover)] cursor-pointer"
              >
                <div class="flex items-center justify-between text-[11px] font-medium text-[var(--t-text)]">
                  <span>Auto (steam-run)</span>
                  {#if defaultVia === 'auto'}
                    <span class="font-mono text-[9px] text-[var(--t-accent)]">default</span>
                  {/if}
                </div>
                <span class="text-[10px] text-[var(--t-muted)]">Instant, FHS libs, no popup</span>
              </button>
              <button
                onclick={() => handleLaunch('steam')}
                class="flex w-full flex-col rounded-[3px] px-2 py-1.5 text-left hover:bg-[var(--t-hover)] cursor-pointer"
              >
                <div class="flex items-center justify-between text-[11px] font-medium text-[var(--t-text)]">
                  <span>Launch via Steam</span>
                  {#if defaultVia === 'steam'}
                    <span class="font-mono text-[9px] text-[var(--t-accent)]">default</span>
                  {/if}
                </div>
                <span class="text-[10px] text-[var(--t-muted)]">Overlay, Cloud &amp; Steam options</span>
              </button>
              <button
                onclick={() => handleLaunch('direct')}
                class="flex w-full flex-col rounded-[3px] px-2 py-1.5 text-left hover:bg-[var(--t-hover)] cursor-pointer"
              >
                <div class="flex items-center justify-between text-[11px] font-medium text-[var(--t-text)]">
                  <span>Launch Direct</span>
                  {#if defaultVia === 'direct' || defaultVia === 'none'}
                    <span class="font-mono text-[9px] text-[var(--t-accent)]">default</span>
                  {/if}
                </div>
                <span class="text-[10px] text-[var(--t-muted)]">Native binary directly</span>
              </button>
            </div>
          {/if}
        </div>

        <button
          onclick={handleActivate}
          disabled={selectedPack.IsActive}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs transition {selectedPack.IsActive
            ? 'text-[var(--t-muted)] cursor-default'
            : 'text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer'}"
        >
          <Star class="h-3.5 w-3.5 shrink-0 {selectedPack.IsActive ? 'fill-[var(--t-secondary)] text-[var(--t-secondary)]' : 'text-[var(--t-muted)]'}" />
          <span>{selectedPack.IsActive ? 'Active' : 'Activate'}</span>
        </button>

        <div class="my-1.5 border-t border-[var(--t-border)]"></div>

        <button
          onclick={() => store.openPackEditor(selectedPack.ID, 'mods')}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
        >
          <SlidersHorizontal class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
          <span>Edit</span>
        </button>

        <button
          onclick={() => store.openPackEditor(selectedPack.ID, 'logs')}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
        >
          <ScrollText class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
          <span>Factorio Log</span>
        </button>

        <button
          onclick={() => store.openPackEditor(selectedPack.ID, 'notes')}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
        >
          <FileText class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
          <span>Notes</span>
        </button>

        <button
          onclick={() => (store.modal = { type: 'change-group' })}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
        >
          <FolderTree class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
          <span>Change Group</span>
        </button>

        <div class="flex items-center">
          <button
            onclick={triggerIconUpload}
            class="flex h-7 flex-1 items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
          >
            <ImagePlus class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
            <span>Change Icon</span>
          </button>
          {#if selectedPack.HasIcon}
            <button
              onclick={handleClearIcon}
              class="flex h-7 w-7 shrink-0 items-center justify-center text-[var(--t-muted)] hover:bg-red-500/20 hover:text-red-300 cursor-pointer"
              title="Reset to default icon"
            >
              <X class="h-3 w-3" />
            </button>
          {/if}
        </div>

        <!-- Prism Split Folder Action -->
        <div class="relative" bind:this={folderMenuEl}>
          <div class="flex items-center">
            <button
              onclick={() => handleOpenFolder('pack')}
              class="flex h-7 flex-1 items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
              title="Open modpack folder in file manager"
            >
              <FolderOpen class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
              <span>Folder</span>
            </button>
            <button
              onclick={() => (folderMenuOpen = !folderMenuOpen)}
              aria-label="Choose folder to open"
              class="flex h-7 w-7 shrink-0 items-center justify-center text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] transition cursor-pointer"
              title="Open Pack, Mods, Logs, or Saves folder"
            >
              <ChevronDown class="h-3.5 w-3.5" />
            </button>
          </div>
          {#if folderMenuOpen}
            <div
              class="absolute right-2 left-2 top-full z-40 mt-0.5 rounded-[4px] border border-[var(--t-border)] bg-[var(--t-bg)] p-1 shadow-xl"
            >
              <button
                onclick={() => handleOpenFolder('pack')}
                class="flex w-full items-center gap-2 rounded-[3px] px-2 py-1 text-left font-mono text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
              >
                Pack Folder
              </button>
              <button
                onclick={() => handleOpenFolder('mods')}
                class="flex w-full items-center gap-2 rounded-[3px] px-2 py-1 text-left font-mono text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
              >
                Mods Folder
              </button>
              <button
                onclick={() => handleOpenFolder('logs')}
                class="flex w-full items-center gap-2 rounded-[3px] px-2 py-1 text-left font-mono text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
              >
                Logs Folder
              </button>
              <button
                onclick={() => handleOpenFolder('saves')}
                class="flex w-full items-center gap-2 rounded-[3px] px-2 py-1 text-left font-mono text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
              >
                Saves Folder
              </button>
            </div>
          {/if}
        </div>

        <button
          onclick={() => (store.modal = { type: 'export-pack' })}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
        >
          <Upload class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
          <span>Export</span>
        </button>

        <button
          onclick={() => (store.modal = { type: 'sync-save' })}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
          title="Match this pack's mods and versions to a Factorio .zip save"
        >
          <RefreshCw class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
          <span>Sync to Save</span>
        </button>

        {#if packs.length >= 2}
          <button
            onclick={() => store.openPackDiffModal()}
            class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
            title="Compare mods & settings with another modpack"
          >
            <GitCompare class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
            <span>Compare</span>
          </button>
        {/if}

        <button
          onclick={() => store.openUpdatesModal()}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
        >
          <ArrowUpCircle class="h-3.5 w-3.5 shrink-0 text-[var(--t-secondary)]" />
          <span>Check Updates</span>
        </button>

        <button
          onclick={() => (store.modal = { type: 'create-snapshot' })}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
        >
          <Camera class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
          <span>Snapshot</span>
        </button>

        <button
          onclick={() => (store.modal = { type: 'clone-pack' })}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
        >
          <Copy class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
          <span>Copy</span>
        </button>

        <button
          onclick={handleToggleIsolated}
          class="flex h-7 w-full items-center justify-between gap-2 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
          title="Toggle Steam Cloud-safe isolated saves (--config)"
        >
          <span class="flex items-center gap-2.5">
            <HardDrive class="h-3.5 w-3.5 shrink-0 {selectedPack.IsolatedSaves ? 'text-purple-300' : 'text-[var(--t-muted)]'}" />
            <span>Isolated Saves</span>
          </span>
          <span class="text-[10px] {selectedPack.IsolatedSaves ? 'text-purple-300' : 'text-[var(--t-muted)]'}">
            {selectedPack.IsolatedSaves ? 'On' : 'Off'}
          </span>
        </button>

        <div class="my-1.5 border-t border-[var(--t-border)]"></div>

        <button
          onclick={handleDelete}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-red-500/20 hover:text-red-300 transition cursor-pointer"
        >
          <Trash2 class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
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
              class="mt-1.5 inline-flex h-6 w-full items-center justify-center gap-1 rounded-[3px] bg-[var(--t-secondary)] text-[11px] font-semibold text-[#1a161c] hover:brightness-110 cursor-pointer"
            >
              <Wrench class="h-3 w-3" />
              Auto-Fix
            </button>
          </div>
        {/if}
      </div>
    {:else}
      <div class="p-4 text-center text-xs text-[var(--t-muted)]">Select an instance</div>
    {/if}
  </aside>
</div>
