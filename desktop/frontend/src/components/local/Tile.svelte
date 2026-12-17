<script lang="ts">
  // One release on the Downloaded Music grid (from Antra-GO's library Tile): the cover is the button, play appears on hover.
  import Icon from '../ui/Icon.svelte';
  import Cover from '../cover/Cover.svelte';
  import { artURL, type Release } from '../../lib/local';
  import { t } from '../../lib/i18n';

  let { r, playing = false, onopen, onplay }: { r: Release; playing?: boolean; onopen: () => void; onplay: () => void } = $props();
  const sub = $derived([r.artist, r.year].filter(Boolean).join(' · '));
</script>

<article class="tile" class:playing>
  <button class="open" onclick={onopen} aria-label={t('local.open_label', { title: r.title || t('local.untitled'), artist: r.artist })}>
    <span class="art">
      <Cover src={artURL(r.art_id)} radius="var(--r-cover-s)" form="tilt" />
      {#if !r.art_id}<span class="glyph" aria-hidden="true"><Icon name={r.kind === 'playlist' ? 'lyrics' : 'disc'} size={28} /></span>{/if}
    </span>
    <span class="t t-14" title={r.title}>{r.title || t('local.untitled')}</span>
    <span class="s t-12">{sub || ' '}</span>
    <span class="q t-12 num">{t('local.tracks', { count: r.tracks })}</span>
  </button>
  <span class="ov"><button class="play" aria-label={t('local.play_label', { title: r.title || t('local.untitled') })} onclick={onplay}><Icon name="play" size={18} strokeWidth={0} class="solid" /></button></span>
</article>

<style>
  .tile { position: relative; min-width: 0; content-visibility: auto; contain-intrinsic-size: auto 260px; }
  .open { display: flex; flex-direction: column; width: 100%; text-align: left; border-radius: var(--r-cover-s); }
  .open:focus-visible { outline: 2px solid var(--light); outline-offset: 4px; }
  .art { position: relative; display: block; margin-bottom: 10px; }
  .art :global(.cover) { width: 100%; }
  .glyph { position: absolute; inset: 0; display: grid; place-items: center; color: var(--ink-3); pointer-events: none; }
  .t { font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; color: var(--ink); }
  .playing .t { color: var(--light); }
  .s { color: var(--ink-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .q { color: var(--ink-3); margin-top: 2px; }
  /* a square over the cover (the cover is the tile's full width), so the play button sits on its corner at any size */
  .ov { position: absolute; left: 0; right: 0; top: 0; aspect-ratio: 1; display: flex; align-items: flex-end; justify-content: flex-end; padding: 10px; pointer-events: none; }
  .play {
    pointer-events: auto; width: 42px; height: 42px; border-radius: 50%; display: grid; place-items: center;
    background: var(--invert-bg); color: var(--invert-ink); opacity: 0; transform: translateY(6px);
    transition: opacity var(--t-1, 120ms), transform var(--t-2, 200ms) var(--ease-out, ease);
  }
  .play :global(.solid) { fill: currentColor; }
  .tile:hover .play, .play:focus-visible { opacity: 1; transform: none; }
  .play:focus-visible { outline: 2px solid var(--light); outline-offset: 2px; }
  .play:active { transform: scale(.94); }
  @media (hover: none) { .play { opacity: 1; transform: none; } }
  :global(:root[data-motion='still']) .play { transition: none; }
</style>
