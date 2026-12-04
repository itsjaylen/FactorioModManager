<script lang="ts">
  import { Cog, Copy, Check, Lock, Save, Monitor } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';

  const ov = $derived(store.overview);
  const cfg = $derived(ov?.config);
  const webCfg = $derived(ov?.web);
  const deskCfg = $derived(ov?.desktop);
  const nixManaged = $derived(!!webCfg?.nix_managed);

  // Portal Auto-Sync, Launch & Cache fields
  let launchWrapper = $state('');
  let autoSyncCatalog = $state(true);
  let autoSyncIntervalHours = $state(0);
  let cacheTTLHours = $state(24);

  // Web & UI fields
  let showThumbs = $state(true);
  let cacheThumbs = $state(true);
  let thumbCapMB = $state(150);
  let compact = $state(false);
  let uiScale = $state(100);

  // Desktop window fields
  let deskWidth = $state(1120);
  let deskHeight = $state(720);
  let deskStartState = $state<'normal' | 'maximised' | 'fullscreen'>('normal');
  let deskFrameless = $state(false);
  let deskDisableDMABUF = $state(true);
  let deskClearHints = $state(true);
  let deskDebugInspector = $state(false);

  let copied = $state(false);

  $effect(() => {
    if (cfg) {
      launchWrapper = cfg.launch_wrapper || '';
      autoSyncCatalog = cfg.auto_sync_catalog !== false;
      autoSyncIntervalHours = cfg.auto_sync_interval_hours || 0;
      cacheTTLHours = cfg.cache_ttl_hours || 24;
    }
    if (webCfg) {
      showThumbs = webCfg.show_thumbnails !== false;
      cacheThumbs = webCfg.cache_thumbnails !== false;
      thumbCapMB = webCfg.thumbnail_cache_mb || 150;
      compact = !!webCfg.compact;
      uiScale = webCfg.ui_scale || 100;
    }
    if (deskCfg) {
      deskWidth = deskCfg.width || 1120;
      deskHeight = deskCfg.height || 720;
      deskStartState = deskCfg.start_state || 'normal';
      deskFrameless = !!deskCfg.frameless;
      deskDisableDMABUF = deskCfg.disable_dmabuf_renderer !== false;
      deskClearHints = deskCfg.clear_wayland_hints !== false;
      deskDebugInspector = !!deskCfg.debug_inspector;
    }
  });

  const nixSnippet = $derived(
    `programs.fmm = {\n` +
      `  enable = true;\n` +
      `  desktop.enable = true;\n` +
      `  settings = {\n` +
      `    factorio_version = "${cfg?.factorio_version || '2.1'}";\n` +
      (launchWrapper.trim() ? `    launch_wrapper = ${JSON.stringify(launchWrapper.trim())};\n` : '') +
      `    link_mode = "${cfg?.link_mode || 'reflink'}";\n` +
      `    concurrency = ${cfg?.concurrency || 8};\n` +
      `    cache_ttl_hours = ${cacheTTLHours};\n` +
      `    auto_sync_catalog = ${autoSyncCatalog};\n` +
      `    auto_sync_interval_hours = ${autoSyncIntervalHours};\n` +
      `    web = {\n` +
      `      addr = "${webCfg?.addr || '127.0.0.1:4777'}";\n` +
      `      open_browser = ${webCfg?.open_browser !== false};\n` +
      `      cache_thumbnails = ${cacheThumbs};\n` +
      `      show_thumbnails = ${showThumbs};\n` +
      `      thumbnail_cache_mb = ${thumbCapMB};\n` +
      `      compact = ${compact};\n` +
      `      ui_scale = ${uiScale};\n` +
      `    };\n` +
      `    desktop = {\n` +
      `      width = ${deskWidth};\n` +
      `      height = ${deskHeight};\n` +
      `      start_state = "${deskStartState}";\n` +
      `      frameless = ${deskFrameless};\n` +
      `      disable_dmabuf_renderer = ${deskDisableDMABUF};\n` +
      `      clear_wayland_hints = ${deskClearHints};\n` +
      `      debug_inspector = ${deskDebugInspector};\n` +
      `    };\n` +
      `  };\n` +
      `};`
  );

  async function saveSettings() {
    try {
      await api.updateWebConfig({
        launch_wrapper: launchWrapper.trim(),
        auto_sync_catalog: autoSyncCatalog,
        auto_sync_interval_hours: Math.max(0, Number(autoSyncIntervalHours) || 0),
        cache_ttl_hours: Math.max(1, Number(cacheTTLHours) || 24),
        show_thumbnails: showThumbs,
        cache_thumbnails: cacheThumbs,
        thumbnail_cache_mb: Number(thumbCapMB) || 150,
        compact,
        ui_scale: Number(uiScale) || 100,
        desktop_width: Number(deskWidth) || 1120,
        desktop_height: Number(deskHeight) || 720,
        desktop_start_state: deskStartState,
        desktop_frameless: deskFrameless,
        disable_dmabuf_renderer: deskDisableDMABUF,
        clear_wayland_hints: deskClearHints,
        debug_inspector: deskDebugInspector,
      });
      document.documentElement.style.fontSize = `${(16 * (Number(uiScale) || 100)) / 100}px`;
      localStorage.setItem('fmm_ui_zoom', String(Number(uiScale) || 100));
      store.notify('Saved settings to config.json.', 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function copyNix() {
    try {
      await navigator.clipboard.writeText(nixSnippet);
      copied = true;
      setTimeout(() => (copied = false), 2000);
    } catch {
      store.notify('Clipboard copy failed.', 'warn');
    }
  }
</script>

<div class="flex h-full flex-col overflow-hidden bg-[#221f24]">
  <!-- Compact Top Header -->
  <header class="flex h-10 shrink-0 items-center justify-between gap-3 border-b border-[#3d3842] bg-[#28242b] px-3">
    <div class="flex min-w-0 items-center gap-2">
      <h1 class="text-sm font-semibold tracking-tight text-zinc-50">Configuration</h1>
      <code class="hidden truncate font-mono text-[11px] text-zinc-500 sm:inline">
        {cfg?.config_path || '~/.config/fmm/config.json'}
      </code>
    </div>
    <div class="flex shrink-0 items-center gap-2">
      {#if nixManaged}
        <span
          class="inline-flex h-6 items-center gap-1 rounded bg-purple-500/15 px-2 text-[11px] font-medium text-purple-300"
        >
          <Lock class="h-3 w-3" />
          Nix-Managed (Read-Only)
        </span>
      {:else}
        <button
          onclick={saveSettings}
          class="inline-flex h-7 items-center gap-1 rounded-md bg-amber-500 px-2.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
        >
          <Save class="h-3 w-3" />
          Save Changes
        </button>
      {/if}
    </div>
  </header>

  <!-- Dense 2-Column Settings Grid -->
  <div class="flex-1 overflow-y-auto p-3">
    <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
      <!-- UI, Sync & Thumbnails -->
      <section class="overflow-hidden rounded-md border border-[#3d3842] bg-[#28242b]">
        <div class="flex h-8 items-center gap-1.5 border-b border-[#3d3842] bg-[#2b272e] px-3">
          <Cog class="h-3.5 w-3.5 text-amber-400" />
          <h2 class="text-xs font-semibold text-zinc-100">UI, Auto-Sync &amp; Thumbnails</h2>
        </div>

        <div class="divide-y divide-[#302b34] text-xs">
          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-zinc-200">Auto-Sync Mod Portal Catalog</div>
              <div class="text-[11px] text-zinc-500">Refresh SQLite on startup when empty or expired</div>
            </div>
            <input type="checkbox" bind:checked={autoSyncCatalog} disabled={nixManaged} class="h-3.5 w-3.5 accent-amber-500" />
          </label>

          <div class="grid grid-cols-2 divide-x divide-[#302b34]">
            <div class="flex items-center justify-between gap-2 px-3 py-2">
              <span class="text-zinc-300">Cache TTL (h)</span>
              <input
                type="number"
                min="1"
                max="720"
                bind:value={cacheTTLHours}
                disabled={nixManaged}
                class="h-6 w-16 rounded border border-[#443e4a] bg-[#1b181d] px-2 text-right font-mono text-[11px] text-zinc-100 disabled:opacity-50"
              />
            </div>
            <div class="flex items-center justify-between gap-2 px-3 py-2">
              <span class="text-zinc-300" title="0 = startup check only">Periodic Sync (h)</span>
              <input
                type="number"
                min="0"
                max="720"
                bind:value={autoSyncIntervalHours}
                disabled={nixManaged}
                class="h-6 w-16 rounded border border-[#443e4a] bg-[#1b181d] px-2 text-right font-mono text-[11px] text-zinc-100 disabled:opacity-50"
              />
            </div>
          </div>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-zinc-200">Show Mod Thumbnails</div>
              <div class="text-[11px] text-zinc-500">Render icons in Mods, Discover &amp; Inspector</div>
            </div>
            <input type="checkbox" bind:checked={showThumbs} disabled={nixManaged} class="h-3.5 w-3.5 accent-amber-500" />
          </label>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-zinc-200">Cache Thumbnails on Disk</div>
              <div class="text-[11px] text-zinc-500">Persist icons locally for instant offline loads</div>
            </div>
            <input type="checkbox" bind:checked={cacheThumbs} disabled={nixManaged} class="h-3.5 w-3.5 accent-amber-500" />
          </label>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-zinc-200">Compact Mod Rows</div>
              <div class="text-[11px] text-zinc-500">34px single-line rows for 400+ mod packs</div>
            </div>
            <input type="checkbox" bind:checked={compact} disabled={nixManaged} class="h-3.5 w-3.5 accent-amber-500" />
          </label>

          <div class="grid grid-cols-2 divide-x divide-[#302b34]">
            <div class="flex items-center justify-between gap-2 px-3 py-2">
              <span class="text-zinc-300">UI Scale (%)</span>
              <input
                type="number"
                min="75"
                max="130"
                step="5"
                bind:value={uiScale}
                disabled={nixManaged}
                class="h-6 w-16 rounded border border-[#443e4a] bg-[#1b181d] px-2 text-right font-mono text-[11px] text-zinc-100 disabled:opacity-50"
              />
            </div>
            <div class="flex items-center justify-between gap-2 px-3 py-2">
              <span class="text-zinc-300">Thumb Cap (MiB)</span>
              <input
                type="number"
                min="10"
                max="4096"
                bind:value={thumbCapMB}
                disabled={nixManaged}
                class="h-6 w-16 rounded border border-[#443e4a] bg-[#1b181d] px-2 text-right font-mono text-[11px] text-zinc-100 disabled:opacity-50"
              />
            </div>
          </div>
        </div>
      </section>

      <!-- Desktop Window & Launch Wrapper -->
      <section class="overflow-hidden rounded-md border border-[#3d3842] bg-[#28242b]">
        <div class="flex h-8 items-center gap-1.5 border-b border-[#3d3842] bg-[#2b272e] px-3">
          <Monitor class="h-3.5 w-3.5 text-sky-400" />
          <h2 class="text-xs font-semibold text-zinc-100">Desktop Window &amp; Launch Wrapper</h2>
        </div>

        <div class="divide-y divide-[#302b34] text-xs">
          <div class="grid grid-cols-3 divide-x divide-[#302b34]">
            <div class="flex items-center justify-between gap-1.5 px-3 py-2">
              <span class="text-zinc-400">W</span>
              <input
                type="number"
                min="400"
                bind:value={deskWidth}
                disabled={nixManaged}
                class="h-6 w-16 rounded border border-[#443e4a] bg-[#1b181d] px-1.5 text-right font-mono text-[11px] text-zinc-100 disabled:opacity-50"
              />
            </div>
            <div class="flex items-center justify-between gap-1.5 px-3 py-2">
              <span class="text-zinc-400">H</span>
              <input
                type="number"
                min="300"
                bind:value={deskHeight}
                disabled={nixManaged}
                class="h-6 w-16 rounded border border-[#443e4a] bg-[#1b181d] px-1.5 text-right font-mono text-[11px] text-zinc-100 disabled:opacity-50"
              />
            </div>
            <div class="flex items-center justify-between gap-1.5 px-3 py-2">
              <select
                bind:value={deskStartState}
                disabled={nixManaged}
                class="h-6 w-full rounded border border-[#443e4a] bg-[#1b181d] px-1.5 text-[11px] text-zinc-100 disabled:opacity-50"
              >
                <option value="normal">normal</option>
                <option value="maximised">maximised</option>
                <option value="fullscreen">fullscreen</option>
              </select>
            </div>
          </div>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-zinc-200">Clear Wayland Geometry Hints</div>
              <div class="text-[11px] text-zinc-500">Prevents tiling &amp; fullscreen gaps on Wayland</div>
            </div>
            <input type="checkbox" bind:checked={deskClearHints} disabled={nixManaged} class="h-3.5 w-3.5 accent-amber-500" />
          </label>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-zinc-200">Disable WebKit DMABUF Renderer</div>
              <div class="text-[11px] text-zinc-500">Avoids blank window on Wayland/NVIDIA</div>
            </div>
            <input type="checkbox" bind:checked={deskDisableDMABUF} disabled={nixManaged} class="h-3.5 w-3.5 accent-amber-500" />
          </label>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-zinc-200">Frameless Window</div>
              <div class="text-[11px] text-zinc-500">Hide OS window titlebar &amp; decorations</div>
            </div>
            <input type="checkbox" bind:checked={deskFrameless} disabled={nixManaged} class="h-3.5 w-3.5 accent-amber-500" />
          </label>

          <div class="px-3 py-2">
            <div class="flex items-center justify-between gap-2">
              <span class="font-medium text-zinc-200">Launch Wrapper</span>
              <span class="font-mono text-[10px] text-zinc-500">auto | steam | direct | custom</span>
            </div>
            <input
              type="text"
              placeholder="auto (steam-run on NixOS)"
              bind:value={launchWrapper}
              disabled={nixManaged}
              class="mt-1.5 h-7 w-full rounded border border-[#443e4a] bg-[#1b181d] px-2 font-mono text-[11px] text-zinc-100 placeholder:text-zinc-600 disabled:opacity-50"
            />
          </div>
        </div>
      </section>

      <!-- Active Runtime & Policies -->
      <section class="overflow-hidden rounded-md border border-[#3d3842] bg-[#28242b]">
        <div class="flex h-8 items-center border-b border-[#3d3842] bg-[#2b272e] px-3">
          <h2 class="text-xs font-semibold text-zinc-100">Active Runtime &amp; Policies</h2>
        </div>
        <dl class="divide-y divide-[#302b34] text-xs">
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="text-zinc-500">Factorio Version</dt>
            <dd class="font-mono text-zinc-100">{cfg?.factorio_version}</dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="text-zinc-500">Link Mode / Workers</dt>
            <dd class="font-mono text-zinc-100">{cfg?.link_mode} · {cfg?.concurrency} workers</dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="text-zinc-500">Credentials</dt>
            <dd class="truncate font-mono text-zinc-100">
              {ov?.username ? `${ov.username} (${ov.credentials_src})` : 'not configured'}
            </dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="text-zinc-500">Compression</dt>
            <dd class="font-mono text-zinc-100">
              {cfg?.compression.mode} L{cfg?.compression.level} · cold dedup: {cfg?.compression.cold_dedup ? 'on' : 'off'}
            </dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="text-zinc-500">Retention</dt>
            <dd class="font-mono text-zinc-100 tabular-nums">
              {cfg?.retention.days}d · {cfg?.retention.max_versions_per_mod} vers · {cfg?.retention.max_snapshots} snaps
            </dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="shrink-0 text-zinc-500">Data Dir</dt>
            <dd class="truncate font-mono text-[11px] text-zinc-300" title={cfg?.data_dir}>{cfg?.data_dir}</dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="shrink-0 text-zinc-500">Factorio Data</dt>
            <dd class="truncate font-mono text-[11px] text-zinc-300" title={cfg?.factorio_data_dir}>{cfg?.factorio_data_dir}</dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="shrink-0 text-zinc-500">Factorio Binary</dt>
            <dd class="truncate font-mono text-[11px] text-zinc-300" title={cfg?.factorio_binary}>{cfg?.factorio_binary || 'auto'}</dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="shrink-0 text-zinc-500">Launch Wrapper</dt>
            <dd class="truncate font-mono text-[11px] text-zinc-300" title={cfg?.launch_wrapper || 'auto'}>
              {cfg?.launch_wrapper || 'auto (steam-run on NixOS)'}
            </dd>
          </div>
        </dl>
      </section>

      <!-- NixOS / Home Manager Declarative Snippet -->
      <section class="flex flex-col overflow-hidden rounded-md border border-[#3d3842] bg-[#28242b]">
        <div class="flex h-8 items-center justify-between border-b border-[#3d3842] bg-[#2b272e] px-3">
          <h2 class="text-xs font-semibold text-purple-300">NixOS / Home Manager Snippet</h2>
          <button
            onclick={copyNix}
            class="inline-flex h-6 items-center gap-1 rounded border border-[#47414e] bg-[#312c36] px-2 text-[11px] text-zinc-200 hover:bg-[#3d3743] cursor-pointer"
          >
            {#if copied}
              <Check class="h-3 w-3 text-emerald-400" />
              Copied
            {:else}
              <Copy class="h-3 w-3" />
              Copy Nix
            {/if}
          </button>
        </div>
        <pre
          class="flex-1 overflow-auto bg-[#1b181d] p-3 font-mono text-[11px] leading-relaxed text-zinc-300"
        >{nixSnippet}</pre>
      </section>
    </div>
  </div>
</div>
