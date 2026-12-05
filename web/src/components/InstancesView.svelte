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
    ExternalLink,
    ArrowUpDown,
    Clock,
  } from '@lucide/svelte';
  import { api, packIconUrl } from '../lib/api';
  import { fmtPlaytime, fmtRelativeTime } from '../lib/format';
  import { store } from '../lib/store.svelte';
  import type { PackSummary } from '../lib/types';

  type SortMode = 'name' | 'last_played' | 'playtime' | 'mods';

  const ov = $derived(store.overview);
  const packs = $derived(ov?.packs || []);
  const runningMap = $derived(ov?.running_packs || {});
  const selectedPack = $derived(
    packs.find((p) => p.ID === store.selectedPackId) ?? packs[0] ?? null
  );
  const selectedRunning = $derived(
    selectedPack ? runningMap[selectedPack.ID] ?? (selectedPack.Running ? { pack_id: selectedPack.ID, pid: selectedPack.RunningPID || 0, started_at: '', via: '' } : null) : null
  );
  const pkDetail = $derived(store.pack);
  const defaultVia = $derived((ov?.config?.launch_wrapper || '').trim() || 'auto');

  let sortMode = $state<SortMode>('name');
  let collapsedGroups = $state<Record<string, boolean>>({});
  let launchMenuOpen = $state(false);
  let launchMenuEl = $state<HTMLDivElement | null>(null);
  let folderMenuOpen = $state(false);
  let folderMenuEl = $state<HTMLDivElement | null>(null);
  let shortcutMenuOpen = $state(false);
  let shortcutMenuEl = $state<HTMLDivElement | null>(null);
  let iconInputEl = $state<HTMLInputElement | null>(null);
  let brokenPackIcons = $state<Record<string, boolean>>({});

  // Drag-to-group state
  let draggingPackId = $state<string | null>(null);
  let dropTargetGroup = $state<string | null>(null);

  // Right-click context menu state
  let ctxMenu = $state<{ pack: PackSummary; x: number; y: number } | null>(null);
  let ctxMenuEl = $state<HTMLDivElement | null>(null);

  $effect(() => {
    if (!launchMenuOpen && !folderMenuOpen && !shortcutMenuOpen && !ctxMenu) return;
    const onDocClick = (ev: MouseEvent) => {
      if (launchMenuOpen && launchMenuEl && !launchMenuEl.contains(ev.target as Node)) {
        launchMenuOpen = false;
      }
      if (folderMenuOpen && folderMenuEl && !folderMenuEl.contains(ev.target as Node)) {
        folderMenuOpen = false;
      }
      if (shortcutMenuOpen && shortcutMenuEl && !shortcutMenuEl.contains(ev.target as Node)) {
        shortcutMenuOpen = false;
      }
      if (ctxMenu && ctxMenuEl && !ctxMenuEl.contains(ev.target as Node)) {
        ctxMenu = null;
      }
    };
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') {
        launchMenuOpen = false;
        folderMenuOpen = false;
        shortcutMenuOpen = false;
        ctxMenu = null;
      }
    };
    document.addEventListener('mousedown', onDocClick);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDocClick);
      document.removeEventListener('keydown', onKey);
    };
  });

  async function handleOpenFolder(target: 'pack' | 'mods' | 'logs' | 'saves' = 'pack', packId?: string) {
    const id = packId || selectedPack?.ID;
    if (!id) return;
    folderMenuOpen = false;
    ctxMenu = null;
    try {
      const res = await api.openPackFolder(id, target);
      store.notify(`Opened ${res.opened}`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  function comparePacks(a: PackSummary, b: PackSummary): number {
    switch (sortMode) {
      case 'last_played': {
        const ta = a.LastPlayed ? Date.parse(a.LastPlayed) || 0 : 0;
        const tb = b.LastPlayed ? Date.parse(b.LastPlayed) || 0 : 0;
        if (ta !== tb) return tb - ta;
        return a.Name.localeCompare(b.Name, undefined, { numeric: true });
      }
      case 'playtime': {
        const pa = a.PlaytimeSeconds || 0;
        const pb = b.PlaytimeSeconds || 0;
        if (pa !== pb) return pb - pa;
        return a.Name.localeCompare(b.Name, undefined, { numeric: true });
      }
      case 'mods': {
        if (a.EnabledMods !== b.EnabledMods) return b.EnabledMods - a.EnabledMods;
        return a.Name.localeCompare(b.Name, undefined, { numeric: true });
      }
      default:
        return a.Name.localeCompare(b.Name, undefined, { numeric: true });
    }
  }

  // Group packs by custom Prism Group first, or fall back to Factorio version
  const groupedPacks = $derived.by(() => {
    const groups = new Map<string, { isCustom: boolean; packs: PackSummary[] }>();
    for (const p of packs) {
      const custom = (p.Group || '').trim();
      const key = custom || (p.FactorioVersion ? `Factorio ${p.FactorioVersion}` : 'Ungrouped');
      const cur = groups.get(key) || { isCustom: !!custom, packs: [] };
      cur.packs.push(p);
      if (custom) cur.isCustom = true;
      groups.set(key, cur);
    }
    return Array.from(groups.entries())
      .map(([name, info]) => ({
        name,
        isCustom: info.isCustom,
        list: [...info.packs].sort(comparePacks),
      }))
      .sort((a, b) => {
        if (a.name === 'Ungrouped') return 1;
        if (b.name === 'Ungrouped') return -1;
        return a.name.localeCompare(b.name, undefined, { numeric: true });
      });
  });

  function onCardContextMenu(pack: PackSummary, e: MouseEvent) {
    e.preventDefault();
    store.highlightPack(pack.ID);
    const menuW = 196;
    const menuH = 340;
    const x = Math.min(e.clientX, Math.max(8, window.innerWidth - menuW - 8));
    const y = Math.min(e.clientY, Math.max(8, window.innerHeight - menuH - 8));
    ctxMenu = { pack, x, y };
  }

  function onPackDragStart(pack: PackSummary, e: DragEvent) {
    draggingPackId = pack.ID;
    e.dataTransfer?.setData('text/plain', pack.ID);
    if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move';
  }

  function onPackDragEnd() {
    draggingPackId = null;
    dropTargetGroup = null;
  }

  async function onDropIntoGroup(targetGroup: string, isAutoGroup: boolean) {
    const id = draggingPackId;
    draggingPackId = null;
    dropTargetGroup = null;
    if (!id) return;
    const newGroup = isAutoGroup ? '' : targetGroup;
    try {
      await api.updatePackMeta(id, { group: newGroup });
      store.notify(newGroup ? `Moved pack to "${newGroup}".` : 'Moved pack to default version group.', 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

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

  async function handleLaunch(via?: string, packId?: string) {
    const id = packId || selectedPack?.ID;
    if (!id) return;
    launchMenuOpen = false;
    ctxMenu = null;
    try {
      const res = await api.launchPack(id, via);
      const viaText = res.via ? ` via ${res.via}` : '';
      store.notify(`Launched Factorio (PID ${res.pid}${viaText}).`, 'success');
      setTimeout(() => void store.refreshAll(), 1000);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleKill(packId?: string) {
    const id = packId || selectedPack?.ID;
    if (!id) return;
    ctxMenu = null;
    try {
      await api.killPack(id);
      store.notify(`Terminated running Factorio for ${id}.`, 'warn');
      setTimeout(() => void store.refreshAll(), 800);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleCreateShortcut(target: 'applications' | 'desktop' = 'applications', packId?: string) {
    const id = packId || selectedPack?.ID;
    if (!id) return;
    shortcutMenuOpen = false;
    ctxMenu = null;
    try {
      const res = await api.createShortcut(id, target);
      store.notify(`Created shortcut: ${res.path}`, 'success');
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
  <div class="flex min-w-0 flex-1 flex-col overflow-hidden">
    {#if packs.length > 0}
      <div
        class="flex h-7 shrink-0 items-center justify-between border-b border-[var(--t-border)] bg-[var(--t-surface)]/70 px-3 text-[11px] text-[var(--t-muted)] select-none"
      >
        <div class="flex items-center gap-2 font-mono text-[10px]">
          <span>{packs.length} instance{packs.length === 1 ? '' : 's'}</span>
          {#if draggingPackId}
            <span
              role="region"
              aria-label="Ungroup drop target"
              ondragover={(e) => {
                e.preventDefault();
                dropTargetGroup = '__ungroup__';
              }}
              ondragleave={() => {
                if (dropTargetGroup === '__ungroup__') dropTargetGroup = null;
              }}
              ondrop={(e) => {
                e.preventDefault();
                void onDropIntoGroup('', true);
              }}
              class="rounded-[3px] border border-dashed px-2 py-0.5 text-[10px] transition {dropTargetGroup === '__ungroup__'
                ? 'border-[var(--t-accent)] bg-[var(--t-accent)]/20 text-[var(--t-accent)]'
                : 'border-[var(--t-border)] text-[var(--t-text)]'}"
            >
              Drop here to ungroup (auto by version)
            </span>
          {/if}
        </div>
        <div class="flex items-center gap-1.5">
          <ArrowUpDown class="h-3 w-3 text-[var(--t-muted)]" />
          <select
            bind:value={sortMode}
            title="Sort instances"
            class="h-5 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-1.5 font-mono text-[10px] text-[var(--t-text)] focus:outline-none cursor-pointer"
          >
            <option value="name">Name</option>
            <option value="last_played">Last Played</option>
            <option value="playtime">Playtime</option>
            <option value="mods">Mods</option>
          </select>
        </div>
      </div>
    {/if}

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
          {#each groupedPacks as grp (grp.name)}
            {@const groupName = grp.name}
            {@const list = grp.list}
            {@const collapsed = !!collapsedGroups[groupName]}
            {@const isDropHover = dropTargetGroup === groupName}
            <div
              role="region"
              aria-label={`Group ${groupName}`}
              ondragover={(e) => {
                if (!draggingPackId) return;
                e.preventDefault();
                dropTargetGroup = groupName;
              }}
              ondragleave={() => {
                if (dropTargetGroup === groupName) dropTargetGroup = null;
              }}
              ondrop={(e) => {
                if (!draggingPackId) return;
                e.preventDefault();
                void onDropIntoGroup(groupName, !grp.isCustom);
              }}
              class="rounded-[4px] transition {isDropHover ? 'bg-[var(--t-accent)]/10 ring-1 ring-[var(--t-accent)]' : ''}"
            >
              <!-- Prism Collapsible Group Header with Full-Width Rule -->
              <button
                onclick={() => toggleGroup(groupName)}
                class="mb-2.5 flex w-full items-center gap-1.5 rounded-[3px] px-1 py-0.5 text-left text-xs text-[var(--t-muted)] hover:text-[var(--t-text)] cursor-pointer"
              >
                {#if collapsed}
                  <ChevronRight class="h-3.5 w-3.5 shrink-0" />
                {:else}
                  <ChevronDown class="h-3.5 w-3.5 shrink-0" />
                {/if}
                <span class="shrink-0 font-mono text-[11px]">{groupName}</span>
                {#if isDropHover}
                  <span class="font-mono text-[10px] text-[var(--t-accent)]">· drop to move here</span>
                {/if}
                <span class="ml-1 h-px flex-1 bg-[var(--t-border)]"></span>
              </button>

              {#if !collapsed}
                <div class="grid grid-cols-[repeat(auto-fill,minmax(94px,94px))] gap-x-2 gap-y-3 pl-1">
                  {#each list as pack (pack.ID)}
                    {@const isSelected = selectedPack?.ID === pack.ID}
                    {@const isRunning = !!(runningMap[pack.ID] || pack.Running)}
                    {@const pal = paletteFor(pack.ID)}
                    {@const hasCustomIcon = pack.HasIcon && !brokenPackIcons[pack.ID]}
                    <button
                      draggable="true"
                      ondragstart={(e) => onPackDragStart(pack, e)}
                      ondragend={onPackDragEnd}
                      oncontextmenu={(e) => onCardContextMenu(pack, e)}
                      onclick={() => store.highlightPack(pack.ID)}
                      ondblclick={() => store.openPackEditor(pack.ID)}
                      class="group flex flex-col items-center rounded-[4px] p-1.5 text-center transition cursor-pointer hover:bg-[var(--t-hover)]/60"
                      title={`${pack.Name} — ${pack.EnabledMods}/${pack.TotalMods} mods (double-click to edit, right-click for menu, drag onto group)`}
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

                        {#if isRunning}
                          <span
                            class="absolute -top-1 -left-1 flex h-3.5 w-3.5 items-center justify-center rounded-full bg-[var(--t-bg)] ring-1 ring-emerald-500/70"
                            title="Factorio running"
                          >
                            <span class="h-2 w-2 rounded-full bg-emerald-400 animate-pulse"></span>
                          </span>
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
            </div>
          {/each}
        </div>
      {/if}
    </div>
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
        {#if (selectedPack.PlaytimeSeconds || 0) > 0 || selectedPack.LastPlayed}
          <div class="mt-0.5 flex items-center gap-1 font-mono text-[10px] text-[var(--t-muted)] tabular-nums">
            <Clock class="h-2.5 w-2.5" />
            <span>{fmtPlaytime(selectedPack.PlaytimeSeconds)}</span>
            {#if selectedPack.LastPlayed && fmtRelativeTime(selectedPack.LastPlayed) !== 'Never'}
              <span>· {fmtRelativeTime(selectedPack.LastPlayed)}</span>
            {/if}
          </div>
        {/if}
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

        <!-- Prism × Kill Action -->
        <button
          onclick={() => handleKill()}
          disabled={!selectedRunning}
          class="flex h-7 w-full items-center gap-2.5 px-3 text-left font-mono text-xs transition {selectedRunning
            ? 'text-red-300 hover:bg-red-500/20 cursor-pointer'
            : 'text-[var(--t-muted)]/50 cursor-default'}"
          title={selectedRunning ? `Kill running Factorio (PID ${selectedRunning.pid})` : 'Instance not running'}
        >
          <X class="h-3.5 w-3.5 shrink-0" />
          <span>{selectedRunning ? `Kill (${selectedRunning.pid})` : 'Kill'}</span>
        </button>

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

        <!-- Prism Create Shortcut Action -->
        <div class="relative" bind:this={shortcutMenuEl}>
          <div class="flex items-center">
            <button
              onclick={() => handleCreateShortcut('applications')}
              class="flex h-7 flex-1 items-center gap-2.5 px-3 text-left font-mono text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] transition cursor-pointer"
              title="Create OS application menu shortcut for this pack"
            >
              <ExternalLink class="h-3.5 w-3.5 shrink-0 text-[var(--t-muted)]" />
              <span>Create Shortcut</span>
            </button>
            <button
              onclick={() => (shortcutMenuOpen = !shortcutMenuOpen)}
              aria-label="Shortcut target"
              class="flex h-7 w-7 shrink-0 items-center justify-center text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] transition cursor-pointer"
              title="Choose Application Menu or Desktop"
            >
              <ChevronDown class="h-3.5 w-3.5" />
            </button>
          </div>
          {#if shortcutMenuOpen}
            <div
              class="absolute right-2 left-2 bottom-full z-40 mb-0.5 rounded-[4px] border border-[var(--t-border)] bg-[var(--t-bg)] p-1 shadow-xl"
            >
              <button
                onclick={() => handleCreateShortcut('applications')}
                class="flex w-full items-center gap-2 rounded-[3px] px-2 py-1 text-left font-mono text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
              >
                App Menu (.desktop)
              </button>
              <button
                onclick={() => handleCreateShortcut('desktop')}
                class="flex w-full items-center gap-2 rounded-[3px] px-2 py-1 text-left font-mono text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
              >
                Desktop Shortcut
              </button>
            </div>
          {/if}
        </div>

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

  <!-- Right-Click Context Menu for Instance Cards -->
  {#if ctxMenu}
    {@const cp = ctxMenu.pack}
    {@const cpRunning = !!(runningMap[cp.ID] || cp.Running)}
    <div
      bind:this={ctxMenuEl}
      style={`left: ${ctxMenu.x}px; top: ${ctxMenu.y}px;`}
      class="fixed z-50 w-48 rounded-[4px] border border-[var(--t-border)] bg-[var(--t-bg)] py-1 font-mono text-xs shadow-2xl select-none"
    >
      <div class="truncate border-b border-[var(--t-divider)] px-2.5 py-1 text-[10px] text-[var(--t-muted)]">
        {cp.Name}
      </div>
      <button
        onclick={() => handleLaunch(undefined, cp.ID)}
        class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <Play class="h-3.5 w-3.5 text-[var(--t-accent)]" />
        Launch
      </button>
      {#if cpRunning}
        <button
          onclick={() => handleKill(cp.ID)}
          class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-red-300 hover:bg-red-500/20 cursor-pointer"
        >
          <X class="h-3.5 w-3.5" />
          Kill
        </button>
      {/if}
      <button
        onclick={() => {
          ctxMenu = null;
          store.openPackEditor(cp.ID, 'mods');
        }}
        class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <SlidersHorizontal class="h-3.5 w-3.5 text-[var(--t-muted)]" />
        Edit Instance
      </button>
      <button
        onclick={() => {
          ctxMenu = null;
          store.openPackEditor(cp.ID, 'saves');
        }}
        class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <HardDrive class="h-3.5 w-3.5 text-[var(--t-muted)]" />
        Saves
      </button>
      <button
        onclick={() => {
          ctxMenu = null;
          store.openPackEditor(cp.ID, 'logs');
        }}
        class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <ScrollText class="h-3.5 w-3.5 text-[var(--t-muted)]" />
        Factorio Log
      </button>
      <div class="my-1 border-t border-[var(--t-divider)]"></div>
      <button
        onclick={() => {
          ctxMenu = null;
          store.modal = { type: 'change-group' };
        }}
        class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <FolderTree class="h-3.5 w-3.5 text-[var(--t-muted)]" />
        Change Group
      </button>
      <button
        onclick={() => {
          ctxMenu = null;
          triggerIconUpload();
        }}
        class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <ImagePlus class="h-3.5 w-3.5 text-[var(--t-muted)]" />
        Change Icon
      </button>
      <button
        onclick={() => handleOpenFolder('pack', cp.ID)}
        class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <FolderOpen class="h-3.5 w-3.5 text-[var(--t-muted)]" />
        Open Folder
      </button>
      <button
        onclick={() => handleCreateShortcut('applications', cp.ID)}
        class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <ExternalLink class="h-3.5 w-3.5 text-[var(--t-muted)]" />
        Create Shortcut
      </button>
      <button
        onclick={() => {
          ctxMenu = null;
          store.modal = { type: 'clone-pack' };
        }}
        class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
      >
        <Copy class="h-3.5 w-3.5 text-[var(--t-muted)]" />
        Copy
      </button>
      <div class="my-1 border-t border-[var(--t-divider)]"></div>
      <button
        onclick={() => {
          ctxMenu = null;
          void handleDelete();
        }}
        class="flex h-7 w-full items-center gap-2 px-2.5 text-left text-red-300 hover:bg-red-500/20 cursor-pointer"
      >
        <Trash2 class="h-3.5 w-3.5" />
        Delete
      </button>
    </div>
  {/if}
</div>
