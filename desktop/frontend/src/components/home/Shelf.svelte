<script lang="ts">
  // A horizontal shelf (from Antra-GO): snap scrolling, arrow buttons that appear when there is more, ←/→ moves focus between cards.
  import type { Snippet } from 'svelte';
  import Icon from '../ui/Icon.svelte';
  import { t } from '../../lib/i18n';

  let { title, action, children }: { title: string; action?: Snippet; children: Snippet } = $props();
  let row: HTMLDivElement;
  let start = $state(true), end = $state(false);
  function edges() { if (!row) return; start = row.scrollLeft < 8; end = row.scrollLeft + row.clientWidth > row.scrollWidth - 8; }
  const page = (d: number) => row.scrollBy({ left: d * row.clientWidth * 0.85, behavior: matchMedia('(prefers-reduced-motion: reduce)').matches || document.documentElement.dataset.motion === 'still' ? 'auto' : 'smooth' });
  function key(e: KeyboardEvent) {
    if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return;
    const cards = [...row.querySelectorAll<HTMLElement>('.open')];
    const i = cards.indexOf(document.activeElement as HTMLElement);
    const n = cards[i + (e.key === 'ArrowRight' ? 1 : -1)];
    if (n) { n.focus(); n.scrollIntoView({ block: 'nearest', inline: 'nearest' }); e.preventDefault(); }
  }
  $effect(() => {
    if (typeof ResizeObserver !== 'function') { edges(); return; }
    const ro = new ResizeObserver(edges);
    ro.observe(row);
    return () => ro.disconnect();
  });
</script>

<section class="shelf">
  <header>
    <h2 class="t-22">{title}</h2>
    <div class="right">
      {#if action}{@render action()}{/if}
      <button class="icon-btn" aria-label={t('discover.scroll_back', { title })} disabled={start} onclick={() => page(-1)}><Icon name="chevron-left" size={18} /></button>
      <button class="icon-btn" aria-label={t('discover.scroll_on', { title })} disabled={end} onclick={() => page(1)}><Icon name="chevron-right" size={18} /></button>
    </div>
  </header>
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions (arrow keys move focus between the cards inside) -->
  <div class="row" bind:this={row} onscroll={edges} onkeydown={key} role="group" aria-label={title}>
    {@render children()}
  </div>
</section>

<style>
  .shelf { margin-top: 48px; }
  header { display: flex; align-items: center; justify-content: space-between; margin-bottom: 16px; }
  .right { display: flex; align-items: center; gap: 2px; }
  .icon-btn:disabled { opacity: .3; cursor: default; }
  .row { display: flex; gap: 20px; overflow-x: auto; scroll-snap-type: x mandatory; scrollbar-width: none; margin: -8px calc(var(--gutter) * -1) 0; padding: 8px var(--gutter) 4px; scroll-padding: 0 var(--gutter); }
  .row::-webkit-scrollbar { display: none; }
</style>
