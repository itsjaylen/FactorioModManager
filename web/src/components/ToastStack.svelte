<script lang="ts">
  import { X } from '@lucide/svelte';
  import { store } from '../lib/store.svelte';

  function toastStyle(level: string): string {
    switch (level) {
      case 'success':
        return 'border-emerald-500/35 bg-[#111c18] text-emerald-100';
      case 'error':
        return 'border-red-500/35 bg-[#1e1215] text-red-100';
      case 'warn':
        return 'border-amber-500/35 bg-[#1f1a10] text-amber-100';
      default:
        return 'border-[var(--t-border)] bg-[var(--t-elevated)] text-zinc-100';
    }
  }
</script>

<div class="pointer-events-none fixed right-3 bottom-3 z-50 flex max-w-sm flex-col gap-1.5">
  {#each store.toasts as t (t.id)}
    <div
      class="pointer-events-auto flex items-start justify-between gap-2.5 rounded-md border px-3 py-2 text-xs shadow-xl {toastStyle(t.level)}"
    >
      <span class="leading-snug">{t.message}</span>
      <button
        onclick={() => store.dismissToast(t.id)}
        class="shrink-0 opacity-60 hover:opacity-100 cursor-pointer"
      >
        <X class="h-3.5 w-3.5" />
      </button>
    </div>
  {/each}
</div>
