<script lang="ts">
  import { Cog, Copy, Check, Lock, Save } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';

  const ov = $derived(store.overview);
  const cfg = $derived(ov?.config);
  const webCfg = $derived(ov?.web);
  const nixManaged = $derived(!!webCfg?.nix_managed);

  let showThumbs = $state(true);
  let cacheThumbs = $state(true);
  let thumbCapMB = $state(150);
  let copied = $state(false);

  $effect(() => {
    if (webCfg) {
      showThumbs = webCfg.show_thumbnails !== false;
      cacheThumbs = webCfg.cache_thumbnails !== false;
      thumbCapMB = webCfg.thumbnail_cache_mb || 150;
    }
  });

  const nixSnippet = $derived(
    `programs.fmm.settings = {\n` +
      `  factorio_version = "${cfg?.factorio_version || '2.0'}";\n` +
      `  link_mode = "${cfg?.link_mode || 'reflink'}";\n` +
      `  concurrency = ${cfg?.concurrency || 8};\n` +
      `  web = {\n` +
      `    addr = "${webCfg?.addr || '127.0.0.1:4777'}";\n` +
      `    open_browser = ${webCfg?.open_browser !== false};\n` +
      `    cache_thumbnails = ${cacheThumbs};\n` +
      `    show_thumbnails = ${showThumbs};\n` +
      `    thumbnail_cache_mb = ${thumbCapMB};\n` +
      `  };\n` +
      `};`
  );

  async function saveWebSettings() {
    try {
      await api.updateWebConfig({
        show_thumbnails: showThumbs,
        cache_thumbnails: cacheThumbs,
        thumbnail_cache_mb: Number(thumbCapMB) || 150,
      });
      store.notify('Saved Web UI settings to config.json.', 'success');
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

<div class="flex h-full flex-col overflow-y-auto p-6">
  <div class="mb-5 flex flex-wrap items-center justify-between gap-3">
    <div>
      <h1 class="text-xl font-bold tracking-tight text-zinc-50">FMM Configuration</h1>
      <p class="mt-0.5 text-xs text-zinc-400">
        Active declarative settings from <code class="font-mono text-zinc-300">{cfg?.config_path || '~/.config/fmm/config.json'}</code>
      </p>
    </div>
    {#if nixManaged}
      <span
        class="inline-flex items-center gap-1.5 rounded-full bg-purple-500/15 px-3 py-1 text-xs font-semibold text-purple-300 ring-1 ring-purple-500/35"
      >
        <Lock class="h-3.5 w-3.5" />
        Nix-Managed (Read-Only /nix/store)
      </span>
    {/if}
  </div>

  <div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
    <!-- Web UI & Thumbnail Settings -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-5">
      <div class="mb-3 flex items-center gap-2">
        <Cog class="h-4 w-4 text-amber-400" />
        <h2 class="text-sm font-bold text-zinc-100">Web UI &amp; Thumbnail Cache</h2>
      </div>

      <div class="space-y-3 text-xs">
        <label class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div>
            <div class="font-semibold text-zinc-100">Show Mod Portal Thumbnails</div>
            <div class="text-zinc-400">Display mod icons in Installed Mods, Discover Portal, and Inspector</div>
          </div>
          <input
            type="checkbox"
            bind:checked={showThumbs}
            disabled={nixManaged}
            class="h-4 w-4 accent-amber-500"
          />
        </label>

        <label class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div>
            <div class="font-semibold text-zinc-100">Cache Thumbnails Locally on Disk</div>
            <div class="text-zinc-400">Store Mod Portal images in mutable DataDir so they load offline &amp; fast</div>
          </div>
          <input
            type="checkbox"
            bind:checked={cacheThumbs}
            disabled={nixManaged}
            class="h-4 w-4 accent-amber-500"
          />
        </label>

        <div class="flex items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#10131a] p-3">
          <div>
            <div class="font-semibold text-zinc-100">Thumbnail Disk Cache Cap (MiB)</div>
            <div class="text-zinc-400">Oldest images are automatically evicted when exceeded</div>
          </div>
          <input
            type="number"
            min="10"
            max="4096"
            bind:value={thumbCapMB}
            disabled={nixManaged}
            class="w-24 rounded-lg border border-zinc-700 bg-[#0b0d12] px-2.5 py-1 text-right font-mono text-zinc-100 disabled:opacity-50"
          />
        </div>

        {#if !nixManaged}
          <button
            onclick={saveWebSettings}
            class="inline-flex items-center gap-1.5 rounded-xl bg-amber-500 px-3.5 py-2 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
          >
            <Save class="h-3.5 w-3.5" />
            Save Web UI Settings
          </button>
        {:else}
          <div class="rounded-xl border border-purple-500/30 bg-purple-500/5 p-3">
            <div class="mb-2 flex items-center justify-between">
              <span class="font-semibold text-purple-200">NixOS / Home Manager Snippet</span>
              <button
                onclick={copyNix}
                class="inline-flex items-center gap-1 rounded-lg border border-zinc-700 bg-zinc-800 px-2 py-1 text-[11px] text-zinc-200 hover:bg-zinc-700 cursor-pointer"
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
              class="overflow-x-auto rounded-lg border border-zinc-800 bg-[#0b0d12] p-3 font-mono text-[11px] text-zinc-300"
            >{nixSnippet}</pre>
          </div>
        {/if}
      </div>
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
      </dl>
    </section>
  </div>
</div>
