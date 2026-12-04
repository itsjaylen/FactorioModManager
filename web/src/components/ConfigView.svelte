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
      store.notify('Saved UI & Desktop settings to config.json.', 'success');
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

<div class="flex h-full flex-col gap-5 overflow-y-auto p-6">
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div>
      <h1 class="text-xl font-bold tracking-tight text-zinc-50">FMM Configuration</h1>
      <p class="mt-0.5 text-xs text-zinc-400">
        Declarative config loaded from <code class="font-mono text-zinc-300">{cfg?.config_path || '~/.config/fmm/config.json'}</code>
      </p>
    </div>
    <div class="flex items-center gap-2">
      {#if nixManaged}
        <span
          class="inline-flex items-center gap-1.5 rounded-full bg-purple-500/15 px-3 py-1 text-xs font-semibold text-purple-300 ring-1 ring-purple-500/35"
        >
          <Lock class="h-3.5 w-3.5" />
          Nix-Managed (Read-Only /nix/store)
        </span>
      {:else}
        <button
          onclick={saveSettings}
          class="inline-flex items-center gap-1.5 rounded-xl bg-amber-500 px-3.5 py-2 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
        >
          <Save class="h-3.5 w-3.5" />
          Save Changes
        </button>
      {/if}
    </div>
  </div>

  <div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
    <!-- Web UI, Density & Thumbnails -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-5">
      <div class="mb-3 flex items-center gap-2">
        <Cog class="h-4 w-4 text-amber-400" />
        <h2 class="text-sm font-bold text-zinc-100">Web UI, Density &amp; Thumbnails</h2>
      </div>

      <div class="space-y-2.5 text-xs">
        <label class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div>
            <div class="font-semibold text-zinc-100">Auto-Sync Mod Portal Catalog</div>
            <div class="text-zinc-400">Automatically refresh SQLite catalog on startup when empty or expired (0 API calls when fresh)</div>
          </div>
          <input type="checkbox" bind:checked={autoSyncCatalog} disabled={nixManaged} class="h-4 w-4 accent-amber-500" />
        </label>

        <div class="grid grid-cols-2 gap-2.5">
          <div class="rounded-xl border border-zinc-800 bg-[#10131a] p-3">
            <div class="font-semibold text-zinc-100">Cache TTL (hours)</div>
            <div class="text-[11px] text-zinc-500">Freshness window</div>
            <input
              type="number"
              min="1"
              max="720"
              bind:value={cacheTTLHours}
              disabled={nixManaged}
              class="mt-2 w-full rounded-lg border border-zinc-700 bg-[#0b0d12] px-2.5 py-1 font-mono text-zinc-100 disabled:opacity-50"
            />
          </div>

          <div class="rounded-xl border border-zinc-800 bg-[#10131a] p-3">
            <div class="font-semibold text-zinc-100">Periodic Sync (hours)</div>
            <div class="text-[11px] text-zinc-500">0 = startup only</div>
            <input
              type="number"
              min="0"
              max="720"
              bind:value={autoSyncIntervalHours}
              disabled={nixManaged}
              class="mt-2 w-full rounded-lg border border-zinc-700 bg-[#0b0d12] px-2.5 py-1 font-mono text-zinc-100 disabled:opacity-50"
            />
          </div>
        </div>

        <label class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div>
            <div class="font-semibold text-zinc-100">Show Mod Thumbnails</div>
            <div class="text-zinc-400">Render mod icons in Installed Mods, Discover Portal &amp; Inspector</div>
          </div>
          <input type="checkbox" bind:checked={showThumbs} disabled={nixManaged} class="h-4 w-4 accent-amber-500" />
        </label>

        <label class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div>
            <div class="font-semibold text-zinc-100">Cache Thumbnails Locally on Disk</div>
            <div class="text-zinc-400">Store extracted &amp; portal icons in mutable DataDir for offline loads</div>
          </div>
          <input type="checkbox" bind:checked={cacheThumbs} disabled={nixManaged} class="h-4 w-4 accent-amber-500" />
        </label>

        <label class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div>
            <div class="font-semibold text-zinc-100">Compact Mod Rows (web.compact)</div>
            <div class="text-zinc-400">Tighter 46px rows so more of a 440+ mod pack fits on screen</div>
          </div>
          <input type="checkbox" bind:checked={compact} disabled={nixManaged} class="h-4 w-4 accent-amber-500" />
        </label>

        <div class="grid grid-cols-2 gap-2.5">
          <div class="rounded-xl border border-zinc-800 bg-[#10131a] p-3">
            <div class="font-semibold text-zinc-100">UI Scale (%)</div>
            <div class="text-[11px] text-zinc-500">75–130 (Ctrl +/-)</div>
            <input
              type="number"
              min="75"
              max="130"
              step="5"
              bind:value={uiScale}
              disabled={nixManaged}
              class="mt-2 w-full rounded-lg border border-zinc-700 bg-[#0b0d12] px-2.5 py-1 font-mono text-zinc-100 disabled:opacity-50"
            />
          </div>

          <div class="rounded-xl border border-zinc-800 bg-[#10131a] p-3">
            <div class="font-semibold text-zinc-100">Thumbnail Cap (MiB)</div>
            <div class="text-[11px] text-zinc-500">Auto-evicts oldest</div>
            <input
              type="number"
              min="10"
              max="4096"
              bind:value={thumbCapMB}
              disabled={nixManaged}
              class="mt-2 w-full rounded-lg border border-zinc-700 bg-[#0b0d12] px-2.5 py-1 font-mono text-zinc-100 disabled:opacity-50"
            />
          </div>
        </div>
      </div>
    </section>

    <!-- Desktop Window & Wayland Settings -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-5">
      <div class="mb-3 flex items-center gap-2">
        <Monitor class="h-4 w-4 text-sky-400" />
        <h2 class="text-sm font-bold text-zinc-100">Desktop App Window (fmm-desktop)</h2>
      </div>

      <div class="space-y-2.5 text-xs">
        <div class="grid grid-cols-3 gap-2.5">
          <div class="rounded-xl border border-zinc-800 bg-[#10131a] p-3">
            <div class="font-semibold text-zinc-100">Width</div>
            <input
              type="number"
              min="400"
              bind:value={deskWidth}
              disabled={nixManaged}
              class="mt-1.5 w-full rounded-lg border border-zinc-700 bg-[#0b0d12] px-2 py-1 font-mono text-zinc-100 disabled:opacity-50"
            />
          </div>
          <div class="rounded-xl border border-zinc-800 bg-[#10131a] p-3">
            <div class="font-semibold text-zinc-100">Height</div>
            <input
              type="number"
              min="300"
              bind:value={deskHeight}
              disabled={nixManaged}
              class="mt-1.5 w-full rounded-lg border border-zinc-700 bg-[#0b0d12] px-2 py-1 font-mono text-zinc-100 disabled:opacity-50"
            />
          </div>
          <div class="rounded-xl border border-zinc-800 bg-[#10131a] p-3">
            <div class="font-semibold text-zinc-100">Start State</div>
            <select
              bind:value={deskStartState}
              disabled={nixManaged}
              class="mt-1.5 w-full rounded-lg border border-zinc-700 bg-[#0b0d12] px-2 py-1 text-zinc-100 disabled:opacity-50"
            >
              <option value="normal">normal</option>
              <option value="maximised">maximised</option>
              <option value="fullscreen">fullscreen</option>
            </select>
          </div>
        </div>

        <label class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div>
            <div class="font-semibold text-zinc-100">Clear Wayland Geometry Hints</div>
            <div class="text-zinc-400">Fixes tiling &amp; fullscreen black gaps on Wayland compositors</div>
          </div>
          <input type="checkbox" bind:checked={deskClearHints} disabled={nixManaged} class="h-4 w-4 accent-amber-500" />
        </label>

        <label class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div>
            <div class="font-semibold text-zinc-100">Disable WebKit DMABUF Renderer on Wayland</div>
            <div class="text-zinc-400">Prevents blank/black WebKitGTK window on Linux Wayland/NVIDIA</div>
          </div>
          <input type="checkbox" bind:checked={deskDisableDMABUF} disabled={nixManaged} class="h-4 w-4 accent-amber-500" />
        </label>

        <label class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div>
            <div class="font-semibold text-zinc-100">Frameless Window</div>
            <div class="text-zinc-400">Hide OS window titlebar &amp; decorations</div>
          </div>
          <input type="checkbox" bind:checked={deskFrameless} disabled={nixManaged} class="h-4 w-4 accent-amber-500" />
        </label>

        <div class="rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div class="font-semibold text-zinc-100">Factorio Launch Wrapper</div>
          <div class="text-[11px] text-zinc-400">
            Leave blank for auto (<code class="font-mono text-zinc-300">steam-run</code> on NixOS), or set
            <code class="font-mono text-zinc-300">direct</code>, <code class="font-mono text-zinc-300">steam</code>, or e.g.
            <code class="font-mono text-zinc-300">gamemoderun steam-run</code>
          </div>
          <input
            type="text"
            placeholder="auto (uses steam-run on NixOS)"
            bind:value={launchWrapper}
            disabled={nixManaged}
            class="mt-2 w-full rounded-lg border border-zinc-700 bg-[#0b0d12] px-2.5 py-1.5 font-mono text-zinc-100 placeholder:text-zinc-500 disabled:opacity-50"
          />
        </div>
      </div>
    </section>

    <!-- NixOS / Home Manager Declarative Snippet -->
    <section class="rounded-2xl border border-purple-500/30 bg-[#151922] p-5">
      <div class="mb-2 flex items-center justify-between">
        <div>
          <h2 class="text-sm font-bold text-purple-200">NixOS / Home Manager Config</h2>
          <p class="text-[11px] text-zinc-400">
            Drop directly into <code class="font-mono text-zinc-300">programs.fmm</code> — stays 100% declarative.
          </p>
        </div>
        <button
          onclick={copyNix}
          class="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-800 px-2.5 py-1.5 text-xs text-zinc-200 hover:bg-zinc-700 cursor-pointer"
        >
          {#if copied}
            <Check class="h-3.5 w-3.5 text-emerald-400" />
            Copied
          {:else}
            <Copy class="h-3.5 w-3.5" />
            Copy Nix
          {/if}
        </button>
      </div>
      <pre
        class="overflow-x-auto rounded-xl border border-zinc-800 bg-[#0b0d12] p-3.5 font-mono text-[11px] leading-relaxed text-zinc-300"
      >{nixSnippet}</pre>
    </section>

    <!-- Active System & Policy Overview -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-5">
      <h2 class="mb-3 text-sm font-bold text-zinc-100">Active Runtime &amp; Policies</h2>
      <dl class="divide-y divide-zinc-800/70 text-xs">
        <div class="flex justify-between gap-4 py-2">
          <dt class="text-zinc-400">Factorio Version</dt>
          <dd class="font-mono text-zinc-100">{cfg?.factorio_version}</dd>
        </div>
        <div class="flex justify-between gap-4 py-2">
          <dt class="text-zinc-400">Link Mode / Workers</dt>
          <dd class="font-mono text-zinc-100">{cfg?.link_mode} • {cfg?.concurrency} workers</dd>
        </div>
        <div class="flex justify-between gap-4 py-2">
          <dt class="text-zinc-400">Credentials</dt>
          <dd class="font-mono text-zinc-100">
            {ov?.username ? `${ov.username} (${ov.credentials_src})` : 'not configured'}
          </dd>
        </div>
        <div class="flex justify-between gap-4 py-2">
          <dt class="text-zinc-400">Compression</dt>
          <dd class="font-mono text-zinc-100">
            {cfg?.compression.mode} L{cfg?.compression.level} • cold dedup: {cfg?.compression.cold_dedup ? 'on' : 'off'}
          </dd>
        </div>
        <div class="flex justify-between gap-4 py-2">
          <dt class="text-zinc-400">Retention</dt>
          <dd class="font-mono text-zinc-100">
            {cfg?.retention.days}d • max {cfg?.retention.max_versions_per_mod} vers • max {cfg?.retention.max_snapshots} snaps
          </dd>
        </div>
        <div class="flex justify-between gap-4 py-2">
          <dt class="text-zinc-400">Data Directory</dt>
          <dd class="truncate font-mono text-zinc-300" title={cfg?.data_dir}>{cfg?.data_dir}</dd>
        </div>
        <div class="flex justify-between gap-4 py-2">
          <dt class="text-zinc-400">Factorio Data Dir</dt>
          <dd class="truncate font-mono text-zinc-300" title={cfg?.factorio_data_dir}>{cfg?.factorio_data_dir}</dd>
        </div>
        <div class="flex justify-between gap-4 py-2">
          <dt class="text-zinc-400">Factorio Binary</dt>
          <dd class="truncate font-mono text-zinc-300" title={cfg?.factorio_binary}>{cfg?.factorio_binary || 'auto'}</dd>
        </div>
        <div class="flex justify-between gap-4 py-2">
          <dt class="text-zinc-400">Launch Wrapper</dt>
          <dd class="truncate font-mono text-zinc-300" title={cfg?.launch_wrapper || 'auto'}>{cfg?.launch_wrapper || 'auto (steam-run on NixOS)'}</dd>
        </div>
      </dl>
    </section>
  </div>
</div>
