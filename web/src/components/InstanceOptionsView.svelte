<script lang="ts">
  import {
    Save,
    FolderOpen,
    ImagePlus,
    X,
    SlidersHorizontal,
    Terminal,
    HardDrive,
    Upload,
    GitCompare,
    RefreshCw,
    ExternalLink,
    Clock,
  } from '@lucide/svelte';
  import { api, packIconUrl } from '../lib/api';
  import { fmtPlaytime, fmtRelativeTime } from '../lib/format';
  import { store } from '../lib/store.svelte';

  const pk = $derived(store.pack);
  const mf = $derived(pk?.manifest);
  const packsCount = $derived(store.overview?.packs?.length ?? 0);

  let group = $state('');
  let description = $state('');
  let factorioVersion = $state('2.1');
  let factorioBinary = $state('');
  let launchWrapper = $state('');
  let launchArgs = $state('');
  let saving = $state(false);
  let lastPackId = $state<string | null>(null);
  let iconInputEl = $state<HTMLInputElement | null>(null);
  let iconBroken = $state(false);

  $effect(() => {
    const id = mf?.id ?? null;
    if (id !== lastPackId && mf) {
      lastPackId = id;
      group = mf.group || '';
      description = mf.description || '';
      factorioVersion = mf.factorio_version || '2.0';
      factorioBinary = mf.factorio_binary || '';
      launchWrapper = mf.launch_wrapper || '';
      launchArgs = mf.launch_args || '';
      iconBroken = false;
    }
  });

  const dirty = $derived(
    !!mf &&
      (group.trim() !== (mf.group || '') ||
        description.trim() !== (mf.description || '') ||
        factorioVersion.trim() !== (mf.factorio_version || '') ||
        factorioBinary.trim() !== (mf.factorio_binary || '') ||
        launchWrapper.trim() !== (mf.launch_wrapper || '') ||
        launchArgs.trim() !== (mf.launch_args || ''))
  );

  async function saveOptions() {
    if (!mf || saving) return;
    saving = true;
    try {
      await api.updatePackMeta(mf.id, {
        group: group.trim(),
        description: description.trim(),
        factorio_version: factorioVersion.trim() || mf.factorio_version,
        factorio_binary: factorioBinary.trim(),
        launch_wrapper: launchWrapper.trim(),
        launch_args: launchArgs.trim(),
      });
      store.notify('Saved instance options.', 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    } finally {
      saving = false;
    }
  }

  async function createShortcut(target: 'applications' | 'desktop') {
    if (!mf) return;
    try {
      const res = await api.createShortcut(mf.id, target);
      store.notify(`Created shortcut: ${res.path}`, 'success');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function toggleIsolated() {
    if (!mf || !pk) return;
    try {
      await api.setIsolatedSaves(mf.id, !pk.isolated_saves);
      store.notify(`Isolated saves ${!pk.isolated_saves ? 'enabled' : 'disabled'}.`, 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function openFolder(target: 'pack' | 'mods' | 'logs' | 'saves') {
    if (!mf) return;
    try {
      const res = await api.openPackFolder(mf.id, target);
      store.notify(`Opened ${res.opened}`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  function pickIcon() {
    if (!iconInputEl) return;
    iconInputEl.value = '';
    iconInputEl.click();
  }

  async function onIconSelected(e: Event) {
    const file = (e.currentTarget as HTMLInputElement).files?.[0];
    if (!file || !mf) return;
    const reader = new FileReader();
    reader.onload = async () => {
      const dataUrl = typeof reader.result === 'string' ? reader.result : '';
      if (!dataUrl || !mf) return;
      try {
        await api.setPackIcon(mf.id, dataUrl);
        iconBroken = false;
        store.notify('Updated pack icon.', 'success');
        await store.refreshAll();
      } catch (err) {
        store.notify((err as Error).message, 'error');
      }
    };
    reader.readAsDataURL(file);
  }

  async function clearIcon() {
    if (!mf) return;
    try {
      await api.deletePackIcon(mf.id);
      store.notify('Cleared custom icon.', 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

<input
  bind:this={iconInputEl}
  type="file"
  accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml"
  onchange={onIconSelected}
  class="hidden"
/>

{#if pk && mf}
  <div class="flex h-full flex-col overflow-hidden bg-[var(--t-bg)]">
    <!-- Toolbar -->
    <div
      class="flex items-center justify-between border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3 py-1.5"
    >
      <div class="flex items-center gap-2">
        <SlidersHorizontal class="h-3.5 w-3.5 text-[var(--t-accent)]" />
        <span class="text-xs font-semibold text-[var(--t-text)]">Instance Options &amp; Launch</span>
        {#if dirty}
          <span class="rounded-[2px] bg-amber-500/20 px-1.5 py-0.5 font-mono text-[10px] text-amber-300">
            unsaved
          </span>
        {/if}
      </div>
      <button
        onclick={saveOptions}
        disabled={!dirty || saving}
        class="inline-flex h-7 items-center gap-1 rounded-[3px] bg-[var(--t-accent)] px-2.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 disabled:opacity-40 cursor-pointer"
      >
        <Save class="h-3 w-3" />
        {saving ? 'Saving...' : 'Save Options'}
      </button>
    </div>

    <div class="flex-1 overflow-y-auto p-3">
      <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <!-- Identity, Version & Icon -->
        <section class="overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
          <div class="flex h-8 items-center border-b border-[var(--t-border)] px-3">
            <h2 class="text-xs font-semibold text-[var(--t-text)]">Identity &amp; Factorio Version</h2>
          </div>

          <div class="divide-y divide-[var(--t-divider)] text-xs">
            <!-- Custom Icon Row -->
            <div class="flex items-center justify-between gap-3 px-3 py-2.5">
              <div class="flex items-center gap-2.5">
                {#if pk.has_icon && !iconBroken}
                  <img
                    src={packIconUrl(mf.id, pk.icon_updated_at)}
                    alt=""
                    onerror={() => (iconBroken = true)}
                    class="h-10 w-10 rounded-[4px] border border-[var(--t-border)] object-cover"
                  />
                {:else}
                  <div
                    class="flex h-10 w-10 items-center justify-center rounded-[4px] border border-[var(--t-border)] bg-[var(--t-well)] font-mono text-xs font-bold text-[var(--t-muted)]"
                  >
                    {mf.name.slice(0, 2).toUpperCase()}
                  </div>
                {/if}
                <div>
                  <div class="font-medium text-[var(--t-text)]">Custom Pack Icon</div>
                  <div class="text-[11px] text-[var(--t-muted)]">PNG, JPG, WebP, GIF, or SVG</div>
                </div>
              </div>
              <div class="flex items-center gap-1">
                <button
                  onclick={pickIcon}
                  class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                >
                  <ImagePlus class="h-3 w-3" />
                  Choose
                </button>
                {#if pk.has_icon}
                  <button
                    onclick={clearIcon}
                    class="inline-flex h-7 w-7 items-center justify-center rounded-[3px] border border-red-500/25 bg-red-500/10 text-red-300 hover:bg-red-500/20 cursor-pointer"
                    title="Reset icon"
                  >
                    <X class="h-3 w-3" />
                  </button>
                {/if}
              </div>
            </div>

            <!-- Target Factorio Version -->
            <div class="flex items-center justify-between gap-3 px-3 py-2">
              <div>
                <div class="font-medium text-[var(--t-text)]">Target Factorio Version</div>
                <div class="text-[11px] text-[var(--t-muted)]">Used for Mod Portal compatibility &amp; updates</div>
              </div>
              <div class="flex items-center gap-1.5">
                <select
                  value={['2.1', '2.0', '1.1', '1.0'].includes(factorioVersion) ? factorioVersion : 'custom'}
                  onchange={(e) => {
                    const v = (e.currentTarget as HTMLSelectElement).value;
                    if (v !== 'custom') factorioVersion = v;
                  }}
                  class="h-7 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 font-mono text-[11px] text-[var(--t-text)]"
                >
                  <option value="2.1">2.1</option>
                  <option value="2.0">2.0</option>
                  <option value="1.1">1.1</option>
                  <option value="1.0">1.0</option>
                  <option value="custom">Custom</option>
                </select>
                <input
                  type="text"
                  bind:value={factorioVersion}
                  class="h-7 w-16 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 font-mono text-[11px] text-[var(--t-text)]"
                />
              </div>
            </div>

            <!-- Group -->
            <div class="px-3 py-2">
              <div class="font-medium text-[var(--t-text)]">Instance Group</div>
              <input
                type="text"
                bind:value={group}
                placeholder="Blank = group by Factorio version (e.g. Main, Testing)"
                class="mt-1 h-7 w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-xs text-[var(--t-text)] placeholder:text-[var(--t-muted)]/60"
              />
            </div>

            <!-- Description -->
            <div class="px-3 py-2">
              <div class="font-medium text-[var(--t-text)]">Short Description</div>
              <input
                type="text"
                bind:value={description}
                placeholder="Optional subtitle for this pack"
                class="mt-1 h-7 w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-xs text-[var(--t-text)] placeholder:text-[var(--t-muted)]/60"
              />
            </div>

            <!-- Isolated Saves Toggle -->
            <div class="flex items-center justify-between gap-3 px-3 py-2">
              <div>
                <div class="flex items-center gap-1.5 font-medium text-[var(--t-text)]">
                  <HardDrive class="h-3.5 w-3.5 text-purple-300" />
                  Isolated Saves
                </div>
                <div class="text-[11px] text-[var(--t-muted)]">
                  Keep saves inside this pack via <code class="font-mono">--config</code> (Steam Cloud-safe)
                </div>
              </div>
              <button
                onclick={toggleIsolated}
                class="h-7 rounded-[3px] border px-2.5 text-[11px] font-medium cursor-pointer {pk.isolated_saves
                  ? 'border-purple-500/40 bg-purple-500/15 text-purple-200'
                  : 'border-[var(--t-border)] bg-[var(--t-elevated)] text-[var(--t-muted)] hover:text-[var(--t-text)]'}"
              >
                {pk.isolated_saves ? 'Enabled' : 'Disabled'}
              </button>
            </div>

            <!-- Playtime & Last Played -->
            <div class="flex items-center justify-between gap-3 px-3 py-2">
              <div class="flex items-center gap-1.5 font-medium text-[var(--t-text)]">
                <Clock class="h-3.5 w-3.5 text-[var(--t-muted)]" />
                Playtime
              </div>
              <div class="font-mono text-[11px] text-[var(--t-muted)] tabular-nums">
                {fmtPlaytime(mf.playtime_seconds)} · Last played: {fmtRelativeTime(mf.last_played)}
              </div>
            </div>
          </div>
        </section>

        <!-- Per-Pack Launch Overrides & Quick Actions -->
        <div class="space-y-3">
          <section class="overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
            <div class="flex h-8 items-center gap-1.5 border-b border-[var(--t-border)] px-3">
              <Terminal class="h-3.5 w-3.5 text-[var(--t-accent)]" />
              <h2 class="text-xs font-semibold text-[var(--t-text)]">Per-Pack Launch Overrides</h2>
            </div>

            <div class="divide-y divide-[var(--t-divider)] text-xs">
              <div class="px-3 py-2.5">
                <div class="flex items-center justify-between">
                  <span class="font-medium text-[var(--t-text)]">Factorio Binary Override</span>
                  <span class="font-mono text-[10px] text-[var(--t-muted)]">multi-version support</span>
                </div>
                <div class="mt-1.5 flex items-center gap-1.5">
                  <input
                    type="text"
                    bind:value={factorioBinary}
                    placeholder={`Inherit global (${store.overview?.config?.factorio_binary || 'auto-detected'})`}
                    class="h-7 flex-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 font-mono text-[11px] text-[var(--t-text)] placeholder:text-[var(--t-muted)]/60"
                  />
                  {#if factorioBinary}
                    <button
                      onclick={() => (factorioBinary = '')}
                      class="inline-flex h-7 w-7 items-center justify-center rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] text-[var(--t-muted)] hover:text-[var(--t-text)] cursor-pointer"
                      title="Reset to global Factorio binary"
                    >
                      <X class="h-3 w-3" />
                    </button>
                  {/if}
                </div>
                <div class="mt-1 text-[10px] text-[var(--t-muted)]">
                  Point this instance at a standalone Factorio install (e.g. 1.1 alongside Steam 2.1).
                </div>
              </div>

              <div class="px-3 py-2.5">
                <div class="flex items-center justify-between">
                  <span class="font-medium text-[var(--t-text)]">Launch Wrapper Override</span>
                  <span class="font-mono text-[10px] text-[var(--t-muted)]">blank = inherit global</span>
                </div>
                <input
                  type="text"
                  bind:value={launchWrapper}
                  placeholder={`Inherit global (${store.overview?.config?.launch_wrapper || 'auto'})`}
                  class="mt-1.5 h-7 w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 font-mono text-[11px] text-[var(--t-text)] placeholder:text-[var(--t-muted)]/60"
                />
                <div class="mt-1 text-[10px] text-[var(--t-muted)]">
                  Examples: <code class="font-mono">steam</code>, <code class="font-mono">direct</code>,
                  <code class="font-mono">gamemoderun steam-run</code>, <code class="font-mono">LD_PRELOAD=/path/lib.so</code>
                </div>
              </div>

              <div class="px-3 py-2.5">
                <div class="flex items-center justify-between">
                  <span class="font-medium text-[var(--t-text)]">Extra Factorio Arguments</span>
                  <span class="font-mono text-[10px] text-[var(--t-muted)]">appended on launch</span>
                </div>
                <input
                  type="text"
                  bind:value={launchArgs}
                  placeholder="e.g. --load-game my-save.zip --verbose"
                  class="mt-1.5 h-7 w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 font-mono text-[11px] text-[var(--t-text)] placeholder:text-[var(--t-muted)]/60"
                />
              </div>
            </div>
          </section>

          <!-- Folders & Pack Tools -->
          <section class="overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
            <div class="flex h-8 items-center gap-1.5 border-b border-[var(--t-border)] px-3">
              <FolderOpen class="h-3.5 w-3.5 text-[var(--t-secondary)]" />
              <h2 class="text-xs font-semibold text-[var(--t-text)]">Folders &amp; Pack Tools</h2>
            </div>

            <div class="space-y-2.5 p-3 text-xs">
              <div class="flex flex-wrap gap-1.5">
                <button
                  onclick={() => openFolder('pack')}
                  class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                >
                  <FolderOpen class="h-3 w-3" />
                  Pack Folder
                </button>
                <button
                  onclick={() => openFolder('mods')}
                  class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                >
                  <FolderOpen class="h-3 w-3" />
                  Mods Folder
                </button>
                <button
                  onclick={() => openFolder('logs')}
                  class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                >
                  <FolderOpen class="h-3 w-3" />
                  Logs Folder
                </button>
                <button
                  onclick={() => openFolder('saves')}
                  class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                >
                  <FolderOpen class="h-3 w-3" />
                  Saves Folder
                </button>
              </div>

              <div class="flex flex-wrap gap-1.5 border-t border-[var(--t-divider)] pt-2.5">
                <button
                  onclick={() => (store.modal = { type: 'export-pack' })}
                  class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                >
                  <Upload class="h-3 w-3" />
                  Export Pack
                </button>
                <button
                  onclick={() => (store.modal = { type: 'sync-save' })}
                  class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                >
                  <RefreshCw class="h-3 w-3" />
                  Sync to Save
                </button>
                {#if packsCount >= 2}
                  <button
                    onclick={() => store.openPackDiffModal()}
                    class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                  >
                    <GitCompare class="h-3 w-3" />
                    Compare With Pack
                  </button>
                {/if}
                <button
                  onclick={() => createShortcut('applications')}
                  class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                  title="Create OS application menu shortcut (.desktop / .bat / .command)"
                >
                  <ExternalLink class="h-3 w-3" />
                  App Menu Shortcut
                </button>
                <button
                  onclick={() => createShortcut('desktop')}
                  class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
                  title="Create shortcut on Desktop"
                >
                  <ExternalLink class="h-3 w-3" />
                  Desktop Shortcut
                </button>
              </div>
            </div>
          </section>
        </div>
      </div>
    </div>
  </div>
{/if}
