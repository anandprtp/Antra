<script lang="ts">
  // Modal dialog on the native <dialog> (showModal): the rest of the page is inert (the focus trap), Esc closes,
  // focus starts on the first control (or `initial`) and returns to whatever opened it. `actions` is the button row.
  // Usage: <Dialog bind:open title="Remove MacBook-Air?" onclose={…}>{text}{#snippet actions()}…{/snippet}</Dialog>
  import type { Snippet } from 'svelte';

  let { open = $bindable(false), title, onclose, children, actions, wide = false }:
    { open?: boolean; title: string; onclose?: () => void; children?: Snippet; actions?: Snippet; wide?: boolean } = $props();
  const uid = $props.id();
  let el = $state<HTMLDialogElement>();
  let back: Element | null = null;
  // a press that starts inside (selecting text in a field) and ends on the backdrop is still a click on the <dialog>:
  // close only when the press also started on the backdrop (Discord report: the post-command text closed the gate)
  let fromBackdrop = false;

  $effect(() => {
    if (!el) return;
    if (open && !el.open) {
      back = document.activeElement;
      el.showModal();
      (el.querySelector<HTMLElement>('[data-initial]') ?? el.querySelector<HTMLElement>('button, input, [tabindex]:not([tabindex="-1"])'))?.focus();
    } else if (!open && el.open) el.close();
  });
  function closed() {
    open = false;
    onclose?.();
    if (back instanceof HTMLElement && back.isConnected) back.focus();
    back = null;
  }
</script>

<dialog bind:this={el} class="dlg" class:wide aria-labelledby="{uid}-t" onclose={closed}
  onpointerdown={(e) => (fromBackdrop = e.target === el)}
  onclick={(e) => { if (fromBackdrop && e.target === el) el?.close(); fromBackdrop = false; }}>
  <div class="box">
    <h2 id="{uid}-t" class="t-16">{title}</h2>
    {#if children}<div class="body t-14 ink-2">{@render children()}</div>{/if}
    {#if actions}<div class="acts">{@render actions()}</div>{/if}
  </div>
</dialog>

<style>
  .dlg { padding: 0; border: 0; border-radius: 20px; background: var(--surface); color: var(--ink); width: min(420px, calc(100vw - 32px)); }
  .dlg.wide { width: min(640px, calc(100vw - 32px)); }
  .dlg::backdrop { background: var(--scrim); }
  .dlg[open] { animation: rise var(--t-2, 200ms) var(--ease-out, ease); }
  .box { padding: 24px; display: flex; flex-direction: column; gap: 10px; }
  h2 { font-weight: 600; }
  .acts { display: flex; justify-content: flex-end; gap: 8px; margin-top: 14px; }
  @keyframes rise { from { opacity: 0; transform: translateY(8px) scale(.98); } }
  :global(:root[data-motion='still']) .dlg[open] { animation-name: fade; }
  @keyframes fade { from { opacity: 0; } }
</style>
