<script lang="ts">
  import {
    Wrench,
    RefreshCw,
    CheckCircle2,
    AlertTriangle,
    Bug,
    GitBranch,
    Play,
    Check,
    X,
    RotateCcw,
  } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';
  import type { BisectStatusResponse, DiagnoseReport } from '../lib/types';

  let diagLoading = $state(false);
  let diag = $state<DiagnoseReport | null>(null);
  let diagError = $state('');

  let bisect = $state<BisectStatusResponse | null>(null);
  let bisectBusy = $state(false);
  let keepModsInput = $state('');

  const issues = $derived(store.pack?.health?.issues || []);

  async function loadBisect() {
    if (!store.selectedPackId) return;
    try {
      bisect = await api.bisectStatus(store.selectedPackId);
    } catch {
      bisect = null;
    }
  }

  $effect(() => {
    void store.selectedPackId;
    void loadBisect();
  });

  async function startBisect() {
    if (!store.selectedPackId || bisectBusy) return;
    bisectBusy = true;
    try {
      const keep = keepModsInput
        .split(/[\s,]+/)
        .map((s) => s.trim())
        .filter(Boolean);
      bisect = await api.bisectStart(store.selectedPackId, keep);
      store.notify('Started binary-search bisect (auto-saved recovery snapshot).', 'info');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    } finally {
      bisectBusy = false;
    }
  }

  async function stepBisect(verdict: 'good' | 'bad') {
    if (!store.selectedPackId || bisectBusy) return;
    bisectBusy = true;
    try {
      bisect = await api.bisectStep(store.selectedPackId, verdict);
      if (bisect.state?.found_culprit) {
        store.notify(`Bisect found culprit mod: ${bisect.state.found_culprit}!`, 'success');
      } else {
        store.notify(
          `Bisect step ${bisect.state?.step}: ${bisect.state?.suspects.length} suspects left (~${bisect.steps_remaining} launches).`,
          'info'
        );
      }
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    } finally {
      bisectBusy = false;
    }
  }

  async function resetBisect() {
    if (!store.selectedPackId || bisectBusy) return;
    bisectBusy = true;
    try {
      await api.bisectReset(store.selectedPackId);
      bisect = { active: false, state: null, steps_remaining: 0 };
      store.notify('Bisect cancelled and original enabled mods restored.', 'success');
      await store.refreshAll();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    } finally {
      bisectBusy = false;
    }
  }

  async function launchForBisect() {
    if (!store.selectedPackId) return;
    try {
      const res = await api.launchPack(store.selectedPackId);
      store.notify(`Launched Factorio (PID ${res.pid}) to test bisect step.`, 'info');
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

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

<div class="h-full overflow-y-auto bg-[var(--t-bg)] p-3 space-y-3">
  <!-- Interactive Binary-Search Crash Bisect -->
  <section class="overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
    <div class="flex h-9 items-center justify-between border-b border-[var(--t-border)] px-3">
      <div class="flex items-center gap-1.5">
        <GitBranch class="h-3.5 w-3.5 text-[var(--t-accent)]" />
        <h2 class="text-xs font-semibold text-[var(--t-text)]">Crash Bisect (Binary Search)</h2>
        {#if bisect?.active && bisect.state}
          <span class="rounded-[2px] bg-[var(--t-accent)]/20 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-[var(--t-accent)]">
            ACTIVE · Step {bisect.state.step}
          </span>
        {/if}
      </div>

      {#if bisect?.active}
        <button
          onclick={resetBisect}
          disabled={bisectBusy}
          class="inline-flex h-6 items-center gap-1 rounded-[3px] border border-red-500/30 bg-red-500/15 px-2 text-[11px] font-medium text-red-300 hover:bg-red-500/25 cursor-pointer"
        >
          <RotateCcw class="h-3 w-3" />
          Reset &amp; Restore
        </button>
      {/if}
    </div>

    <div class="p-3 text-xs">
      {#if !bisect?.active || !bisect.state}
        <div class="flex flex-wrap items-center justify-between gap-2.5">
          <div class="min-w-0 flex-1 text-[11px] text-[var(--t-muted)]">
            Pinpoints a crashing mod out of 400+ mods in ~9 launches by splitting enabled mods in half each step (auto-saves a snapshot first).
          </div>
          <div class="flex flex-wrap items-center gap-1.5">
            <input
              type="text"
              bind:value={keepModsInput}
              placeholder="Always keep enabled (e.g. flib, space-age)"
              class="h-7 w-56 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 font-mono text-[11px] text-[var(--t-text)] placeholder:text-[var(--t-muted)]/60"
            />
            <button
              onclick={startBisect}
              disabled={bisectBusy}
              class="inline-flex h-7 items-center gap-1 rounded-[3px] bg-[var(--t-accent)] px-2.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 disabled:opacity-50 cursor-pointer"
            >
              <GitBranch class="h-3 w-3" />
              Start Bisect
            </button>
          </div>
        </div>
      {:else if bisect.state.found_culprit}
        <div class="flex flex-wrap items-center justify-between gap-3 rounded-[3px] border border-red-500/40 bg-red-500/10 p-3">
          <div>
            <div class="text-[11px] uppercase tracking-wider text-red-300 font-semibold">Culprit Mod Found</div>
            <div class="mt-0.5 font-mono text-sm font-bold text-zinc-50">{bisect.state.found_culprit}</div>
            <div class="mt-0.5 text-[11px] text-[var(--t-muted)]">
              Click Reset &amp; Restore to restore your pack, then disable or roll back this mod.
            </div>
          </div>
          <div class="flex items-center gap-1.5">
            <button
              onclick={async () => {
                const culprit = bisect?.state?.found_culprit;
                await resetBisect();
                if (culprit) await cascadeDisable(culprit);
              }}
              class="h-7 rounded-[3px] border border-red-500/35 bg-red-500/20 px-2.5 text-xs font-semibold text-red-200 hover:bg-red-500/30 cursor-pointer"
            >
              Restore &amp; Cascade Off Culprit
            </button>
            <button
              onclick={resetBisect}
              class="h-7 rounded-[3px] bg-[var(--t-accent)] px-2.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 cursor-pointer"
            >
              Restore Pack Only
            </button>
          </div>
        </div>
      {:else}
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="space-y-0.5 font-mono text-[11px] tabular-nums">
            <div class="text-[var(--t-text)]">
              Suspects remaining: <strong class="text-[var(--t-accent)]">{bisect.state.suspects.length}</strong> ·
              Testing now: <strong>{bisect.state.current_testing.length}</strong> ·
              Est. launches left: <strong>~{bisect.steps_remaining}</strong>
            </div>
            <div class="text-[var(--t-muted)]">
              Launch Factorio with this active half, then mark whether it loaded cleanly (Good) or crashed (Bad).
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <button
              onclick={launchForBisect}
              class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2.5 text-xs font-medium text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
            >
              <Play class="h-3 w-3 text-[var(--t-accent)]" />
              Launch Test
            </button>
            <button
              onclick={() => stepBisect('good')}
              disabled={bisectBusy}
              class="inline-flex h-7 items-center gap-1 rounded-[3px] bg-emerald-500/20 border border-emerald-500/40 px-2.5 text-xs font-semibold text-emerald-300 hover:bg-emerald-500/30 cursor-pointer"
            >
              <Check class="h-3.5 w-3.5" />
              Good (No Crash)
            </button>
            <button
              onclick={() => stepBisect('bad')}
              disabled={bisectBusy}
              class="inline-flex h-7 items-center gap-1 rounded-[3px] bg-red-500/20 border border-red-500/40 px-2.5 text-xs font-semibold text-red-300 hover:bg-red-500/30 cursor-pointer"
            >
              <X class="h-3.5 w-3.5" />
              Bad (Crashed)
            </button>
          </div>
        </div>
      {/if}
    </div>
  </section>

  <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
    <!-- Dependency Health -->
    <section class="overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
      <div class="flex h-9 items-center justify-between border-b border-[var(--t-border)] px-3">
        <div class="flex items-center gap-1.5">
          <AlertTriangle class="h-3.5 w-3.5 text-amber-400" />
          <h2 class="text-xs font-semibold text-[var(--t-text)]">
            Dependency Health <span class="font-mono text-[var(--t-muted)] tabular-nums">({issues.length})</span>
          </h2>
        </div>
        <button
          onclick={fixDeps}
          class="inline-flex h-6 items-center gap-1 rounded-[3px] bg-[var(--t-secondary)] px-2 text-[11px] font-semibold text-[#1a161c] hover:brightness-110 cursor-pointer"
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
                <span class="font-mono font-medium text-[var(--t-text)]">{iss.mod}</span>
                <span class="text-[var(--t-muted)]">→</span>
                <span class="font-mono text-[var(--t-text)]">{iss.target}</span>
              </div>
              <p class="mt-0.5 text-[11px] text-[var(--t-muted)]">{iss.message}</p>
            </div>
          {/each}
        </div>
      {/if}
    </section>

    <!-- Crash Log Analyzer -->
    <section class="overflow-hidden rounded-[4px] border border-[var(--t-border)] bg-[var(--t-surface)]">
      <div class="flex h-9 items-center justify-between border-b border-[var(--t-border)] px-3">
        <div class="flex items-center gap-1.5">
          <Bug class="h-3.5 w-3.5 text-red-400" />
          <h2 class="text-xs font-semibold text-[var(--t-text)]">Crash Log Analyzer</h2>
        </div>
        <button
          onclick={runDiagnose}
          disabled={diagLoading}
          class="inline-flex h-6 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] font-medium text-[var(--t-text)] hover:bg-[var(--t-hover)] disabled:opacity-40 cursor-pointer"
        >
          <RefreshCw class="h-3 w-3 {diagLoading ? 'animate-spin' : ''}" />
          Analyze Log
        </button>
      </div>

      <div class="p-3 text-xs">
        {#if diagLoading}
          <div class="py-4 text-[var(--t-muted)]">Inspecting latest Factorio log...</div>
        {:else if diagError}
          <div class="rounded border border-red-500/30 bg-red-500/10 p-2.5 text-red-300">
            {diagError}
          </div>
        {:else if !diag}
          <p class="text-[var(--t-muted)]">
            Click <strong class="text-[var(--t-text)]">Analyze Log</strong> to inspect this pack's newest launch log (or
            <code class="font-mono">factorio-current.log</code>) for Lua/prototype crashes and implicated mods.
          </p>
        {:else}
          <div class="space-y-3">
            <div class="truncate font-mono text-[10px] text-[var(--t-muted)]">{diag.LogPath}</div>
            <div>
              {#if diag.ErrorSummary}
                <span class="rounded bg-red-500/20 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-red-300">
                  ERROR
                </span>
                <span class="ml-1.5 font-medium text-[var(--t-text)]">{diag.ErrorSummary}</span>
              {:else}
                <span class="rounded bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-300">
                  {diag.CleanShutdown ? 'Clean Shutdown' : 'No Fatal Errors Found'}
                </span>
              {/if}
            </div>

            {#if diag.ImplicatedMods && diag.ImplicatedMods.length > 0}
              <div>
                <h3 class="mb-1 text-[11px] font-semibold uppercase tracking-wider text-[var(--t-muted)]">
                  Implicated Mods ({diag.ImplicatedMods.length})
                </h3>
                <div class="divide-y divide-[var(--t-divider)] rounded-[3px] border border-[var(--t-border)] bg-[var(--t-bg)]">
                  {#each diag.ImplicatedMods as m}
                    <div class="flex items-center justify-between gap-2 px-2.5 py-1.5">
                      <div class="min-w-0">
                        <div class="font-mono text-[11px] font-medium text-[var(--t-text)]">
                          {m.Name} {m.Version ? `v${m.Version}` : ''}
                        </div>
                        {#if m.Evidence?.[0]}
                          <div class="truncate text-[10px] text-[var(--t-muted)]">{m.Evidence[0]}</div>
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
                            class="h-6 rounded bg-[var(--t-secondary)] px-2 text-[10px] font-semibold text-[#1a161c] hover:brightness-110 cursor-pointer"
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
                <h3 class="mb-1 text-[11px] font-semibold uppercase tracking-wider text-[var(--t-muted)]">Suggestions</h3>
                <ul class="list-disc space-y-0.5 pl-4 text-[11px] text-[var(--t-muted)]">
                  {#each diag.Suggestions as s}
                    <li>{s}</li>
                  {/each}
                </ul>
              </div>
            {/if}

            {#if diag.ErrorLines && diag.ErrorLines.length > 0}
              <div>
                <h3 class="mb-1 text-[11px] font-semibold uppercase tracking-wider text-[var(--t-muted)]">Error Excerpt</h3>
                <pre
                  class="max-h-52 overflow-auto whitespace-pre-wrap rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] p-2.5 font-mono text-[11px] text-[var(--t-text)]"
                >{diag.ErrorLines.join('\n')}</pre>
              </div>
            {/if}
          </div>
        {/if}
      </div>
    </section>
  </div>
</div>
