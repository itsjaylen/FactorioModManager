<script lang="ts">
  import { X, ArrowUpCircle, Upload, FolderInput, RefreshCw, GitCompare } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { fmtBytes, fmtDate } from '../lib/format';
  import { store } from '../lib/store.svelte';
  import type { FactorioSaveOption } from '../lib/types';

  // Add Instance modal tabs: new | import-file | import-dir
  let addMode = $state<'new' | 'import-file' | 'import-dir'>('new');

  // Create Pack form
  let cpName = $state('');
  let cpVer = $state('2.0');
  let cpDesc = $state('');
  let cpSpaceAge = $state(true);
  let cpIsolated = $state(false);

  // Import File / Save / Folder form
  let impPath = $state('');
  let impFileName = $state('');
  let impFileBase64 = $state('');
  let impPackName = $state('');
  let impDownloadPortal = $state(true);
  let impDirPath = $state('');
  let impDirVer = $state('');

  // Export Pack form
  let expFormat = $state<'json' | 'bundle'>('json');
  let expIncludeLocal = $state(true);
  let expOutPath = $state('');
  let expBusy = $state(false);

  // Sync to Save form
  let saveOptions = $state<FactorioSaveOption[]>([]);
  let saveLoading = $state(false);
  let syncSavePath = $state('');
  let syncFileName = $state('');
  let syncFileBase64 = $state('');
  let syncExact = $state(true);
  let syncDownload = $state(true);
  let syncPin = $state(false);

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

  async function loadSavesForSync() {
    saveLoading = true;
    try {
      const res = await api.listFactorioSaves(store.selectedPackId || undefined);
      saveOptions = res.saves || [];
      if (saveOptions.length > 0 && !syncSavePath) {
        syncSavePath = saveOptions[0].path;
      }
    } catch {
      saveOptions = [];
    } finally {
      saveLoading = false;
    }
  }

  $effect(() => {
    if (store.modal?.type === 'create-pack') {
      addMode = 'new';
      cpName = '';
      cpVer = store.overview?.factorio_version || '2.0';
      cpDesc = '';
      cpSpaceAge = true;
      cpIsolated = false;
      impPath = '';
      impFileName = '';
      impFileBase64 = '';
      impPackName = '';
      impDownloadPortal = true;
      impDirPath = store.overview?.config?.factorio_data_dir
        ? `${store.overview.config.factorio_data_dir}/mods`
        : '~/.factorio/mods';
      impDirVer = '';
    } else if (store.modal?.type === 'export-pack') {
      expFormat = 'json';
      expIncludeLocal = true;
      expOutPath = '';
      expBusy = false;
    } else if (store.modal?.type === 'sync-save') {
      syncSavePath = '';
      syncFileName = '';
      syncFileBase64 = '';
      syncExact = true;
      syncDownload = true;
      syncPin = false;
      void loadSavesForSync();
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

  function readFileAsBase64(file: File, onLoaded: (b64: string) => void) {
    const reader = new FileReader();
    reader.onload = () => {
      const res = typeof reader.result === 'string' ? reader.result : '';
      const comma = res.indexOf(',');
      onLoaded(comma >= 0 ? res.slice(comma + 1) : res);
    };
    reader.readAsDataURL(file);
  }

  function onImportFilePick(e: Event) {
    const file = (e.currentTarget as HTMLInputElement).files?.[0];
    if (!file) return;
    impFileName = file.name;
    impPath = '';
    readFileAsBase64(file, (b64) => {
      impFileBase64 = b64;
    });
  }

  function onSyncSaveFilePick(e: Event) {
    const file = (e.currentTarget as HTMLInputElement).files?.[0];
    if (!file) return;
    syncFileName = file.name;
    syncSavePath = '';
    readFileAsBase64(file, (b64) => {
      syncFileBase64 = b64;
    });
  }

  async function submitImportFile() {
    if (!impPath.trim() && !impFileBase64) {
      store.notify('Select a file or enter a local path to import.', 'warn');
      return;
    }
    try {
      await api.importPack({
        mode: 'file',
        src_path: impPath.trim() || undefined,
        file_name: impFileName || undefined,
        file_base64: impFileBase64 || undefined,
        pack_name: impPackName.trim() || undefined,
        download_portal: impDownloadPortal,
      });
      close();
      store.notify('Importing modpack in background...', 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function submitImportDir() {
    if (!impPackName.trim()) {
      store.notify('Pack name is required.', 'warn');
      return;
    }
    try {
      await api.importPack({
        mode: 'dir',
        src_path: impDirPath.trim() || undefined,
        pack_name: impPackName.trim(),
        factorio_version: impDirVer.trim() || undefined,
      });
      close();
      store.notify(`Importing mods folder into "${impPackName.trim()}"...`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function submitExportPack() {
    if (!store.selectedPackId || expBusy) return;
    expBusy = true;
    try {
      const res = await api.exportPack(store.selectedPackId, {
        format: expFormat,
        include_local: expIncludeLocal,
        out_path: expOutPath.trim() || undefined,
      });
      close();
      store.notify(`Exported ${res.filename} (${fmtBytes(res.size)}) → ${res.path}`, 'success');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    } finally {
      expBusy = false;
    }
  }

  async function submitSyncSave() {
    if (!store.selectedPackId) return;
    if (!syncSavePath.trim() && !syncFileBase64) {
      store.notify('Choose a Factorio .zip save file first.', 'warn');
      return;
    }
    try {
      await api.syncSave(store.selectedPackId, {
        save_path: syncSavePath.trim() || undefined,
        file_name: syncFileName || undefined,
        file_base64: syncFileBase64 || undefined,
        exact_versions: syncExact,
        download_missing: syncDownload,
        pin_matched: syncPin,
      });
      close();
      store.notify('Syncing pack to save (auto-snapshot created first)...', 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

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
        <div class="flex items-center justify-between border-b border-[var(--t-border)] px-5 py-3">
          <h2 class="text-sm font-bold text-[var(--t-text)]">Add Instance</h2>
          <button onclick={close} class="rounded p-1 text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>

        <!-- 3-Way Prism Add Instance Tabs -->
        <div class="flex gap-1 border-b border-[var(--t-border)] bg-[var(--t-bg)] px-4 pt-2">
          <button
            onclick={() => (addMode = 'new')}
            class="rounded-t-[3px] border-b-2 px-3 py-1.5 text-xs font-medium cursor-pointer {addMode === 'new'
              ? 'border-[var(--t-accent)] text-[var(--t-text)]'
              : 'border-transparent text-[var(--t-muted)] hover:text-[var(--t-text)]'}"
          >
            New Blank Pack
          </button>
          <button
            onclick={() => (addMode = 'import-file')}
            class="rounded-t-[3px] border-b-2 px-3 py-1.5 text-xs font-medium cursor-pointer {addMode === 'import-file'
              ? 'border-[var(--t-accent)] text-[var(--t-text)]'
              : 'border-transparent text-[var(--t-muted)] hover:text-[var(--t-text)]'}"
          >
            Import File / Save
          </button>
          <button
            onclick={() => (addMode = 'import-dir')}
            class="rounded-t-[3px] border-b-2 px-3 py-1.5 text-xs font-medium cursor-pointer {addMode === 'import-dir'
              ? 'border-[var(--t-accent)] text-[var(--t-text)]'
              : 'border-transparent text-[var(--t-muted)] hover:text-[var(--t-text)]'}"
          >
            Import mods/ Folder
          </button>
        </div>

        {#if addMode === 'new'}
          <div class="space-y-3 overflow-y-auto p-5 text-xs">
            <div>
              <label for="cp-name" class="mb-1 block font-semibold text-[var(--t-text)]">Pack Name</label>
              <input
                id="cp-name"
                type="text"
                bind:value={cpName}
                onkeydown={(e) => e.key === 'Enter' && submitCreatePack()}
                placeholder="e.g. Space Exploration 2.1"
                class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-3 py-2 text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
              />
            </div>
            <div>
              <label for="cp-ver" class="mb-1 block font-semibold text-[var(--t-text)]">Factorio Version</label>
              <input
                id="cp-ver"
                type="text"
                bind:value={cpVer}
                class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-3 py-2 font-mono text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
              />
            </div>
            <div>
              <label for="cp-desc" class="mb-1 block font-semibold text-[var(--t-text)]">Description</label>
              <input
                id="cp-desc"
                type="text"
                bind:value={cpDesc}
                placeholder="Optional notes"
                class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-3 py-2 text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
              />
            </div>
            <label class="flex items-center gap-2 text-[var(--t-text)] cursor-pointer">
              <input type="checkbox" bind:checked={cpSpaceAge} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
              Enable Space Age built-in DLC mods
            </label>
            <label class="flex items-center gap-2 text-[var(--t-text)] cursor-pointer">
              <input type="checkbox" bind:checked={cpIsolated} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
              Isolate saves for this pack (Steam Cloud-safe)
            </label>
          </div>
          <div class="flex justify-end gap-2 border-t border-[var(--t-border)] px-5 py-3">
            <button onclick={close} class="rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-3 py-1.5 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer">
              Cancel
            </button>
            <button onclick={submitCreatePack} class="rounded-[3px] bg-[var(--t-accent)] px-3.5 py-1.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 cursor-pointer">
              Create Pack
            </button>
          </div>
        {:else if addMode === 'import-file'}
          <div class="space-y-3 overflow-y-auto p-5 text-xs">
            <p class="text-[11px] text-[var(--t-muted)]">
              Auto-detects <code class="font-mono">.fmmpack.json</code>, <code class="font-mono">.fmmpack.zip</code>,
              Factorio <code class="font-mono">mod-list.json</code>, or any Factorio <code class="font-mono">.zip</code> save file.
            </p>
            <div>
              <label for="imp-file-picker" class="mb-1 block font-semibold text-[var(--t-text)]">Choose File</label>
              <input
                id="imp-file-picker"
                type="file"
                accept=".json,.zip"
                onchange={onImportFilePick}
                class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2.5 py-1.5 text-xs text-[var(--t-text)] file:mr-2.5 file:rounded-[3px] file:border-0 file:bg-[var(--t-elevated)] file:px-2.5 file:py-1 file:text-xs file:text-[var(--t-text)]"
              />
              {#if impFileName}
                <div class="mt-1 font-mono text-[10px] text-[var(--t-accent)]">Selected: {impFileName}</div>
              {/if}
            </div>
            <div>
              <label for="imp-path" class="mb-1 block font-semibold text-[var(--t-text)]">Or Local File Path</label>
              <input
                id="imp-path"
                type="text"
                bind:value={impPath}
                placeholder="~/Downloads/my-pack.fmmpack.json or ~/.factorio/saves/coop.zip"
                class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-3 py-2 font-mono text-[11px] text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
              />
            </div>
            <div>
              <label for="imp-name" class="mb-1 block font-semibold text-[var(--t-text)]">Pack Name Override (optional)</label>
              <input
                id="imp-name"
                type="text"
                bind:value={impPackName}
                placeholder="Leave blank to use file/manifest name"
                class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-3 py-2 text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
              />
            </div>
            <label class="flex items-center gap-2 text-[var(--t-text)] cursor-pointer">
              <input type="checkbox" bind:checked={impDownloadPortal} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
              Download missing mods from Factorio Mod Portal automatically
            </label>
          </div>
          <div class="flex justify-end gap-2 border-t border-[var(--t-border)] px-5 py-3">
            <button onclick={close} class="rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-3 py-1.5 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer">
              Cancel
            </button>
            <button onclick={submitImportFile} class="inline-flex items-center gap-1 rounded-[3px] bg-[var(--t-accent)] px-3.5 py-1.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 cursor-pointer">
              <FolderInput class="h-3.5 w-3.5" />
              Import Pack
            </button>
          </div>
        {:else}
          <div class="space-y-3 overflow-y-auto p-5 text-xs">
            <p class="text-[11px] text-[var(--t-muted)]">
              Imports an existing Factorio <code class="font-mono">mods/</code> folder into a new isolated pack (deduplicating zips into the shared pool and keeping local mods &amp; <code class="font-mono">mod-settings.dat</code>).
            </p>
            <div>
              <label for="imp-dir-name" class="mb-1 block font-semibold text-[var(--t-text)]">New Pack Name</label>
              <input
                id="imp-dir-name"
                type="text"
                bind:value={impPackName}
                placeholder="e.g. Imported Main"
                class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-3 py-2 text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
              />
            </div>
            <div>
              <label for="imp-dir-path" class="mb-1 block font-semibold text-[var(--t-text)]">Source mods/ Directory</label>
              <input
                id="imp-dir-path"
                type="text"
                bind:value={impDirPath}
                class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-3 py-2 font-mono text-[11px] text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
              />
            </div>
            <div>
              <label for="imp-dir-ver" class="mb-1 block font-semibold text-[var(--t-text)]">Factorio Version (optional)</label>
              <input
                id="imp-dir-ver"
                type="text"
                bind:value={impDirVer}
                placeholder="Auto-detected from imported mods"
                class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-3 py-2 font-mono text-[11px] text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
              />
            </div>
          </div>
          <div class="flex justify-end gap-2 border-t border-[var(--t-border)] px-5 py-3">
            <button onclick={close} class="rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-3 py-1.5 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer">
              Cancel
            </button>
            <button onclick={submitImportDir} class="inline-flex items-center gap-1 rounded-[3px] bg-[var(--t-accent)] px-3.5 py-1.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 cursor-pointer">
              <FolderInput class="h-3.5 w-3.5" />
              Import Folder
            </button>
          </div>
        {/if}

      {:else if store.modal.type === 'export-pack'}
        <div class="flex items-center justify-between border-b border-[var(--t-border)] px-5 py-3">
          <h2 class="flex items-center gap-2 text-sm font-bold text-[var(--t-text)]">
            <Upload class="h-4 w-4 text-[var(--t-accent)]" />
            Export Modpack: {store.pack?.manifest.name || store.selectedPackId}
          </h2>
          <button onclick={close} class="rounded p-1 text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="space-y-3 p-5 text-xs">
          <div class="grid grid-cols-2 gap-2">
            <button
              onclick={() => (expFormat = 'json')}
              class="rounded-[4px] border p-2.5 text-left cursor-pointer {expFormat === 'json'
                ? 'border-[var(--t-accent)] bg-[var(--t-hover)]'
                : 'border-[var(--t-border)] bg-[var(--t-bg)]'}"
            >
              <div class="font-semibold text-[var(--t-text)]">JSON Manifest (.fmmpack.json)</div>
              <div class="mt-0.5 text-[11px] text-[var(--t-muted)]">Tiny shareable mod list with exact versions</div>
            </button>
            <button
              onclick={() => (expFormat = 'bundle')}
              class="rounded-[4px] border p-2.5 text-left cursor-pointer {expFormat === 'bundle'
                ? 'border-[var(--t-accent)] bg-[var(--t-hover)]'
                : 'border-[var(--t-border)] bg-[var(--t-bg)]'}"
            >
              <div class="font-semibold text-[var(--t-text)]">Portable Bundle (.fmmpack.zip)</div>
              <div class="mt-0.5 text-[11px] text-[var(--t-muted)]">Includes mod-settings.dat &amp; optional local mods</div>
            </button>
          </div>

          {#if expFormat === 'bundle'}
            <label class="flex items-center gap-2 text-[var(--t-text)] cursor-pointer">
              <input type="checkbox" bind:checked={expIncludeLocal} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
              Bundle local/non-portal mods inside the ZIP
            </label>
          {/if}

          <div>
            <label for="exp-path" class="mb-1 block font-semibold text-[var(--t-text)]">Output Path (optional)</label>
            <input
              id="exp-path"
              type="text"
              bind:value={expOutPath}
              placeholder={`~/Downloads/${store.selectedPackId || 'pack'}.${expFormat === 'bundle' ? 'fmmpack.zip' : 'fmmpack.json'}`}
              class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-3 py-2 font-mono text-[11px] text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
            />
          </div>
        </div>
        <div class="flex justify-end gap-2 border-t border-[var(--t-border)] px-5 py-3">
          <button onclick={close} class="rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-3 py-1.5 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer">
            Cancel
          </button>
          <button
            onclick={submitExportPack}
            disabled={expBusy}
            class="inline-flex items-center gap-1 rounded-[3px] bg-[var(--t-accent)] px-3.5 py-1.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 disabled:opacity-50 cursor-pointer"
          >
            <Upload class="h-3.5 w-3.5" />
            {expBusy ? 'Exporting...' : 'Export'}
          </button>
        </div>

      {:else if store.modal.type === 'sync-save'}
        <div class="flex items-center justify-between border-b border-[var(--t-border)] px-5 py-3">
          <h2 class="flex items-center gap-2 text-sm font-bold text-[var(--t-text)]">
            <RefreshCw class="h-4 w-4 text-[var(--t-accent)]" />
            Sync Pack to Factorio Save
          </h2>
          <button onclick={close} class="rounded p-1 text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="space-y-3 p-5 text-xs">
          <p class="text-[11px] text-[var(--t-muted)]">
            Updates <strong class="text-[var(--t-text)]">{store.pack?.manifest.name}</strong> to match the exact mods &amp; versions inside a Factorio <code class="font-mono">.zip</code> save (auto-snapshots first so it is 100% reversible).
          </p>

          <div>
            <label for="sync-save-select" class="mb-1 block font-semibold text-[var(--t-text)]">
              Detected Saves ({saveOptions.length})
            </label>
            {#if saveLoading}
              <div class="text-[11px] text-[var(--t-muted)]">Scanning saves directories...</div>
            {:else if saveOptions.length > 0}
              <select
                id="sync-save-select"
                bind:value={syncSavePath}
                onchange={() => {
                  syncFileName = '';
                  syncFileBase64 = '';
                }}
                class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2.5 py-2 font-mono text-[11px] text-[var(--t-text)]"
              >
                {#each saveOptions as sv (sv.path)}
                  <option value={sv.path}>
                    [{sv.source}] {sv.name} ({fmtBytes(sv.size)} · {fmtDate(sv.mod_time)})
                  </option>
                {/each}
              </select>
            {:else}
              <div class="text-[11px] text-[var(--t-muted)]">No saves found in ~/.factorio/saves — pick a .zip file below.</div>
            {/if}
          </div>

          <div>
            <label for="sync-save-file" class="mb-1 block font-semibold text-[var(--t-text)]">Or Choose Save .zip File</label>
            <input
              id="sync-save-file"
              type="file"
              accept=".zip"
              onchange={onSyncSaveFilePick}
              class="w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2.5 py-1.5 text-xs text-[var(--t-text)] file:mr-2.5 file:rounded-[3px] file:border-0 file:bg-[var(--t-elevated)] file:px-2.5 file:py-1 file:text-xs file:text-[var(--t-text)]"
            />
            {#if syncFileName}
              <div class="mt-1 font-mono text-[10px] text-[var(--t-accent)]">Selected: {syncFileName}</div>
            {/if}
          </div>

          <div class="space-y-1.5 pt-1">
            <label class="flex items-center gap-2 text-[var(--t-text)] cursor-pointer">
              <input type="checkbox" bind:checked={syncExact} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
              Match exact mod versions from save
            </label>
            <label class="flex items-center gap-2 text-[var(--t-text)] cursor-pointer">
              <input type="checkbox" bind:checked={syncDownload} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
              Download missing mods from Factorio Mod Portal
            </label>
            <label class="flex items-center gap-2 text-[var(--t-text)] cursor-pointer">
              <input type="checkbox" bind:checked={syncPin} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
              Pin matched mods to prevent future updates
            </label>
          </div>
        </div>
        <div class="flex justify-end gap-2 border-t border-[var(--t-border)] px-5 py-3">
          <button onclick={close} class="rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-3 py-1.5 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer">
            Cancel
          </button>
          <button
            onclick={submitSyncSave}
            class="inline-flex items-center gap-1 rounded-[3px] bg-[var(--t-accent)] px-3.5 py-1.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 cursor-pointer"
          >
            <RefreshCw class="h-3.5 w-3.5" />
            Sync Pack to Save
          </button>
        </div>

      {:else if store.modal.type === 'pack-diff'}
        {@const otherPacks = (store.overview?.packs || []).filter((p) => p.ID !== store.selectedPackId)}
        <div class="flex items-center justify-between gap-2 border-b border-[var(--t-border)] px-5 py-3">
          <div class="flex min-w-0 items-center gap-2">
            <GitCompare class="h-4 w-4 shrink-0 text-[var(--t-accent)]" />
            <h2 class="truncate text-sm font-bold text-[var(--t-text)]">
              Compare: {store.pack?.manifest.name || store.selectedPackId}
            </h2>
            <span class="text-xs text-[var(--t-muted)]">vs</span>
            <select
              value={store.modal.otherPackId}
              onchange={(e) => store.openPackDiffModal((e.currentTarget as HTMLSelectElement).value)}
              class="h-7 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-xs text-[var(--t-text)]"
            >
              {#each otherPacks as op (op.ID)}
                <option value={op.ID}>{op.Name}</option>
              {/each}
            </select>
          </div>
          <button onclick={close} class="rounded p-1 text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] cursor-pointer">
            <X class="h-4 w-4" />
          </button>
        </div>
        <div class="overflow-y-auto p-5 text-xs">
          {#if store.modal.loading}
            <div class="py-10 text-center text-[var(--t-muted)]">Comparing modpacks...</div>
          {:else if store.modal.error}
            <div class="rounded border border-red-500/30 bg-red-500/10 p-3 text-red-300">{store.modal.error}</div>
          {:else if store.modal.report}
            {@const rep = store.modal.report}
            <div class="mb-3 font-mono text-[11px] text-[var(--t-muted)]">{rep.LeftLabel} → {rep.RightLabel}</div>
            <h3 class="mb-2 font-semibold text-[var(--t-text)]">Mod Differences ({rep.ModDiffs?.length ?? 0})</h3>
            {#if rep.ModDiffs?.length}
              <div class="divide-y divide-[var(--t-divider)] rounded-[3px] border border-[var(--t-border)] bg-[var(--t-bg)]">
                {#each rep.ModDiffs as d}
                  <div class="flex items-center justify-between gap-2 px-3 py-1.5">
                    <div class="min-w-0 truncate">
                      <strong class="font-mono text-[var(--t-text)]">{d.Name}</strong>
                      <span class="ml-2 rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-300">{d.Kind}</span>
                    </div>
                    <span class="shrink-0 font-mono text-[var(--t-muted)] tabular-nums">
                      {d.LeftVersion || '—'} → {d.RightVersion || '—'}
                    </span>
                  </div>
                {/each}
              </div>
            {:else}
              <p class="text-[var(--t-muted)]">No mod differences between these packs.</p>
            {/if}

            <h3 class="mt-4 mb-2 font-semibold text-[var(--t-text)]">
              mod-settings.dat Differences ({rep.SettingDiffs?.length ?? 0})
            </h3>
            {#if rep.SettingDiffs?.length}
              <div class="divide-y divide-[var(--t-divider)] rounded-[3px] border border-[var(--t-border)] bg-[var(--t-bg)]">
                {#each rep.SettingDiffs as s}
                  <div class="flex items-center justify-between gap-2 px-3 py-1.5">
                    <div class="min-w-0 truncate">
                      <strong class="font-mono text-[var(--t-text)]">{s.Name}</strong>
                      <span class="ml-2 rounded bg-[var(--t-elevated)] px-1.5 py-0.5 text-[10px] text-[var(--t-muted)]">{s.Scope}</span>
                    </div>
                    <span class="shrink-0 font-mono text-[var(--t-muted)] tabular-nums">
                      {s.LeftValue || '—'} → {s.RightValue || '—'}
                    </span>
                  </div>
                {/each}
              </div>
            {:else}
              <p class="text-[var(--t-muted)]">No setting differences between these packs.</p>
            {/if}
          {/if}
        </div>
        <div class="flex justify-end border-t border-[var(--t-border)] px-5 py-3">
          <button onclick={close} class="rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-3 py-1.5 text-xs text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer">
            Close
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
