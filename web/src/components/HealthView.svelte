<script lang="ts">
  import { Wrench, RefreshCw, CheckCircle2, AlertTriangle, Bug } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';
  import type { DiagnoseReport } from '../lib/types';

  let diagLoading = $state(false);
  let diag = $state<DiagnoseReport | null>(null);
  let diagError = $state('');

  const issues = $derived(store.pack?.health?.issues || []);

  async function fixDeps() {
    if (!store.selectedPackId) return;
    try {
      await api.fixDeps(store.selectedPackId);
      store.notify('Auto-fixing dependencies in background...', 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function runDiagnose() {
    if (!store.selectedPackId) return;
    diagLoading = true;
    diagError = '';
    try {
      diag = await api.diagnose(store.selectedPackId);
    } catch (e) {
      diag = null;
      diagError = (e as Error).message;
    } finally {
      diagLoading = false;
    }
  }

  async function cascadeDisable(modName: string) {
    if (!store.selectedPackId) return;
    try {
      await api.toggleMod(store.selectedPackId, modName, true);
      store.notify(`Cascade disabled ${modName}.`, 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  async function rollback(modName: string, version: string) {
    if (!store.selectedPackId) return;
    try {
      const res = await api.rollbackMod(store.selectedPackId, modName, version);
      store.notify(`Rolled back ${modName}: ${res.from} → ${res.to}`, 'success');
      await store.refreshPack();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }
</script>

<div class="h-full overflow-y-auto p-5">
  <div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
    <!-- Dependency Health -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-4">
      <div class="mb-3 flex items-center justify-between">
        <div class="flex items-center gap-2">
          <AlertTriangle class="h-4 w-4 text-amber-400" />
          <h2 class="text-sm font-bold text-zinc-100">Dependency Health ({issues.length})</h2>
        </div>
        <button
          onclick={fixDeps}
          class="inline-flex items-center gap-1.5 rounded-lg bg-amber-500 px-3 py-1.5 text-xs font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
        >
          <Wrench class="h-3.5 w-3.5" />
          Auto-Fix Dependencies
        </button>
      </div>

      {#if issues.length === 0}
        <div class="flex flex-col items-center gap-2 py-12 text-emerald-400">
          <CheckCircle2 class="h-8 w-8" />
          <span class="text-xs font-medium">All enabled mod dependencies are healthy!</span>
        </div>
      {:else}
        <div class="space-y-2">
          {#each issues as iss}
            <div class="rounded-xl border border-zinc-800 bg-[#1b202b] p-3 text-xs">
              <div class="flex items-center gap-2">
                <span
                  class="rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase {iss.severity === 'error'
                    ? 'bg-red-500/20 text-red-300'
                    : 'bg-amber-500/20 text-amber-300'}"
                >
                  {iss.severity}
                </span>
                <span class="font-mono font-semibold text-zinc-100">{iss.mod}</span>
                <span class="text-zinc-500">→</span>
                <span class="font-mono text-zinc-200">{iss.target}</span>
              </div>
              <p class="mt-1 text-zinc-400">{iss.message}</p>
            </div>
          {/each}
        </div>
      {/if}
    </section>

    <!-- Crash Log Analyzer -->
    <section class="rounded-2xl border border-zinc-800/80 bg-[#151922] p-4">
      <div class="mb-3 flex items-center justify-between">
        <div class="flex items-center gap-2">
          <Bug class="h-4 w-4 text-red-400" />
          <h2 class="text-sm font-bold text-zinc-100">Factorio Crash Log Analyzer</h2>
        </div>
        <button
          onclick={runDiagnose}
          disabled={diagLoading}
          class="inline-flex items-center gap-1.5 rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-700 disabled:opacity-40 cursor-pointer"
        >
          <RefreshCw class="h-3.5 w-3.5 {diagLoading ? 'animate-spin' : ''}" />
          Analyze Log
        </button>
      </div>

      {#if diagLoading}
        <div class="py-12 text-center text-xs text-zinc-400">Inspecting factorio-current.log...</div>
      {:else if diagError}
        <div class="rounded-xl border border-red-500/30 bg-red-500/10 p-3 text-xs text-red-300">
          {diagError}
        </div>
      {:else if !diag}
        <p class="py-12 text-center text-xs text-zinc-500">
          Click <strong>Analyze Log</strong> to inspect <code class="font-mono text-zinc-300">factorio-current.log</code>
          for Lua/prototype crashes and implicated mods.
        </p>
      {:else}
        <div class="space-y-3 text-xs">
          <div class="truncate font-mono text-[11px] text-zinc-500">Log: {diag.LogPath}</div>
          <div>
            {#if diag.ErrorSummary}
              <span class="rounded-full bg-red-500/20 px-2 py-0.5 text-[10px] font-semibold text-red-300">
                Startup / Crash Error
              </span>
              <span class="ml-2 font-semibold text-zinc-100">{diag.ErrorSummary}</span>
            {:else}
              <span class="rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-emerald-300">
                {diag.CleanShutdown ? 'Clean Shutdown' : 'No Fatal Errors Found'}
              </span>
            {/if}
          </div>

          {#if diag.ImplicatedMods && diag.ImplicatedMods.length > 0}
            <div>
              <h3 class="mb-1.5 font-semibold text-zinc-200">
                Implicated Mods ({diag.ImplicatedMods.length})
              </h3>
              <div class="space-y-2">
                {#each diag.ImplicatedMods as m}
                  <div
                    class="flex items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-[#1b202b] p-2.5"
                  >
                    <div class="min-w-0">
                      <div class="font-mono font-semibold text-zinc-100">
                        {m.Name} {m.Version ? `v${m.Version}` : ''}
                      </div>
                      {#if m.Evidence?.[0]}
                        <div class="truncate text-[11px] text-zinc-400">{m.Evidence[0]}</div>
                      {/if}
                    </div>
                    <div class="flex shrink-0 gap-1">
                      {#if m.InPack && m.Enabled}
                        <button
                          onclick={() => cascadeDisable(m.Name)}
                          class="rounded-lg border border-red-500/35 bg-red-500/15 px-2 py-1 text-[11px] font-medium text-red-300 hover:bg-red-500/25 cursor-pointer"
                        >
                          Cascade Off
                        </button>
                      {/if}
                      {#if m.CanRollback}
                        <button
                          onclick={() => rollback(m.Name, m.RollbackVer)}
                          class="rounded-lg bg-amber-500 px-2 py-1 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
                        >
                          Rollback v{m.RollbackVer}
                        </button>
                      {/if}
                    </div>
                  </div>
                {/each}
              </div>
            </div>
          {/if}

          {#if diag.Suggestions && diag.Suggestions.length > 0}
            <div>
              <h3 class="mb-1 font-semibold text-zinc-300">Suggestions</h3>
              <ul class="list-disc space-y-1 pl-4 text-zinc-400">
                {#each diag.Suggestions as s}
                  <li>{s}</li>
                {/each}
              </ul>
            </div>
          {/if}

          {#if diag.ErrorLines && diag.ErrorLines.length > 0}
            <div>
              <h3 class="mb-1 font-semibold text-zinc-300">Error Excerpt</h3>
              <pre
                class="max-h-56 overflow-auto whitespace-pre-wrap rounded-xl border border-zinc-800 bg-[#0b0d12] p-3 font-mono text-[11px] text-zinc-300"
              >{diag.ErrorLines.join('\n')}</pre>
            </div>
          {/if}
        </div>
      {/if}
    </section>
  </div>
</div>
