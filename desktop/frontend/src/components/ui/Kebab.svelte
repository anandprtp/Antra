<script lang="ts" module>
  export interface MenuItem { label: string; run?: () => void; sub?: () => MenuItem[]; disabled?: boolean }
</script>

<script lang="ts">
  // One floating menu (a row's kebab, from Antra-GO's release menu): ↑/↓/Home/End move, Enter/Space choose, → or Enter opens a sub-list, ← goes back,
  // Esc or a click outside closes, Tab stays inside. Focus returns to the button that opened it.
  import { onMount, tick } from 'svelte';
  import Icon from '../ui/Icon.svelte';

  // align: 'end' (default) lines the menu's right edge up with a trailing ⋯ button; 'start' opens under a word, left-aligned
  let { items, anchor, label, onclose, align = 'end' }: { items: MenuItem[]; anchor: HTMLElement; label: string; onclose: () => void; align?: 'start' | 'end' } = $props();

  let el: HTMLDivElement;
  let stack = $state<MenuItem[][]>([]);
  const list = $derived(stack.length ? stack[stack.length - 1] : items);
  let x = $state(0), y = $state(0);

  function place() {
    const r = anchor.getBoundingClientRect(), w = el.offsetWidth, h = el.offsetHeight;
    x = Math.max(8, Math.min(align === 'start' ? r.left : r.right - w, innerWidth - w - 8));
    y = r.bottom + 4 + h > innerHeight - 8 ? Math.max(8, r.top - h - 4) : r.bottom + 4;
  }
  const buttons = () => [...el.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not([disabled])')];
  async function focusFirst() { await tick(); place(); buttons()[0]?.focus(); }

  // read the anchor first: once the parent drops the menu its props are gone
  function close(back = true) { const a = anchor; onclose(); if (back) a.focus(); }
  function choose(it: MenuItem) {
    if (it.disabled) return;
    if (it.sub) { stack = [...stack, it.sub()]; void focusFirst(); return; }
    close(); it.run?.();
  }
  function key(e: KeyboardEvent) {
    const b = buttons(), i = b.indexOf(document.activeElement as HTMLButtonElement);
    const to = (j: number) => { e.preventDefault(); b[(j + b.length) % b.length]?.focus(); };
    if (e.key === 'ArrowDown') to(i + 1);
    else if (e.key === 'ArrowUp') to(i - 1);
    else if (e.key === 'Home') to(0);
    else if (e.key === 'End') to(b.length - 1);
    else if (e.key === 'Tab') to(i + (e.shiftKey ? -1 : 1));
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); }
    else if (e.key === 'ArrowLeft' && stack.length) { e.preventDefault(); stack = stack.slice(0, -1); void focusFirst(); }
    else if (e.key === 'ArrowRight') { const it = list[b[i] ? Number(b[i].dataset.i) : -1]; if (it?.sub) { e.preventDefault(); choose(it); } }
  }
  onMount(() => {
    void focusFirst();
    const out = (e: PointerEvent) => { if (!el.contains(e.target as Node) && !anchor.contains(e.target as Node)) close(false); };
    const away = () => close(false);
    addEventListener('pointerdown', out, true);
    addEventListener('resize', away);
    const sc = anchor.closest('.scroll');
    sc?.addEventListener('scroll', away, { passive: true });
    return () => { removeEventListener('pointerdown', out, true); removeEventListener('resize', away); sc?.removeEventListener('scroll', away); };
  });
</script>

<div class="menu" role="menu" aria-label={label} tabindex="-1" bind:this={el} style:left="{x}px" style:top="{y}px" style:transform-origin={align === 'start' ? 'top left' : undefined} onkeydown={key}>
  {#if stack.length}
    <button class="it back t-14" role="menuitem" data-i="-1" onclick={() => { stack = stack.slice(0, -1); void focusFirst(); }}>
      <Icon name="chevron-left" size={16} />Back
    </button>
  {/if}
  {#each list as it, i}
    <button class="it t-14" role="menuitem" data-i={i} disabled={it.disabled} aria-haspopup={it.sub ? 'menu' : undefined} onclick={() => choose(it)}>
      <span class="l">{it.label}</span>
      {#if it.sub}<Icon name="chevron-right" size={16} />{/if}
    </button>
  {/each}
</div>

<style>
  /* It floats over the page, so it may cast a shadow (the one surface that does, with the omnibox). */
  .menu {
    position: fixed; z-index: 60; min-width: 208px; max-width: 300px; max-height: min(420px, 70vh); overflow-y: auto; padding: 6px;
    border-radius: 12px; background: var(--raised); box-shadow: 0 12px 32px rgb(0 0 0 / .5);
    animation: pop var(--t-2, 200ms) var(--ease-out, ease) both; transform-origin: top right;
  }
  :global(:root[data-theme='light']) .menu { background: var(--ground); box-shadow: 0 12px 32px rgb(0 0 0 / .16); }
  @keyframes pop { from { opacity: 0; transform: scale(.96); } }
  .it { width: 100%; display: flex; align-items: center; gap: 8px; height: 36px; padding: 0 10px; border-radius: 8px; text-align: left; color: var(--ink); }
  .it:hover:not(:disabled), .it:focus-visible { background: var(--hover); outline: none; }
  :global(:root:not([data-theme='light'])) .it:hover:not(:disabled), :global(:root:not([data-theme='light'])) .it:focus-visible { background: #383838; }
  :global(:root[data-palette]) .it:hover:not(:disabled), :global(:root[data-palette]) .it:focus-visible { background: color-mix(in oklab, var(--raised), var(--ink) 10%); }
  .it:disabled { color: var(--ink-3); cursor: default; }
  .l { flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .back { color: var(--ink-2); }
</style>
