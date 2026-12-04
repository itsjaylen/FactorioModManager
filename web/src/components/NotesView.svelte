<script lang="ts">
  import { Save, Eye, Pencil, Columns2, FileText } from '@lucide/svelte';
  import { api } from '../lib/api';
  import { renderMarkdown } from '../lib/markdown';
  import { store } from '../lib/store.svelte';

  let mode = $state<'edit' | 'split' | 'preview'>('edit');
  let draft = $state('');
  let saving = $state(false);
  let lastPackId = $state<string | null>(null);

  const mf = $derived(store.pack?.manifest);
  const savedNotes = $derived(mf?.notes ?? '');
  const dirty = $derived(draft !== savedNotes);
  const rendered = $derived(renderMarkdown(draft));

  $effect(() => {
    const id = mf?.id ?? null;
    if (id !== lastPackId) {
      lastPackId = id;
      draft = mf?.notes ?? '';
    }
  });

  async function saveNotes() {
    if (!mf || saving) return;
    saving = true;
    try {
      await api.updatePackMeta(mf.id, { notes: draft });
      store.notify('Saved pack notes.', 'success');
      await store.refreshPack();
    } catch (e) {
      store.notify((e as Error).message, 'error');
    } finally {
      saving = false;
    }
  }

  function handleKeyDown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
      e.preventDefault();
      if (dirty) void saveNotes();
    }
  }
</script>

<div class="flex h-full flex-col overflow-hidden bg-[var(--t-bg)]">
  <!-- Toolbar -->
  <div
    class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--t-border)] bg-[var(--t-surface)] px-3 py-1.5"
  >
    <div class="flex items-center gap-2">
      <FileText class="h-3.5 w-3.5 text-[var(--t-accent)]" />
      <span class="text-xs font-semibold text-[var(--t-text)]">Instance Notes</span>
      {#if dirty}
        <span class="rounded-[2px] bg-amber-500/20 px-1.5 py-0.5 font-mono text-[10px] text-amber-300">
          unsaved
        </span>
      {:else}
        <span class="font-mono text-[10px] text-[var(--t-muted)]">saved in pack.json</span>
      {/if}
    </div>

    <div class="flex items-center gap-1.5">
      <div class="inline-flex items-center rounded-[3px] border border-[var(--t-border)] bg-[var(--t-well)] p-0.5">
        <button
          onclick={() => (mode = 'edit')}
          class="inline-flex h-6 items-center gap-1 rounded-[2px] px-2 text-[11px] cursor-pointer {mode === 'edit'
            ? 'bg-[var(--t-hover)] text-[var(--t-text)] font-medium'
            : 'text-[var(--t-muted)] hover:text-[var(--t-text)]'}"
        >
          <Pencil class="h-3 w-3" />
          Edit
        </button>
        <button
          onclick={() => (mode = 'split')}
          class="inline-flex h-6 items-center gap-1 rounded-[2px] px-2 text-[11px] cursor-pointer {mode === 'split'
            ? 'bg-[var(--t-hover)] text-[var(--t-text)] font-medium'
            : 'text-[var(--t-muted)] hover:text-[var(--t-text)]'}"
        >
          <Columns2 class="h-3 w-3" />
          Split
        </button>
        <button
          onclick={() => (mode = 'preview')}
          class="inline-flex h-6 items-center gap-1 rounded-[2px] px-2 text-[11px] cursor-pointer {mode === 'preview'
            ? 'bg-[var(--t-hover)] text-[var(--t-text)] font-medium'
            : 'text-[var(--t-muted)] hover:text-[var(--t-text)]'}"
        >
          <Eye class="h-3 w-3" />
          Preview
        </button>
      </div>

      <button
        onclick={saveNotes}
        disabled={!dirty || saving}
        class="inline-flex h-7 items-center gap-1 rounded-[3px] bg-[var(--t-accent)] px-2.5 text-xs font-semibold text-[var(--t-accent-text)] hover:brightness-110 disabled:opacity-40 disabled:cursor-not-allowed cursor-pointer"
        title="Save Notes (Ctrl+S)"
      >
        <Save class="h-3 w-3" />
        {saving ? 'Saving...' : 'Save'}
      </button>
    </div>
  </div>

  <!-- Body -->
  <div class="flex min-h-0 flex-1 overflow-hidden">
    {#if mode === 'edit' || mode === 'split'}
      <textarea
        bind:value={draft}
        onkeydown={handleKeyDown}
        placeholder="Write notes for this modpack (Markdown supported — server IP, mod configs, load order notes, TODOs...)"
        class="h-full min-w-0 flex-1 resize-none bg-[var(--t-well)] p-3 font-mono text-xs leading-relaxed text-[var(--t-text)] placeholder:text-[var(--t-muted)]/60 focus:outline-none {mode === 'split'
          ? 'border-r border-[var(--t-border)]'
          : ''}"
      ></textarea>
    {/if}

    {#if mode === 'preview' || mode === 'split'}
      <div class="h-full min-w-0 flex-1 overflow-y-auto bg-[var(--t-bg)] p-4">
        {#if draft.trim()}
          <div class="md-body">
            {@html rendered}
          </div>
        {:else}
          <p class="text-xs text-[var(--t-muted)]">No notes yet. Switch to Edit to add notes for this instance.</p>
        {/if}
      </div>
    {/if}
  </div>
</div>
