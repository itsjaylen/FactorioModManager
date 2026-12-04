<script lang="ts">
  import { Cog, Copy, Check, Lock, Save, Monitor, Palette, RotateCcw } from '@lucide/svelte';
  import { api } from '../lib/api';
  import {
    THEME_COLOR_KEYS,
    THEME_PRESETS,
    applyTheme,
    resolveThemePalette,
    type ThemePalette,
  } from '../lib/theme';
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
  let themeId = $state('prism');
  let customColors = $state<Record<string, string>>({});
  let showCustomColors = $state(false);

  // Desktop window fields
  let deskWidth = $state(1120);
  let deskHeight = $state(720);
  let deskStartState = $state<'normal' | 'maximised' | 'fullscreen'>('normal');
  let deskFrameless = $state(false);
  let deskDisableDMABUF = $state(true);
  let deskClearHints = $state(true);
  let deskDebugInspector = $state(false);

  let copied = $state(false);
  let initialized = $state(false);

  const effectivePalette = $derived<ThemePalette>(resolveThemePalette(themeId, customColors));

  $effect(() => {
    if (initialized || !cfg || !webCfg || !deskCfg) return;
    initialized = true;
    launchWrapper = cfg.launch_wrapper || '';
    autoSyncCatalog = cfg.auto_sync_catalog !== false;
    autoSyncIntervalHours = cfg.auto_sync_interval_hours || 0;
    cacheTTLHours = cfg.cache_ttl_hours || 24;

    showThumbs = webCfg.show_thumbnails !== false;
    cacheThumbs = webCfg.cache_thumbnails !== false;
    thumbCapMB = webCfg.thumbnail_cache_mb || 150;
    compact = !!webCfg.compact;
    uiScale = webCfg.ui_scale || 100;

    const activeTheme = store.themeOverride?.theme || webCfg.theme || 'prism';
    const activeColors: Record<string, string> = {
      ...(store.themeOverride ? store.themeOverride.colors : webCfg.theme_colors || {}),
    };
    themeId = activeTheme;
    customColors = activeColors;
    if (Object.keys(activeColors).length > 0) {
      showCustomColors = true;
    }

    deskWidth = deskCfg.width || 1120;
    deskHeight = deskCfg.height || 720;
    deskStartState = deskCfg.start_state || 'normal';
    deskFrameless = !!deskCfg.frameless;
    deskDisableDMABUF = deskCfg.disable_dmabuf_renderer !== false;
    deskClearHints = deskCfg.clear_wayland_hints !== false;
    deskDebugInspector = !!deskCfg.debug_inspector;
  });

  let themeSaveTimer: ReturnType<typeof setTimeout> | null = null;

  function persistTheme(nextTheme: string, nextColors: Record<string, string>, immediate = false) {
    store.themeOverride = { theme: nextTheme, colors: { ...nextColors } };
    applyTheme(nextTheme, nextColors);
    if (themeSaveTimer) clearTimeout(themeSaveTimer);
    const run = async () => {
      try {
        await api.saveTheme(nextTheme, nextColors);
        if (store.overview?.web) {
          store.overview.web.theme = nextTheme;
          store.overview.web.theme_colors = Object.keys(nextColors).length > 0 ? { ...nextColors } : undefined;
        }
      } catch (e) {
        store.notify(`Save theme failed: ${(e as Error).message}`, 'error');
      }
    };
    if (immediate) {
      void run();
    } else {
      themeSaveTimer = setTimeout(() => void run(), 220);
    }
  }

  function selectPreset(id: string) {
    themeId = id;
    customColors = {};
    persistTheme(id, {}, true);
  }

  function setCustomColor(key: keyof ThemePalette, hex: string) {
    const next = { ...customColors, [key]: hex };
    customColors = next;
    persistTheme(themeId, next, false);
  }

  function resetCustomColors() {
    customColors = {};
    persistTheme(themeId, {}, true);
  }

  const nixThemeColorsBlock = $derived.by(() => {
    const entries = Object.entries(customColors).filter(([, v]) => v && /^#[0-9a-fA-F]{3,6}$/.test(v));
    if (entries.length === 0) return '';
    const lines = entries.map(([k, v]) => `        ${k} = "${v}";`).join('\n');
    return `      theme_colors = {\n${lines}\n      };\n`;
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
      `      theme = "${themeId}";\n` +
      nixThemeColorsBlock +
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
        theme: themeId,
        theme_colors: customColors,
        desktop_width: Number(deskWidth) || 1120,
        desktop_height: Number(deskHeight) || 720,
        desktop_start_state: deskStartState,
        desktop_frameless: deskFrameless,
        disable_dmabuf_renderer: deskDisableDMABUF,
        clear_wayland_hints: deskClearHints,
        debug_inspector: deskDebugInspector,
      });
      document.documentElement.style.fontSize = `${(16 * (Number(uiScale) || 100)) / 100}px`;
      try {
        localStorage.setItem('fmm_ui_zoom', String(Number(uiScale) || 100));
      } catch {
        // ignore WebKitGTK storage restriction
      }
      store.themeOverride = { theme: themeId, colors: { ...customColors } };
      applyTheme(themeId, customColors);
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

<div class="flex h-full flex-col overflow-hidden bg-[var(--t-bg)]">
  <!-- Compact Top Header -->
  <header class="flex h-10 shrink-0 items-center justify-between gap-3 border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3">
    <div class="flex min-w-0 items-center gap-2">
      <h1 class="text-sm font-semibold tracking-tight text-[var(--t-text)]">Settings &amp; Theming</h1>
      <code class="hidden truncate font-mono text-[11px] text-[var(--t-muted)] sm:inline">
        {cfg?.config_path || '~/.config/fmm/config.json'}
      </code>
    </div>
    <div class="flex shrink-0 items-center gap-2">
      {#if nixManaged}
        <span
          class="inline-flex h-6 items-center gap-1 rounded-[3px] bg-purple-500/15 px-2 text-[11px] font-medium text-purple-300"
          title="Themes can still be previewed live below — copy the Nix snippet to persist declaratively"
        >
          <Lock class="h-3 w-3" />
          Nix-Managed (Live Theme Preview Enabled)
        </span>
      {:else}
        <button
          onclick={saveSettings}
          class="inline-flex h-7 items-center gap-1 rounded-[3px] bg-[var(--t-accent)] px-2.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 cursor-pointer"
        >
          <Save class="h-3 w-3" />
          Save Changes
        </button>
      {/if}
    </div>
  </header>

  <div class="flex-1 overflow-y-auto p-3 space-y-3">
    <!-- Custom Theming Panel (full width, live preview even on NixOS!) -->
    <section class="overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
      <div class="flex h-8 items-center justify-between border-b border-[var(--t-border)] px-3">
        <div class="flex items-center gap-1.5">
          <Palette class="h-3.5 w-3.5 text-[var(--t-accent)]" />
          <h2 class="text-xs font-semibold text-[var(--t-text)]">Theme &amp; Custom Colors</h2>
        </div>
        <div class="flex items-center gap-2">
          <button
            onclick={() => (showCustomColors = !showCustomColors)}
            class="h-6 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
          >
            {showCustomColors ? 'Hide Custom Colors' : 'Customize Colors'}
          </button>
          {#if Object.keys(customColors).length > 0}
            <button
              onclick={resetCustomColors}
              class="inline-flex h-6 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-muted)] hover:bg-[var(--t-hover)] hover:text-[var(--t-text)] cursor-pointer"
            >
              <RotateCcw class="h-3 w-3" />
              Reset
            </button>
          {/if}
        </div>
      </div>

      <!-- Preset Cards -->
      <div class="grid grid-cols-2 gap-2 p-3 sm:grid-cols-4 lg:grid-cols-7">
        {#each THEME_PRESETS as preset (preset.id)}
          {@const active = themeId === preset.id}
          <button
            onclick={() => selectPreset(preset.id)}
            class="flex flex-col rounded-[4px] border p-2 text-left transition cursor-pointer {active
              ? 'border-[var(--t-accent)] bg-[var(--t-hover)]'
              : 'border-[var(--t-border)] bg-[var(--t-bg)] hover:bg-[var(--t-elevated)]'}"
          >
            <div class="flex h-4 w-full overflow-hidden rounded-[2px] border border-black/30">
              <span class="flex-1" style={`background: ${preset.palette.bg};`}></span>
              <span class="flex-1" style={`background: ${preset.palette.surface};`}></span>
              <span class="flex-1" style={`background: ${preset.palette.accent};`}></span>
              <span class="flex-1" style={`background: ${preset.palette.secondary};`}></span>
            </div>
            <span class="mt-1.5 truncate text-[11px] font-medium text-[var(--t-text)]">
              {preset.label}
            </span>
          </button>
        {/each}
      </div>

      <!-- Custom Color Override Grid -->
      {#if showCustomColors}
        <div class="grid grid-cols-2 gap-2 border-t border-[var(--t-border)] bg-[var(--t-bg)] p-3 sm:grid-cols-3 lg:grid-cols-6">
          {#each THEME_COLOR_KEYS as item (item.key)}
            {@const curHex = effectivePalette[item.key]}
            <label class="flex items-center justify-between gap-2 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-surface)] px-2 py-1.5 text-[11px]">
              <div class="min-w-0">
                <div class="truncate font-medium text-[var(--t-text)]">{item.label}</div>
                <div class="font-mono text-[10px] text-[var(--t-muted)]">{curHex}</div>
              </div>
              <input
                type="color"
                value={curHex}
                oninput={(e) => setCustomColor(item.key, (e.currentTarget as HTMLInputElement).value)}
                class="h-6 w-6 shrink-0 cursor-pointer rounded border border-[var(--t-border)] bg-transparent p-0"
              />
            </label>
          {/each}
        </div>
      {/if}
    </section>

    <!-- Dense 2-Column Settings Grid -->
    <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
      <!-- UI, Sync & Thumbnails -->
      <section class="overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
        <div class="flex h-8 items-center gap-1.5 border-b border-[var(--t-border)] px-3">
          <Cog class="h-3.5 w-3.5 text-[var(--t-secondary)]" />
          <h2 class="text-xs font-semibold text-[var(--t-text)]">UI, Auto-Sync &amp; Thumbnails</h2>
        </div>

        <div class="divide-y divide-[var(--t-divider)] text-xs">
          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-[var(--t-text)]">Auto-Sync Mod Portal Catalog</div>
              <div class="text-[11px] text-[var(--t-muted)]">Refresh SQLite on startup when empty or expired</div>
            </div>
            <input type="checkbox" bind:checked={autoSyncCatalog} disabled={nixManaged} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
          </label>

          <div class="grid grid-cols-2 divide-x divide-[var(--t-divider)]">
            <div class="flex items-center justify-between gap-2 px-3 py-2">
              <span class="text-[var(--t-text)]">Cache TTL (h)</span>
              <input
                type="number"
                min="1"
                max="720"
                bind:value={cacheTTLHours}
                disabled={nixManaged}
                class="h-6 w-16 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-right font-mono text-[11px] text-[var(--t-text)] disabled:opacity-50"
              />
            </div>
            <div class="flex items-center justify-between gap-2 px-3 py-2">
              <span class="text-[var(--t-text)]" title="0 = startup check only">Periodic Sync (h)</span>
              <input
                type="number"
                min="0"
                max="720"
                bind:value={autoSyncIntervalHours}
                disabled={nixManaged}
                class="h-6 w-16 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-right font-mono text-[11px] text-[var(--t-text)] disabled:opacity-50"
              />
            </div>
          </div>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-[var(--t-text)]">Show Mod Thumbnails</div>
              <div class="text-[11px] text-[var(--t-muted)]">Render icons in Mods, Discover &amp; Inspector</div>
            </div>
            <input type="checkbox" bind:checked={showThumbs} disabled={nixManaged} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
          </label>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-[var(--t-text)]">Cache Thumbnails on Disk</div>
              <div class="text-[11px] text-[var(--t-muted)]">Persist icons locally for instant offline loads</div>
            </div>
            <input type="checkbox" bind:checked={cacheThumbs} disabled={nixManaged} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
          </label>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-[var(--t-text)]">Compact Mod Rows</div>
              <div class="text-[11px] text-[var(--t-muted)]">34px single-line rows for 400+ mod packs</div>
            </div>
            <input type="checkbox" bind:checked={compact} disabled={nixManaged} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
          </label>

          <div class="grid grid-cols-2 divide-x divide-[var(--t-divider)]">
            <div class="flex items-center justify-between gap-2 px-3 py-2">
              <span class="text-[var(--t-text)]">UI Scale (%)</span>
              <input
                type="number"
                min="75"
                max="130"
                step="5"
                bind:value={uiScale}
                disabled={nixManaged}
                class="h-6 w-16 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-right font-mono text-[11px] text-[var(--t-text)] disabled:opacity-50"
              />
            </div>
            <div class="flex items-center justify-between gap-2 px-3 py-2">
              <span class="text-[var(--t-text)]">Thumb Cap (MiB)</span>
              <input
                type="number"
                min="10"
                max="4096"
                bind:value={thumbCapMB}
                disabled={nixManaged}
                class="h-6 w-16 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-right font-mono text-[11px] text-[var(--t-text)] disabled:opacity-50"
              />
            </div>
          </div>
        </div>
      </section>

      <!-- Desktop Window & Launch Wrapper -->
      <section class="overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
        <div class="flex h-8 items-center gap-1.5 border-b border-[var(--t-border)] px-3">
          <Monitor class="h-3.5 w-3.5 text-sky-400" />
          <h2 class="text-xs font-semibold text-[var(--t-text)]">Desktop Window &amp; Launch Wrapper</h2>
        </div>

        <div class="divide-y divide-[var(--t-divider)] text-xs">
          <div class="grid grid-cols-3 divide-x divide-[var(--t-divider)]">
            <div class="flex items-center justify-between gap-1.5 px-3 py-2">
              <span class="text-[var(--t-muted)]">W</span>
              <input
                type="number"
                min="400"
                bind:value={deskWidth}
                disabled={nixManaged}
                class="h-6 w-16 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-1.5 text-right font-mono text-[11px] text-[var(--t-text)] disabled:opacity-50"
              />
            </div>
            <div class="flex items-center justify-between gap-1.5 px-3 py-2">
              <span class="text-[var(--t-muted)]">H</span>
              <input
                type="number"
                min="300"
                bind:value={deskHeight}
                disabled={nixManaged}
                class="h-6 w-16 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-1.5 text-right font-mono text-[11px] text-[var(--t-text)] disabled:opacity-50"
              />
            </div>
            <div class="flex items-center justify-between gap-1.5 px-3 py-2">
              <select
                bind:value={deskStartState}
                disabled={nixManaged}
                class="h-6 w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-1.5 text-[11px] text-[var(--t-text)] disabled:opacity-50"
              >
                <option value="normal">normal</option>
                <option value="maximised">maximised</option>
                <option value="fullscreen">fullscreen</option>
              </select>
            </div>
          </div>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-[var(--t-text)]">Clear Wayland Geometry Hints</div>
              <div class="text-[11px] text-[var(--t-muted)]">Prevents tiling &amp; fullscreen gaps on Wayland</div>
            </div>
            <input type="checkbox" bind:checked={deskClearHints} disabled={nixManaged} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
          </label>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-[var(--t-text)]">Disable WebKit DMABUF Renderer</div>
              <div class="text-[11px] text-[var(--t-muted)]">Avoids blank window on Wayland/NVIDIA</div>
            </div>
            <input type="checkbox" bind:checked={deskDisableDMABUF} disabled={nixManaged} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
          </label>

          <label class="flex items-center justify-between gap-3 px-3 py-2">
            <div>
              <div class="font-medium text-[var(--t-text)]">Frameless Window</div>
              <div class="text-[11px] text-[var(--t-muted)]">Hide OS window titlebar &amp; decorations</div>
            </div>
            <input type="checkbox" bind:checked={deskFrameless} disabled={nixManaged} class="h-3.5 w-3.5 accent-[var(--t-accent)]" />
          </label>

          <div class="px-3 py-2">
            <div class="flex items-center justify-between gap-2">
              <span class="font-medium text-[var(--t-text)]">Launch Wrapper</span>
              <span class="font-mono text-[10px] text-[var(--t-muted)]">auto | steam | direct | custom</span>
            </div>
            <input
              type="text"
              placeholder="auto (steam-run on NixOS)"
              bind:value={launchWrapper}
              disabled={nixManaged}
              class="mt-1.5 h-7 w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 font-mono text-[11px] text-[var(--t-text)] placeholder:text-[var(--t-muted)]/60 disabled:opacity-50"
            />
          </div>
        </div>
      </section>

      <!-- Active Runtime & Policies -->
      <section class="overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
        <div class="flex h-8 items-center border-b border-[var(--t-border)] px-3">
          <h2 class="text-xs font-semibold text-[var(--t-text)]">Active Runtime &amp; Policies</h2>
        </div>
        <dl class="divide-y divide-[var(--t-divider)] text-xs">
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="text-[var(--t-muted)]">Factorio Version</dt>
            <dd class="font-mono text-[var(--t-text)]">{cfg?.factorio_version}</dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="text-[var(--t-muted)]">Link Mode / Workers</dt>
            <dd class="font-mono text-[var(--t-text)]">{cfg?.link_mode} · {cfg?.concurrency} workers</dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="text-[var(--t-muted)]">Credentials</dt>
            <dd class="truncate font-mono text-[var(--t-text)]">
              {ov?.username ? `${ov.username} (${ov.credentials_src})` : 'not configured'}
            </dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="text-[var(--t-muted)]">Compression</dt>
            <dd class="font-mono text-[var(--t-text)]">
              {cfg?.compression.mode} L{cfg?.compression.level} · cold dedup: {cfg?.compression.cold_dedup ? 'on' : 'off'}
            </dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="text-[var(--t-muted)]">Retention</dt>
            <dd class="font-mono text-[var(--t-text)] tabular-nums">
              {cfg?.retention.days}d · {cfg?.retention.max_versions_per_mod} vers · {cfg?.retention.max_snapshots} snaps
            </dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="shrink-0 text-[var(--t-muted)]">Data Dir</dt>
            <dd class="truncate font-mono text-[11px] text-[var(--t-text)]" title={cfg?.data_dir}>{cfg?.data_dir}</dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="shrink-0 text-[var(--t-muted)]">Factorio Data</dt>
            <dd class="truncate font-mono text-[11px] text-[var(--t-text)]" title={cfg?.factorio_data_dir}>{cfg?.factorio_data_dir}</dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="shrink-0 text-[var(--t-muted)]">Factorio Binary</dt>
            <dd class="truncate font-mono text-[11px] text-[var(--t-text)]" title={cfg?.factorio_binary}>{cfg?.factorio_binary || 'auto'}</dd>
          </div>
          <div class="flex justify-between gap-4 px-3 py-1.5">
            <dt class="shrink-0 text-[var(--t-muted)]">Launch Wrapper</dt>
            <dd class="truncate font-mono text-[11px] text-[var(--t-text)]" title={cfg?.launch_wrapper || 'auto'}>
              {cfg?.launch_wrapper || 'auto (steam-run on NixOS)'}
            </dd>
          </div>
        </dl>
      </section>

      <!-- NixOS / Home Manager Declarative Snippet -->
      <section class="flex flex-col overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
        <div class="flex h-8 items-center justify-between border-b border-[var(--t-border)] px-3">
          <h2 class="text-xs font-semibold text-purple-300">NixOS / Home Manager Snippet</h2>
          <button
            onclick={copyNix}
            class="inline-flex h-6 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
          >
            {#if copied}
              <Check class="h-3 w-3 text-[var(--t-accent)]" />
              Copied
            {:else}
              <Copy class="h-3 w-3" />
              Copy Nix
            {/if}
          </button>
        </div>
        <pre
          class="flex-1 overflow-auto bg-[var(--t-well)] p-3 font-mono text-[11px] leading-relaxed text-[var(--t-text)]"
        >{nixSnippet}</pre>
      </section>
    </div>
  </div>
</div>
