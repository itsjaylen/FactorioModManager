<script lang="ts">
  import {
    RefreshCw,
    Search,
    Copy,
    Check,
    Trash2,
    ScrollText,
    Bug,
    ArrowDownToLine,
  } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { fmtBytes, fmtDate } from '../lib/format';
  import { store } from '../lib/store.svelte';
  import type { PackLogInfo } from '../lib/types';

  let logs = $state<PackLogInfo[]>([]);
  let logsDir = $state('');
  let selectedLogId = $state('');
  let activeLog = $state<PackLogInfo | null>(null);
  let content = $state('');
  let truncated = $state(false);
  let loading = $state(false);
  let search = $state('');
  let onlyErrors = $state(false);
  let autoRefresh = $state(false);
  let copied = $state(false);
  let logEl = $state<HTMLDivElement | null>(null);

  const packId = $derived(store.selectedPackId);

  const filteredLines = $derived.by(() => {
    if (!content) return [];
    const raw = content.replace(/\r\n/g, '\n').split('\n');
    const q = search.trim().toLowerCase();
    return raw.filter((line) => {
      if (onlyErrors) {
        const l = line.toLowerCase();
        if (
          !l.includes('error') &&
          !l.includes('warn') &&
          !l.includes('fatal') &&
          !l.includes('exception') &&
          !l.includes('crash') &&
          !l.includes('failed') &&
          !l.startsWith('===')
        ) {
          return false;
        }
      }
      if (q && !line.toLowerCase().includes(q)) return false;
      return true;
    });
  });

  function lineClass(line: string): string {
    const l = line.toLowerCase();
    if (line.startsWith('===')) return 'text-[var(--t-accent)] font-semibold';
    if (l.includes('error') || l.includes('fatal') || l.includes('exception') || l.includes('crash')) {
      return 'text-red-400';
    }
    if (l.includes('warning') || l.includes('warn')) {
      return 'text-amber-300';
    }
    return 'text-[var(--t-text)]/90';
  }

  async function refreshLogs(preserveSelection = true) {
    if (!packId) return;
    loading = true;
    try {
      const listRes = await api.listPackLogs(packId);
      logs = listRes.logs || [];
      logsDir = listRes.logs_dir || '';
      if (logs.length === 0) {
        selectedLogId = '';
        activeLog = null;
        content = '';
        truncated = false;
        return;
      }
      if (!preserveSelection || !selectedLogId || !logs.some((l) => l.id === selectedLogId)) {
        selectedLogId = logs[0].id;
      }
      await loadLogContent(selectedLogId);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    } finally {
      loading = false;
    }
  }

  async function loadLogContent(logId: string) {
    if (!packId || !logId) return;
    try {
      const res = await api.readPackLog(packId, logId);
      activeLog = res.log;
      content = res.content || '';
      truncated = !!res.truncated;
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  function scrollToBottom() {
    if (logEl) logEl.scrollTop = logEl.scrollHeight;
  }

  async function copyLog() {
    try {
      await navigator.clipboard.writeText(filteredLines.join('\n'));
      copied = true;
      setTimeout(() => (copied = false), 1800);
    } catch {
      store.notify('Clipboard copy failed.', 'warn');
    }
  }

  async function clearPackLogs() {
    if (!packId) return;
    if (!confirm('Delete all captured per-pack launch logs for this instance?')) return;
    try {
      const res = await api.clearPackLogs(packId);
      store.notify(`Deleted ${res.removed} pack log file(s).`, 'success');
      await refreshLogs(false);
    } catch (e) {
      store.notify((e as Error).message, 'error');
    }
  }

  $effect(() => {
    void packId;
    selectedLogId = '';
    void refreshLogs(false);
  });

  $effect(() => {
    if (!autoRefresh || !packId) return;
    const t = setInterval(() => {
      void refreshLogs(true);
    }, 2500);
    return () => clearInterval(t);
  });
</script>

<div class="flex h-full flex-col overflow-hidden bg-[var(--t-bg)]">
  <!-- Toolbar -->
  <div
    class="flex flex-wrap items-center gap-1.5 border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3 py-1.5"
  >
    <ScrollText class="h-3.5 w-3.5 shrink-0 text-[var(--t-accent)]" />

    <select
      value={selectedLogId}
      onchange={(e) => {
        selectedLogId = (e.currentTarget as HTMLSelectElement).value;
        void loadLogContent(selectedLogId);
      }}
      class="h-7 max-w-[240px] rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 font-mono text-[11px] text-[var(--t-text)] focus:border-[var(--t-accent)] focus:outline-none"
      title="Select log file"
    >
      {#if logs.length === 0}
        <option value="">No logs yet</option>
      {:else}
        {#each logs as l (l.id)}
          <option value={l.id}>
            {l.source === 'pack' ? '[pack] ' : l.source === 'instance' ? '[iso] ' : '[global] '}{l.name} ({fmtBytes(l.size)})
          </option>
        {/each}
      {/if}
    </select>

    <div class="relative min-w-[150px] flex-1 max-w-xs">
      <Search class="pointer-events-none absolute left-2 top-2 h-3 w-3 text-[var(--t-muted)]" />
      <input
        type="search"
        bind:value={search}
        placeholder="Filter log lines..."
        class="h-7 w-full rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] pl-6.5 pr-2 font-mono text-[11px] text-[var(--t-text)] placeholder:text-[var(--t-muted)]/60 focus:border-[var(--t-accent)] focus:outline-none"
      />
    </div>

    <label
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-[11px] text-[var(--t-text)] cursor-pointer select-none"
    >
      <input type="checkbox" bind:checked={onlyErrors} class="h-3 w-3 accent-[var(--t-accent)]" />
      Errors/Warns
    </label>

    <label
      class="inline-flex h-7 items-center gap-1.5 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] px-2 text-[11px] text-[var(--t-text)] cursor-pointer select-none"
      title="Poll log every 2.5s while Factorio is running"
    >
      <input type="checkbox" bind:checked={autoRefresh} class="h-3 w-3 accent-[var(--t-accent)]" />
      Follow
    </label>

    <div class="ml-auto flex items-center gap-1">
      <button
        onclick={() => refreshLogs(true)}
        disabled={loading}
        class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
        title="Refresh log"
      >
        <RefreshCw class="h-3 w-3 {loading ? 'animate-spin' : ''}" />
      </button>

      <button
        onclick={scrollToBottom}
        class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
        title="Scroll to bottom"
      >
        <ArrowDownToLine class="h-3 w-3" />
      </button>

      <button
        onclick={copyLog}
        class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
        title="Copy filtered log"
      >
        {#if copied}
          <Check class="h-3 w-3 text-[var(--t-accent)]" />
        {:else}
          <Copy class="h-3 w-3" />
        {/if}
        Copy
      </button>

      <button
        onclick={() => (store.packTab = 'health')}
        class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-[var(--t-border)] bg-[var(--t-elevated)] px-2 text-[11px] text-[var(--t-text)] hover:bg-[var(--t-hover)] cursor-pointer"
        title="Open Crash Log Analyzer"
      >
        <Bug class="h-3 w-3 text-red-400" />
        Diagnose
      </button>

      <button
        onclick={clearPackLogs}
        class="inline-flex h-7 items-center gap-1 rounded-[3px] border border-red-500/25 bg-red-500/10 px-2 text-[11px] text-red-300 hover:bg-red-500/20 cursor-pointer"
        title="Clear captured per-pack launch logs"
      >
        <Trash2 class="h-3 w-3" />
      </button>
    </div>
  </div>

  <!-- Sub-strip with path & line count -->
  <div
    class="flex h-6 shrink-0 items-center justify-between gap-3 border-b border-[var(--t-divider)] bg-[var(--t-bg)] px-3 font-mono text-[10px] text-[var(--t-muted)]"
  >
    <span class="truncate" title={activeLog?.path || logsDir}>
      {activeLog ? activeLog.path : `Logs folder: ${logsDir || '—'}`}
    </span>
    <span class="shrink-0 tabular-nums">
      {filteredLines.length.toLocaleString()} lines{#if activeLog} · {fmtBytes(activeLog.size)} · {fmtDate(activeLog.mod_time)}{/if}{#if truncated} · tail 512 KiB{/if}
    </span>
  </div>

  <!-- Log Output Viewport -->
  <div
    bind:this={logEl}
    class="flex-1 overflow-auto bg-[var(--t-well)] p-3 font-mono text-[11px] leading-[1.45]"
  >
    {#if logs.length === 0}
      <div class="py-10 text-center text-xs text-[var(--t-muted)]">
        No logs captured for this pack yet. Launch this pack via FMM to record a separate per-pack log automatically.
      </div>
    {:else if filteredLines.length === 0}
      <div class="py-8 text-center text-xs text-[var(--t-muted)]">No log lines match your filter.</div>
    {:else}
      <div class="whitespace-pre-wrap break-words">
        {#each filteredLines as line, idx (idx)}
          <div class={lineClass(line)}>{line || ' '}</div>
        {/each}
      </div>
    {/if}
  </div>
</div>
