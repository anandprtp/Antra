<script lang="ts">
  // A release, playlist or artist on a shelf or grid (from Antra-GO's home Card, without play and the menu): the cover is
  // the card (no frame, no box). The whole card is one button; it lifts a little on hover.
  import Cover from '../cover/Cover.svelte';
  import Icon from '../ui/Icon.svelte';
  import { peekLight } from '../../lib/light';

  // size: 'm' 176 / 'l' 208 / 'r' 148 (round artist) px, an exact width, or 0 = the parent sets it
  // onplay (optional): a short-preview button over the cover's corner, a sibling of the card button (never nested in it)
  let { title, sub = '', art = '', size = 'm', round = false, label = '', onopen, onplay, playing = false, noPreview = false, playLabel = '' }:
    { title: string; sub?: string; art?: string; size?: number | 'm' | 'l' | 'r'; round?: boolean; label?: string; onopen: () => void;
      onplay?: () => void; playing?: boolean; noPreview?: boolean; playLabel?: string } = $props();
  const glow = $derived(peekLight(art)?.dominant || '#000');
  const w = $derived(size === 0 ? '100%' : typeof size === 'number' ? `${size}px` : `var(--card-${size})`);
  const src = $derived(art.startsWith('https://') ? art : '');
</script>

<article class="card" class:round style:--w={w} style:--glow={glow}>
  <button class="open" onclick={onopen} aria-label={label || (sub ? `${title}, ${sub}` : title)}>
    <Cover {src} radius={round ? '50%' : 'var(--r-cover-s)'} form="tilt" class="art" />
    <bdi class="t t-14" title={title}>{title}</bdi>
    {#if sub}<bdi class="s t-12" title={sub}>{sub}</bdi>{/if}
  </button>
  {#if onplay}
    <button class="pv" class:on={playing} onclick={onplay} disabled={noPreview} aria-label={playLabel} title={noPreview ? playLabel : undefined}>
      <Icon name={playing ? 'stop' : 'play'} size={16} />
    </button>
  {/if}
</article>

<style>
  .card { --card-m: 176px; --card-l: 208px; --card-r: 148px; position: relative; width: var(--w); flex: none; scroll-snap-align: start; min-width: 0; }
  .open { display: flex; flex-direction: column; gap: 4px; width: 100%; text-align: left; border-radius: var(--r-cover-s); }
  .open :global(.art) { width: 100%; margin-bottom: 8px; transition: translate var(--t-2, 200ms) var(--ease-out, ease), scale var(--t-1, 120ms) var(--ease-press, ease); }
  /* hover-only cover shadow in the cover's colour, faded by opacity (Antra-GO HANDOFF_ux §4.2) taste-skill-ignore */
  .card::before {
    content: ''; position: absolute; left: 6%; right: 6%; top: 12px; aspect-ratio: 1; border-radius: inherit; pointer-events: none; opacity: 0;
    box-shadow: 0 18px 36px -10px color-mix(in oklch, var(--glow) 70%, #000); /* taste-skill-ignore: hover-only */
    transition: opacity var(--t-2, 200ms) var(--ease-out, ease), translate var(--t-2, 200ms) var(--ease-out, ease);
  }
  .open:active :global(.art) { scale: .98; translate: 0 -2px; transition-duration: 60ms; }
  @media (hover: hover) and (pointer: fine) {
    .card:hover .open :global(.art) { translate: 0 -4px; }
    .card:hover::before { opacity: .55; translate: 0 -4px; }
  }
  :global(:root[data-motion='still']) .card .open :global(.art), :global(:root[data-motion='still']) .card::before { translate: none !important; scale: none !important; }
  @media (prefers-reduced-motion: reduce) { .card .open :global(.art), .card::before { translate: none !important; scale: none !important; transition: none; } }
  .t { font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; color: var(--ink); unicode-bidi: isolate; }
  .round .open { align-items: center; text-align: center; }
  .round .t { max-width: 100%; }
  .pv { position: absolute; top: 8px; right: 8px; width: 36px; height: 36px; display: grid; place-items: center; border-radius: 50%;
    background: var(--invert-bg); color: var(--invert-ink); box-shadow: 0 4px 12px rgb(0 0 0 / .25); opacity: 0; transition: opacity var(--t-1, 120ms); }
  .card:hover .pv, .pv:focus-visible, .pv.on { opacity: 1; }
  .pv:disabled { cursor: default; opacity: 0 !important; }
  @media (hover: none) { .pv { opacity: 1; } }
  .s { color: var(--ink-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; unicode-bidi: isolate; }
</style>
