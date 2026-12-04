<script lang="ts">
  import { X } from '@lucide/svelte';
  import { store } from '../lib/store.svelte';

  function toastStyle(level: string): string {
    switch (level) {
      case 'success':
        return 'border-emerald-500/40 bg-[#14201c] text-emerald-100';
      case 'error':
        return 'border-red-500/40 bg-[#221417] text-red-100';
      case 'warn':
        return 'border-amber-500/40 bg-[#231d12] text-amber-100';
      default:
        return 'border-zinc-700 bg-[#1a1e28] text-zinc-100';
    }
  }
</script>

<div class="pointer-events-none fixed right-4 bottom-4 z-50 flex max-w-md flex-col gap-2">
  {#each store.toasts as t (t.id)}
    <div
      class="pointer-events-auto flex items-start justify-between gap-3 rounded-xl border px-3.5 py-2.5 text-xs shadow-2xl {toastStyle(t.level)}"
    >
      <span class="leading-relaxed">{t.message}</span>
      <button
        onclick={() => store.dismissToast(t.id)}
        class="shrink-0 opacity-60 hover:opacity-100 cursor-pointer"
      >
        <X class="h-3.5 w-3.5" />
      </button>
    </div>
  {/each}
</div>
