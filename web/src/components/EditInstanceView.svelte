<script lang="ts">
  import {
    ArrowLeft,
    Boxes,
    ScrollText,
    FileText,
    GitFork,
    History,
    Sliders,
    SlidersHorizontal,
    HeartPulse,
    Play,
    Square,
    ChevronDown,
    Star,
    ArrowUpCircle,
    HardDrive,
  } from '@lucide/svelte';
  import { api, packIconUrl } from '../lib/api';
  import { store } from '../lib/store.svelte';
  import type { PackTab } from '../lib/types';
  import ModsView from './ModsView.svelte';
  import SavesView from './SavesView.svelte';
  import LogsView from './LogsView.svelte';
  import NotesView from './NotesView.svelte';
  import InstanceOptionsView from './InstanceOptionsView.svelte';
  import DepsGraphView from './DepsGraphView.svelte';
  import SnapshotsView from './SnapshotsView.svelte';
  import SettingsView from './SettingsView.svelte';
  import HealthView from './HealthView.svelte';

  const pk = $derived(store.pack);
  const mf = $derived(pk?.manifest);
  const totalMods = $derived((pk?.mods || []).length);
  const enabledMods = $derived((pk?.mods || []).filter((m) => m.enabled).length);
  const strayCount = $derived(pk?.stray_libs?.length ?? 0);
  const snapsPresetsCount = $derived((pk?.snapshots?.length ?? 0) + (pk?.presets?.length ?? 0));
  const settingsCount = $derived(pk?.settings?.length ?? 0);
  const issueCount = $derived(pk?.health?.issues?.length ?? 0);
  const hasErrors = $derived((pk?.health?.issues || []).some((i) => i.severity === 'error'));
  const hasNotes = $derived(!!(mf?.notes && mf.notes.trim().length > 0));
  const defaultVia = $derived((store.overview?.config?.launch_wrapper || '').trim() || 'auto');
  const runningInfo = $derived(
    pk?.running ?? (mf ? store.overview?.running_packs?.[mf.id] ?? null : null)
  );

  let launchMenuOpen = $state(false);
  let launchMenuEl = $state<HTMLDivElement | null>(null);
  let iconBroken = $state(false);

  $effect(() => {
    void mf?.id;
    void pk?.icon_updated_at;
    iconBroken = false;
  });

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

  const navItems: Array<{ id: PackTab; label: string; icon: typeof Boxes }> = [
    { id: 'mods', label: 'Mods', icon: Boxes },
    { id: 'saves', label: 'Saves', icon: HardDrive },
    { id: 'logs', label: 'Factorio Log', icon: ScrollText },
    { id: 'notes', label: 'Notes', icon: FileText },
    { id: 'options', label: 'Instance', icon: SlidersHorizontal },
    { id: 'deps', label: 'Deps Graph', icon: GitFork },
    { id: 'snaps', label: 'Snapshots', icon: History },
    { id: 'settings', label: 'Mod Settings', icon: Sliders },
    { id: 'health', label: 'Crash & Health', icon: HeartPulse },
  ];

  async function handleLaunch(via?: string) {
    if (!mf) return;
    launchMenuOpen = false;
    try {
      const res = await api.launchPack(mf.id, via);
      const viaText = res.via ? ` via ${res.via}` : '';
      store.notify(`Launched Factorio (PID ${res.pid}${viaText}).`, 'success');
      setTimeout(() => void store.refreshAll(), 1000);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function handleKill() {
    if (!mf) return;
    try {
      await api.killPack(mf.id);
      store.notify(`Sent terminate signal to ${mf.name}.`, 'warn');
      setTimeout(() => void store.refreshAll(), 800);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

{#if pk && mf}
  <div class="flex h-full min-h-0 flex-1 overflow-hidden bg-[var(--t-bg)]">
    <!-- Prism "Edit Instance" Left Category Sidebar -->
    <aside
      class="flex h-full w-[178px] shrink-0 flex-col border-r border-[var(--t-border)] bg-[var(--t-surface)] select-none"
    >
      <div class="border-b border-[var(--t-border)] p-2">
        <button
          onclick={() => {
            store.closeInspector();
            store.section = 'instances';
          }}
          class="mb-2 inline-flex h-6 items-center gap-1 rounded-[3px] px-1.5 text-[11px] text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] cursor-pointer"
        >
          <ArrowLeft class="h-3 w-3" />
          Back to Instances
        </button>

        <div class="flex items-center gap-2 px-1">
          {#if pk.has_icon && !iconBroken}
            <img
              src={packIconUrl(mf.id, pk.icon_updated_at)}
              alt=""
              onerror={() => (iconBroken = true)}
              class="h-7 w-7 shrink-0 rounded-[3px] border border-[var(--t-border)] object-cover"
            />
          {/if}
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-1">
              {#if pk.is_active}
                <Star class="h-3 w-3 shrink-0 fill-[var(--t-secondary)] text-[var(--t-secondary)]" />
              {/if}
              <span class="truncate font-mono text-xs font-semibold text-[var(--t-text)]" title={mf.name}>
                {mf.name}
              </span>
            </div>
            <div class="font-mono text-[10px] text-[var(--t-muted)] tabular-nums">
              v{mf.factorio_version} · {enabledMods}/{totalMods} on
            </div>
          </div>
        </div>
      </div>

      <!-- Vertical Category List -->
      <nav class="flex-1 space-y-0.5 p-1.5">
        {#each navItems as item}
          {@const active = store.packTab === item.id}
          {@const Icon = item.icon}
          <button
            onclick={() => {
              store.packTab = item.id;
              if (item.id !== 'mods') store.closeInspector();
            }}
            class="flex h-7 w-full items-center justify-between rounded-[3px] px-2 text-xs transition cursor-pointer {active
              ? 'bg-[var(--t-accent)] font-semibold text-[var(--t-accent-text)]'
              : 'text-[var(--t-text)] hover:bg-[var(--t-hover)]'}"
          >
            <span class="flex items-center gap-2 truncate">
              <Icon class="h-3.5 w-3.5 shrink-0 {active ? 'text-[var(--t-accent-text)]' : 'text-[var(--t-muted)]'}" />
              <span class="truncate">{item.label}</span>
            </span>
            {#if item.id === 'mods'}
              <span class="font-mono text-[10px] tabular-nums {active ? 'opacity-80' : 'text-[var(--t-muted)]'}">
                {totalMods}
              </span>
            {:else if item.id === 'notes' && hasNotes}
              <span class="h-1.5 w-1.5 rounded-full {active ? 'bg-black/40' : 'bg-[var(--t-accent)]'}"></span>
            {:else if item.id === 'deps' && strayCount > 0}
              <span class="rounded-[2px] px-1 font-mono text-[10px] tabular-nums {active ? 'bg-black/20' : 'bg-red-500/20 text-red-300'}">
                {strayCount}
              </span>
            {:else if item.id === 'snaps' && snapsPresetsCount > 0}
              <span class="font-mono text-[10px] tabular-nums {active ? 'opacity-80' : 'text-[var(--t-muted)]'}">
                {snapsPresetsCount}
              </span>
            {:else if item.id === 'settings' && settingsCount > 0}
              <span class="font-mono text-[10px] tabular-nums {active ? 'opacity-80' : 'text-[var(--t-muted)]'}">
                {settingsCount}
              </span>
            {:else if item.id === 'health' && issueCount > 0}
              <span
                class="rounded-[2px] px-1 font-mono text-[10px] tabular-nums {active
                  ? 'bg-black/20'
                  : hasErrors
                    ? 'bg-red-500/25 text-red-300'
                    : 'bg-amber-500/25 text-amber-300'}"
              >
                {issueCount}
              </span>
            {/if}
          </button>
        {/each}
      </nav>

      <!-- Bottom Quick Actions (Updates + Split Launch) -->
      <div class="space-y-1 border-t border-[var(--t-border)] p-2">
        <button
          onclick={() => store.openUpdatesModal()}
          class="flex h-7 w-full items-center justify-center gap-1.5 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
        >
          <ArrowUpCircle class="h-3.5 w-3.5 text-[var(--t-secondary)]" />
          Check Updates
        </button>

        {#if runningInfo}
          <button
            onclick={handleKill}
            class="flex h-7 w-full items-center justify-center gap-1.5 rounded-[3px] border border-red-500/40 bg-red-500/15 text-xs font-semibold text-red-300 hover:bg-red-500/25 cursor-pointer"
            title={`Terminate running Factorio (PID ${runningInfo.pid})`}
          >
            <Square class="h-3 w-3 fill-current" />
            Kill (PID {runningInfo.pid})
          </button>
        {/if}

        <div class="relative flex" bind:this={launchMenuEl}>
          <button
            onclick={() => handleLaunch()}
            class="flex h-7 flex-1 items-center justify-center gap-1.5 rounded-l-[3px] bg-[var(--t-accent)] text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 cursor-pointer"
            title={`Launch Factorio (${defaultVia})`}
          >
            <Play class="h-3 w-3 fill-current" />
            Launch
          </button>
          <button
            onclick={() => (launchMenuOpen = !launchMenuOpen)}
            aria-label="Choose launch method"
            class="flex h-7 w-6 shrink-0 items-center justify-center rounded-r-[3px] border-l border-black/25 bg-[var(--t-accent)] text-[var(--t-accent-text)] hover:brightness-110 cursor-pointer"
            title="Auto / Steam / Direct"
          >
            <ChevronDown class="h-3 w-3" />
          </button>

          {#if launchMenuOpen}
            <div
              class="absolute bottom-full left-0 right-0 z-40 mb-1 rounded-[4px] border border-[var(--t-border)] bg-[var(--t-bg)] p-1 shadow-xl"
            >
              <button
                onclick={() => handleLaunch('auto')}
                class="flex w-full items-center justify-between rounded-[3px] px-2 py-1 text-left text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
              >
                <span>Auto (steam-run)</span>
                {#if defaultVia === 'auto'}<span class="text-[9px] text-[var(--t-accent)]">●</span>{/if}
              </button>
              <button
                onclick={() => handleLaunch('steam')}
                class="flex w-full items-center justify-between rounded-[3px] px-2 py-1 text-left text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
              >
                <span>Via Steam</span>
                {#if defaultVia === 'steam'}<span class="text-[9px] text-[var(--t-accent)]">●</span>{/if}
              </button>
              <button
                onclick={() => handleLaunch('direct')}
                class="flex w-full items-center justify-between rounded-[3px] px-2 py-1 text-left text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
              >
                <span>Direct</span>
                {#if defaultVia === 'direct' || defaultVia === 'none'}<span class="text-[9px] text-[var(--t-accent)]">●</span>{/if}
              </button>
            </div>
          {/if}
        </div>
      </div>
    </aside>

    <!-- Main Editor Content -->
    <div class="min-w-0 flex-1 overflow-hidden">
      {#if store.packTab === 'mods'}
        <ModsView />
      {:else if store.packTab === 'saves'}
        <SavesView />
      {:else if store.packTab === 'logs'}
        <LogsView />
      {:else if store.packTab === 'notes'}
        <NotesView />
      {:else if store.packTab === 'options'}
        <InstanceOptionsView />
      {:else if store.packTab === 'deps'}
        <DepsGraphView />
      {:else if store.packTab === 'snaps'}
        <SnapshotsView />
      {:else if store.packTab === 'settings'}
        <SettingsView />
      {:else if store.packTab === 'health'}
        <HealthView />
      {/if}
    </div>
  </div>
{/if}
