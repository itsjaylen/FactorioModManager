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

<div class="h-full overflow-y-auto bg-[var(--t-bg)] p-3">
  <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
    <!-- Dependency Health -->
    <section class="overflow-hidden rounded-md border border-[var(--t-border)] bg-[var(--t-surface)]">
      <div class="flex h-9 items-center justify-between border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3">
        <div class="flex items-center gap-1.5">
          <AlertTriangle class="h-3.5 w-3.5 text-amber-400" />
          <h2 class="text-xs font-semibold text-zinc-100">
            Dependency Health <span class="font-mono text-zinc-500 tabular-nums">({issues.length})</span>
          </h2>
        </div>
        <button
          onclick={fixDeps}
          class="inline-flex h-6 items-center gap-1 rounded bg-amber-500 px-2 text-[11px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
        >
          <Wrench class="h-3 w-3" />
          Auto-Fix
        </button>
      </div>

      {#if issues.length === 0}
        <div class="flex items-center gap-2 p-4 text-xs text-emerald-400">
          <CheckCircle2 class="h-4 w-4 shrink-0" />
          <span>All enabled mod dependencies are healthy.</span>
        </div>
      {:else}
        <div class="divide-y divide-[var(--t-divider)]">
          {#each issues as iss}
            <div class="px-3 py-2 text-xs">
              <div class="flex items-center gap-1.5">
                <span
                  class="rounded px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase {iss.severity === 'error'
                    ? 'bg-red-500/20 text-red-300'
                    : 'bg-amber-500/20 text-amber-300'}"
                >
                  {iss.severity}
                </span>
                <span class="font-mono font-medium text-zinc-100">{iss.mod}</span>
                <span class="text-zinc-600">→</span>
                <span class="font-mono text-zinc-300">{iss.target}</span>
              </div>
              <p class="mt-0.5 text-[11px] text-zinc-400">{iss.message}</p>
            </div>
          {/each}
        </div>
      {/if}
    </section>

    <!-- Crash Log Analyzer -->
    <section class="overflow-hidden rounded-md border border-[var(--t-border)] bg-[var(--t-surface)]">
      <div class="flex h-9 items-center justify-between border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3">
        <div class="flex items-center gap-1.5">
          <Bug class="h-3.5 w-3.5 text-red-400" />
          <h2 class="text-xs font-semibold text-zinc-100">Crash Log Analyzer</h2>
        </div>
        <button
          onclick={runDiagnose}
          disabled={diagLoading}
          class="inline-flex h-6 items-center gap-1 rounded border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] font-medium text-zinc-200 hover:bg-[var(--t-hover)] disabled:opacity-40 cursor-pointer"
        >
          <RefreshCw class="h-3 w-3 {diagLoading ? 'animate-spin' : ''}" />
          Analyze Log
        </button>
      </div>

      <div class="p-3 text-xs">
        {#if diagLoading}
          <div class="py-4 text-zinc-400">Inspecting factorio-current.log...</div>
        {:else if diagError}
          <div class="rounded border border-red-500/30 bg-red-500/10 p-2.5 text-red-300">
            {diagError}
          </div>
        {:else if !diag}
          <p class="text-zinc-500">
            Click <strong class="text-zinc-300">Analyze Log</strong> to inspect
            <code class="font-mono text-zinc-400">factorio-current.log</code> for Lua/prototype crashes and implicated mods.
          </p>
        {:else}
          <div class="space-y-3">
            <div class="truncate font-mono text-[10px] text-zinc-500">{diag.LogPath}</div>
            <div>
              {#if diag.ErrorSummary}
                <span class="rounded bg-red-500/20 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-red-300">
                  ERROR
                </span>
                <span class="ml-1.5 font-medium text-zinc-100">{diag.ErrorSummary}</span>
              {:else}
                <span class="rounded bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-300">
                  {diag.CleanShutdown ? 'Clean Shutdown' : 'No Fatal Errors Found'}
                </span>
              {/if}
            </div>

            {#if diag.ImplicatedMods && diag.ImplicatedMods.length > 0}
              <div>
                <h3 class="mb-1 text-[11px] font-semibold uppercase tracking-wider text-zinc-400">
                  Implicated Mods ({diag.ImplicatedMods.length})
                </h3>
                <div class="divide-y divide-[var(--t-divider)] rounded-md border border-[var(--t-border)] bg-[var(--t-bg)]">
                  {#each diag.ImplicatedMods as m}
                    <div class="flex items-center justify-between gap-2 px-2.5 py-1.5">
                      <div class="min-w-0">
                        <div class="font-mono text-[11px] font-medium text-zinc-100">
                          {m.Name} {m.Version ? `v${m.Version}` : ''}
                        </div>
                        {#if m.Evidence?.[0]}
                          <div class="truncate text-[10px] text-zinc-500">{m.Evidence[0]}</div>
                        {/if}
                      </div>
                      <div class="flex shrink-0 gap-1">
                        {#if m.InPack && m.Enabled}
                          <button
                            onclick={() => cascadeDisable(m.Name)}
                            class="h-6 rounded border border-red-500/30 bg-red-500/15 px-2 text-[10px] font-medium text-red-300 hover:bg-red-500/25 cursor-pointer"
                          >
                            Cascade Off
                          </button>
                        {/if}
                        {#if m.CanRollback}
                          <button
                            onclick={() => rollback(m.Name, m.RollbackVer)}
                            class="h-6 rounded bg-amber-500 px-2 text-[10px] font-semibold text-zinc-950 hover:bg-amber-400 cursor-pointer"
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
                <h3 class="mb-1 text-[11px] font-semibold uppercase tracking-wider text-zinc-400">Suggestions</h3>
                <ul class="list-disc space-y-0.5 pl-4 text-[11px] text-zinc-400">
                  {#each diag.Suggestions as s}
                    <li>{s}</li>
                  {/each}
                </ul>
              </div>
            {/if}

            {#if diag.ErrorLines && diag.ErrorLines.length > 0}
              <div>
                <h3 class="mb-1 text-[11px] font-semibold uppercase tracking-wider text-zinc-400">Error Excerpt</h3>
                <pre
                  class="max-h-52 overflow-auto whitespace-pre-wrap rounded-md border border-[var(--t-border)] bg-[var(--t-well)] p-2.5 font-mono text-[11px] text-zinc-300"
                >{diag.ErrorLines.join('\n')}</pre>
              </div>
            {/if}
          </div>
        {/if}
      </div>
    </section>
  </div>
</div>
