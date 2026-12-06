<script lang="ts">
  // The cover develops from grayscale into colour as the job's tracks arrive.
  // Two stacked copies; the colour one is revealed with clip-path (never an animated filter) and a 1px line of the
  // release's light rides the edge. A Tween eases each poll's jump so a jumpy stream reads as one continuous develop.
  import { Tween } from 'svelte/motion';
  import { cubicOut } from 'svelte/easing';
  import { tier } from '../../lib/motion';

  let { src = '', progress = 0, size = 160, label, settle = false }:
    { src?: string; progress?: number; size?: number; label: string; settle?: boolean } = $props();

  const p = new Tween(0, { duration: 700, easing: cubicOut });
  $effect(() => { p.set(progress, { duration: $tier === 'still' ? 0 : 700 }); });
  let loaded = $state(false);
  const pct = $derived(Math.round(progress * 100));
</script>

<div class="dev" class:loaded class:settle class:still={$tier === 'still'} style:--s="{size}px" style:--p={p.current}
  role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} aria-valuetext="{pct}% saved">
  {#if src}
    <!-- no decoding="async": a re-rastered layer (the settle at the end) could paint the cover blank until a re-decode -->
    <img class="gray" {src} alt="" draggable="false" onload={() => (loaded = true)} />
    <img class="color" {src} alt="" draggable="false" />
  {/if}
  <span class="edge" aria-hidden="true"></span>
  <span class="flash" aria-hidden="true"></span>
</div>

<style>
  .dev {
    position: relative; flex: none; width: var(--s); aspect-ratio: 1; border-radius: var(--r-cover-m); overflow: hidden;
    background: var(--light-dim); contain: layout paint;
  }
  img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; opacity: 0; transition: opacity var(--t-3, 320ms) var(--ease-out, ease); }
  .loaded img { opacity: 1; }
  /* a static filter on the undeveloped copy: it never animates */
  .gray { filter: grayscale(1) contrast(.92) brightness(.78); }
  .color { clip-path: inset(0 calc((1 - var(--p)) * 100%) 0 0); }
  .edge {
    position: absolute; top: 0; bottom: 0; left: 0; width: 1px; background: var(--light);
    box-shadow: 0 0 10px 1px var(--light); /* taste-skill-ignore: the sweep is a line of light, its glow is the light itself */
    transform: translateX(calc(var(--p) * var(--s) - 1px));
    opacity: calc(min(1, var(--p) * 40) * min(1, (1 - var(--p)) * 40));
  }
  .still .edge { display: none; }
  .flash { position: absolute; inset: 0; background: var(--light); opacity: 0; pointer-events: none; }

  /* one-off settle when the job finishes: 1.03 -> 1 and an 8% light flash, 480 ms */
  .settle { animation: settle var(--t-4, 480ms) var(--ease-out, ease) both; }
  .settle .flash { animation: flash var(--t-4, 480ms) var(--ease-out, ease) both; }
  .still.settle { animation: none; }
  @keyframes settle { from { transform: scale(1.03); } to { transform: none; } }
  @keyframes flash { from { opacity: .08; } to { opacity: 0; } }
</style>
