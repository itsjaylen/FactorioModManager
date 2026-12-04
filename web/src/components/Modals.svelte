<script lang="ts">
  import { X, ArrowUpCircle } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';

  // Create Pack form
  let cpName = $state('');
  let cpVer = $state('2.0');
  let cpDesc = $state('');
  let cpSpaceAge = $state(true);
  let cpIsolated = $state(false);

  // Add Setting form
  let nsScope = $state('startup');
  let nsName = $state('');
  let nsType = $state('auto');
  let nsVal = $state('');

  // Snapshot / Clone / Preset forms (replaces window.prompt for WebKitGTK reliability)
  let snapLabel = $state('');
  let cloneName = $state('');
  let groupName = $state('');
  let presetName = $state('');
  let presetDesc = $state('');

  $effect(() => {
    if (store.modal?.type === 'create-pack') {
      cpName = '';
      cpVer = store.overview?.factorio_version || '2.0';
      cpDesc = '';
      cpSpaceAge = true;
      cpIsolated = false;
    } else if (store.modal?.type === 'add-setting') {
      nsScope = 'startup';
      nsName = '';
      nsType = 'auto';
      nsVal = '';
    } else if (store.modal?.type === 'create-snapshot') {
      snapLabel = '';
    } else if (store.modal?.type === 'clone-pack') {
      cloneName = `${store.pack?.manifest.name || 'Pack'} Copy`;
    } else if (store.modal?.type === 'change-group') {
      groupName = store.pack?.manifest.group || '';
    } else if (store.modal?.type === 'save-preset') {
      presetName = '';
      presetDesc = '';
    }
  });

  function close() {
    store.modal = null;
  }

  async function submitCreatePack() {
    if (!cpName.trim()) {
      store.notify('Pack name is required.', 'warn');
      return;
    }
    try {
      const mf = await api.createPack({
        name: cpName.trim(),
        factorio_version: cpVer.trim(),
        description: cpDesc.trim(),
        space_age: cpSpaceAge,
        isolated_saves: cpIsolated,
      });
      close();
      store.notify(`Created modpack "${mf.name}".`, 'success');
      await store.selectPack(mf.id);
      await store.refreshOverview();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function applyUpdates() {
    if (!store.selectedPackId) return;
    close();
    try {
      await api.applyUpdates(store.selectedPackId);
      store.notify('Applying mod updates (saving pre-update CoW snapshot)...', 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function submitAddSetting() {
    if (!store.selectedPackId || !nsName.trim()) {
      store.notify('Setting name is required.', 'warn');
      return;
    }
    try {
      await api.setSetting(store.selectedPackId, nsScope, nsName.trim(), nsVal, nsType);
      close();
      store.notify(`Saved ${nsName.trim()} = ${nsVal}`, 'success');
      await store.refreshPack();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function submitCreateSnapshot() {
    if (!store.selectedPackId) return;
    close();
    try {
      await api.createSnapshot(store.selectedPackId, snapLabel.trim());
      store.notify('Creating CoW snapshot...', 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function submitClonePack() {
    if (!store.selectedPackId || !cloneName.trim()) {
      store.notify('Clone name is required.', 'warn');
      return;
    }
    const target = cloneName.trim();
    close();
    try {
      await api.clonePack(store.selectedPackId, target);
      store.notify(`Cloning into "${target}"...`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function submitChangeGroup() {
    if (!store.selectedPackId) return;
    try {
      await api.updatePackMeta(store.selectedPackId, { group: groupName.trim() });
      close();
      store.notify(
        groupName.trim() ? `Moved pack to group "${groupName.trim()}".` : 'Cleared custom group (grouped by Factorio version).',
        'success'
      );
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function submitSavePreset() {
    if (!store.selectedPackId || !presetName.trim()) {
      store.notify('Preset name is required.', 'warn');
      return;
    }
    const nm = presetName.trim();
    try {
      await api.savePreset(store.selectedPackId, nm, presetDesc.trim());
      close();
      store.notify(`Saved preset "${nm}".`, 'success');
      await store.refreshPack();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && store.modal && close()} />

{#if store.modal}
  <div
    role="presentation"
    onclick={(e) => e.target === e.currentTarget && close()}
    class="fixed inset-0 z-40 flex items-center justify-center bg-black/75 p-4"
  >
    <div
      class="flex max-h-[85vh] w-full max-w-xl flex-col overflow-hidden rounded-lg border border-[var(--t-border)] bg-[var(--t-surface)] shadow-2xl"
    >
      {#if store.modal.type === 'create-pack'}
        <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-3.5">
          <h2 class="text-sm font-bold text-zinc-100">Create New Modpack</h2>
          <button onclick={close} class="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="space-y-3.5 overflow-y-auto p-5 text-xs">
          <div>
            <label for="cp-name" class="mb-1 block font-semibold text-zinc-300">Pack Name</label>
            <input
              id="cp-name"
              type="text"
              bind:value={cpName}
              placeholder="e.g. Space Exploration 2.0"
              class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 text-zinc-100 focus:border-amber-500 focus:outline-none"
            />
          </div>
          <div>
            <label for="cp-ver" class="mb-1 block font-semibold text-zinc-300">Factorio Version</label>
            <input
              id="cp-ver"
              type="text"
              bind:value={cpVer}
              class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 font-mono text-zinc-100 focus:border-amber-500 focus:outline-none"
            />
          </div>
          <div>
            <label for="cp-desc" class="mb-1 block font-semibold text-zinc-300">Description</label>
            <input
              id="cp-desc"
              type="text"
              bind:value={cpDesc}
              placeholder="Optional notes"
              class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 text-zinc-100 focus:border-amber-500 focus:outline-none"
            />
          </div>
          <label class="flex items-center gap-2 text-zinc-200 cursor-pointer">
            <input type="checkbox" bind:checked={cpSpaceAge} class="h-4 w-4 accent-amber-500" />
            Enable Space Age built-in DLC mods
          </label>
          <label class="flex items-center gap-2 text-zinc-200 cursor-pointer">
            <input type="checkbox" bind:checked={cpIsolated} class="h-4 w-4 accent-amber-500" />
            Isolate saves for this pack (Steam Cloud-safe)
          </label>
        </div>
        <div class="flex justify-end gap-2 border-t border-zinc-800 px-5 py-3">
          <button onclick={close} class="rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 text-xs text-zinc-200 hover:bg-zinc-700 cursor-pointer">
            Cancel
          </button>
          <button onclick={submitCreatePack} class="rounded-lg bg-amber-500 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer">
            Create Pack
          </button>
        </div>

      {:else if store.modal.type === 'updates'}
        {@const avail = store.modal.statuses.filter((s) => s.HasUpdate && !s.Pinned)}
        {@const pinned = store.modal.statuses.filter((s) => s.HasUpdate && s.Pinned)}
        <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-3.5">
          <h2 class="flex items-center gap-2 text-sm font-bold text-zinc-100">
            <ArrowUpCircle class="h-4 w-4 text-amber-400" />
            Pre-Update Changelog Preview
          </h2>
          <button onclick={close} class="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="overflow-y-auto p-5 text-xs">
          {#if store.modal.loading}
            <div class="py-10 text-center text-zinc-400">Checking Factorio Mod Portal &amp; changelogs...</div>
          {:else if store.modal.error}
            <div class="rounded-xl border border-red-500/30 bg-red-500/10 p-3 text-red-300">{store.modal.error}</div>
          {:else if avail.length === 0 && pinned.length === 0}
            <div class="py-10 text-center font-medium text-emerald-400">✓ All portal mods are up to date!</div>
          {:else}
            <p class="mb-3 text-zinc-400">
              {avail.length} update(s) ready{pinned.length ? `, ${pinned.length} pinned update(s) skipped` : ''}. A pre-update CoW snapshot will be created automatically.
            </p>
            <div class="space-y-2">
              {#each avail as u}
                <details class="rounded-xl border border-zinc-800 bg-[var(--t-surface)] p-3">
                  <summary class="flex cursor-pointer items-center justify-between">
                    <strong class="font-mono text-zinc-100">{u.ModName}</strong>
                    <span class="font-mono text-emerald-400">{u.CurrentVersion} → {u.LatestVersion}</span>
                  </summary>
                  {#if u.Changelog}
                    <pre class="mt-2 max-h-48 overflow-auto whitespace-pre-wrap rounded-lg border border-zinc-800 bg-[var(--t-well)] p-2.5 font-mono text-[11px] text-zinc-300">{u.Changelog}</pre>
                  {:else}
                    <div class="mt-2 text-zinc-500">No changelog excerpt available.</div>
                  {/if}
                </details>
              {/each}
            </div>
            {#if pinned.length > 0}
              <h3 class="mt-4 mb-2 font-semibold text-amber-300">Pinned (Held Back)</h3>
              <div class="space-y-1.5">
                {#each pinned as u}
                  <div class="flex justify-between rounded-lg border border-zinc-800 bg-[var(--t-surface)] px-3 py-2 font-mono">
                    <span class="text-zinc-200">{u.ModName}</span>
                    <span class="text-amber-300">{u.CurrentVersion} (latest {u.LatestVersion})</span>
                  </div>
                {/each}
              </div>
            {/if}
          {/if}
        </div>
        <div class="flex justify-end gap-2 border-t border-zinc-800 px-5 py-3">
          <button onclick={close} class="rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 text-xs text-zinc-200 hover:bg-zinc-700 cursor-pointer">
            Close
          </button>
          {#if !store.modal.loading && avail.length > 0}
            <button onclick={applyUpdates} class="rounded-lg bg-amber-500 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer">
              Apply {avail.length} Update(s)
            </button>
          {/if}
        </div>

      {:else if store.modal.type === 'snapshot-diff'}
        <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-3.5">
          <h2 class="text-sm font-bold text-zinc-100">Snapshot Diff: {store.modal.snapId}</h2>
          <button onclick={close} class="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="overflow-y-auto p-5 text-xs">
          {#if store.modal.loading}
            <div class="py-10 text-center text-zinc-400">Computing snapshot diff...</div>
          {:else if store.modal.error}
            <div class="rounded-xl border border-red-500/30 bg-red-500/10 p-3 text-red-300">{store.modal.error}</div>
          {:else if store.modal.report}
            {@const rep = store.modal.report}
            <div class="mb-3 font-mono text-[11px] text-zinc-400">{rep.LeftLabel} → {rep.RightLabel}</div>
            <h3 class="mb-2 font-semibold text-zinc-200">Mod Changes ({rep.ModDiffs?.length ?? 0})</h3>
            {#if rep.ModDiffs?.length}
              <div class="space-y-1.5">
                {#each rep.ModDiffs as d}
                  <div class="flex items-center justify-between rounded-lg border border-zinc-800 bg-[var(--t-surface)] px-3 py-2">
                    <div>
                      <strong class="font-mono text-zinc-100">{d.Name}</strong>
                      <span class="ml-2 rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-300">{d.Kind}</span>
                    </div>
                    <span class="font-mono text-zinc-400">{d.LeftVersion || '—'} → {d.RightVersion || '—'}</span>
                  </div>
                {/each}
              </div>
            {:else}
              <p class="text-zinc-500">No mod differences.</p>
            {/if}

            <h3 class="mt-4 mb-2 font-semibold text-zinc-200">mod-settings.dat Changes ({rep.SettingDiffs?.length ?? 0})</h3>
            {#if rep.SettingDiffs?.length}
              <div class="space-y-1.5">
                {#each rep.SettingDiffs as s}
                  <div class="flex items-center justify-between rounded-lg border border-zinc-800 bg-[var(--t-surface)] px-3 py-2">
                    <div>
                      <strong class="font-mono text-zinc-100">{s.Name}</strong>
                      <span class="ml-2 rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-400">{s.Scope}</span>
                    </div>
                    <span class="font-mono text-zinc-400">{s.LeftValue || '—'} → {s.RightValue || '—'}</span>
                  </div>
                {/each}
              </div>
            {:else}
              <p class="text-zinc-500">No setting differences.</p>
            {/if}
          {/if}
        </div>
        <div class="flex justify-end border-t border-zinc-800 px-5 py-3">
          <button onclick={close} class="rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 text-xs text-zinc-200 hover:bg-zinc-700 cursor-pointer">
            Close
          </button>
        </div>

      {:else if store.modal.type === 'add-setting'}
        <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-3.5">
          <h2 class="text-sm font-bold text-zinc-100">Add / Override Mod Setting</h2>
          <button onclick={close} class="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="space-y-3 p-5 text-xs">
          <div>
            <label for="ns-scope" class="mb-1 block font-semibold text-zinc-300">Scope</label>
            <select id="ns-scope" bind:value={nsScope} class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 text-zinc-100">
              <option value="startup">startup</option>
              <option value="runtime-global">runtime-global</option>
              <option value="runtime-per-user">runtime-per-user</option>
            </select>
          </div>
          <div>
            <label for="ns-name" class="mb-1 block font-semibold text-zinc-300">Setting Key</label>
            <input id="ns-name" type="text" bind:value={nsName} placeholder="e.g. aai-industry-..." class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 font-mono text-zinc-100" />
          </div>
          <div>
            <label for="ns-type" class="mb-1 block font-semibold text-zinc-300">Type</label>
            <select id="ns-type" bind:value={nsType} class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 text-zinc-100">
              <option value="auto">auto</option>
              <option value="bool">bool</option>
              <option value="int">int</option>
              <option value="double">double</option>
              <option value="string">string</option>
            </select>
          </div>
          <div>
            <label for="ns-val" class="mb-1 block font-semibold text-zinc-300">Value</label>
            <input id="ns-val" type="text" bind:value={nsVal} placeholder="true / 42 / my-string" class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 font-mono text-zinc-100" />
          </div>
        </div>
        <div class="flex justify-end gap-2 border-t border-zinc-800 px-5 py-3">
          <button onclick={close} class="rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 text-xs text-zinc-200 hover:bg-zinc-700 cursor-pointer">
            Cancel
          </button>
          <button onclick={submitAddSetting} class="rounded-lg bg-amber-500 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer">
            Save Setting
          </button>
        </div>

      {:else if store.modal.type === 'create-snapshot'}
        <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-3.5">
          <h2 class="text-sm font-bold text-zinc-100">Create CoW Snapshot</h2>
          <button onclick={close} class="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="space-y-3 p-5 text-xs">
          <p class="text-zinc-400">
            Captures manifest, <code class="font-mono text-zinc-300">mod-list.json</code>, <code class="font-mono text-zinc-300">mod-settings.dat</code>, and CoW-cloned local mods with near-zero disk usage.
          </p>
          <div>
            <label for="snap-label" class="mb-1 block font-semibold text-zinc-300">Snapshot Label (optional)</label>
            <input
              id="snap-label"
              type="text"
              bind:value={snapLabel}
              onkeydown={(e) => e.key === 'Enter' && submitCreateSnapshot()}
              placeholder="e.g. before-space-exploration-update"
              class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 text-zinc-100 focus:border-amber-500 focus:outline-none"
            />
          </div>
        </div>
        <div class="flex justify-end gap-2 border-t border-zinc-800 px-5 py-3">
          <button onclick={close} class="rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 text-xs text-zinc-200 hover:bg-zinc-700 cursor-pointer">
            Cancel
          </button>
          <button onclick={submitCreateSnapshot} class="rounded-lg bg-amber-500 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer">
            Create Snapshot
          </button>
        </div>

      {:else if store.modal.type === 'clone-pack'}
        <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-3.5">
          <h2 class="text-sm font-bold text-zinc-100">Clone Modpack</h2>
          <button onclick={close} class="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="space-y-3 p-5 text-xs">
          <div>
            <label for="clone-name" class="mb-1 block font-semibold text-zinc-300">New Pack Name</label>
            <input
              id="clone-name"
              type="text"
              bind:value={cloneName}
              onkeydown={(e) => e.key === 'Enter' && submitClonePack()}
              class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 text-zinc-100 focus:border-amber-500 focus:outline-none"
            />
          </div>
        </div>
        <div class="flex justify-end gap-2 border-t border-zinc-800 px-5 py-3">
          <button onclick={close} class="rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 text-xs text-zinc-200 hover:bg-zinc-700 cursor-pointer">
            Cancel
          </button>
          <button onclick={submitClonePack} class="rounded-lg bg-amber-500 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer">
            Clone Pack
          </button>
        </div>

      {:else if store.modal.type === 'change-group'}
        <div class="flex items-center justify-between border-b border-[var(--t-border)] px-5 py-3">
          <h2 class="text-sm font-bold text-[var(--t-text)]">Change Instance Group</h2>
          <button onclick={close} class="rounded p-1 text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="space-y-3 p-5 text-xs">
          <div>
            <label for="group-name" class="mb-1 block font-semibold text-[var(--t-text)]">Group Name</label>
            <input
              id="group-name"
              type="text"
              bind:value={groupName}
              onkeydown={(e) => e.key === 'Enter' && submitChangeGroup()}
              placeholder="e.g. Main, Testing, Co-op (blank = group by Factorio version)"
              class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-3 py-2 text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
            />
          </div>
        </div>
        <div class="flex justify-end gap-2 border-t border-[var(--t-border)] px-5 py-3">
          <button onclick={close} class="rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-3 py-1.5 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer">
            Cancel
          </button>
          <button onclick={submitChangeGroup} class="rounded-[3px] bg-[var(--t-accent)] px-3.5 py-1.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 cursor-pointer">
            Save Group
          </button>
        </div>

      {:else if store.modal.type === 'save-preset'}
        <div class="flex items-center justify-between border-b border-zinc-800 px-5 py-3.5">
          <h2 class="text-sm font-bold text-zinc-100">Save Toggle Preset</h2>
          <button onclick={close} class="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100 cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="space-y-3 p-5 text-xs">
          <div>
            <label for="preset-name" class="mb-1 block font-semibold text-zinc-300">Preset Name</label>
            <input
              id="preset-name"
              type="text"
              bind:value={presetName}
              placeholder="e.g. solo, coop, debug"
              class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 text-zinc-100 focus:border-amber-500 focus:outline-none"
            />
          </div>
          <div>
            <label for="preset-desc" class="mb-1 block font-semibold text-zinc-300">Description (optional)</label>
            <input
              id="preset-desc"
              type="text"
              bind:value={presetDesc}
              onkeydown={(e) => e.key === 'Enter' && submitSavePreset()}
              placeholder="e.g. Multiplayer-safe mod toggles"
              class="w-full rounded-lg border border-zinc-700 bg-[var(--t-well)] px-3 py-2 text-zinc-100 focus:border-amber-500 focus:outline-none"
            />
          </div>
        </div>
        <div class="flex justify-end gap-2 border-t border-zinc-800 px-5 py-3">
          <button onclick={close} class="rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 text-xs text-zinc-200 hover:bg-zinc-700 cursor-pointer">
            Cancel
          </button>
          <button onclick={submitSavePreset} class="rounded-lg bg-amber-500 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer">
            Save Preset
          </button>
        </div>
      {/if}
    </div>
  </div>
{/if}
