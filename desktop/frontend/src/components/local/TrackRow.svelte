<script lang="ts">
  // One file of an open release (from Antra-GO's library TrackRow, without verdicts, stars or upgrades): number (play on
  // hover), title, the artist when it is not the release's, a lyrics mark, length and Show in folder.
  import Icon from '../ui/Icon.svelte';
  import { clock, type LocalTrack } from '../../lib/local';
  import { t } from '../../lib/i18n';

  let { tr, n, albumArtist, playing = false, onplay, onfolder, onanalyze }:
    { tr: LocalTrack; n: number; albumArtist: string; playing?: boolean; onplay: () => void; onfolder: () => void; onanalyze?: () => void } = $props();
</script>

<div class="row" class:playing>
  <button class="main" onclick={onplay} aria-label={t('local.play_label', { title: tr.title })} aria-current={playing ? 'true' : undefined}>
    <span class="n num t-14" aria-hidden="true"><span class="i">{n}</span><Icon name={playing ? 'waveform' : 'play'} size={14} strokeWidth={playing ? 1.7 : 0} class="p {playing ? '' : 'solid'}" /></span>
    <span class="txt">
      <span class="tt t-14">{tr.title}</span>
      {#if tr.artist && tr.artist !== albumArtist}<span class="sub t-12">{tr.artist}</span>{/if}
    </span>
  </button>
  <span class="ly t-12">{#if tr.has_lyrics}<Icon name="lyrics" size={14} label={tr.has_synced ? t('local.has_synced') : t('local.has_lyrics')} />{/if}</span>
  <!-- Go leaves duration_s at 0 (a list does not decode): an unknown length shows nothing, not 0:00 -->
  <time class="d t-12 num">{tr.duration_s > 0 ? clock(tr.duration_s) : ''}</time>
  <span class="acts">
    {#if onanalyze}<button class="icon-btn f" onclick={onanalyze} aria-label={t('local.analyze_label', { title: tr.title })} title={t('local.analyze')}><Icon name="waveform" size={16} /></button>{/if}
    <button class="icon-btn f" onclick={onfolder} aria-label={t('local.folder_label', { title: tr.title })} title={t('local.show_folder')}><Icon name="folder" size={16} /></button>
  </span>
</div>

<style>
  .row { display: grid; grid-template-columns: minmax(0, 1fr) 24px 52px auto; align-items: center; gap: 8px; height: var(--row-h); border-radius: 10px; }
  .row:hover, .row:focus-within { background: var(--surface); }
  .main { display: grid; grid-template-columns: 44px minmax(0, 1fr); align-items: center; height: 100%; text-align: left; min-width: 0; border-radius: 10px; }
  .main:focus-visible { outline: 2px solid var(--light); outline-offset: -2px; }
  .n { position: relative; display: grid; place-items: center; color: var(--ink-3); }
  .n :global(.p) { position: absolute; opacity: 0; color: var(--ink); transition: opacity var(--t-1, 120ms); }
  .n :global(.solid) { fill: currentColor; }
  .i { transition: opacity var(--t-1, 120ms); }
  .row:hover .i, .main:focus-visible .i, .playing .i { opacity: 0; }
  .row:hover .n :global(.p), .main:focus-visible .n :global(.p), .playing .n :global(.p) { opacity: 1; }
  .playing .n :global(.p) { color: var(--light); }
  .txt { display: flex; flex-direction: column; min-width: 0; }
  .tt { font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .sub { color: var(--ink-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .playing .tt { color: var(--light); }
  .ly { color: var(--ink-3); display: grid; place-items: center; }
  .d { color: var(--ink-3); text-align: right; }
  .acts { display: flex; gap: 2px; }
  .f { opacity: 0; width: 32px; height: 32px; }
  .row:hover .f, .f:focus-visible { opacity: 1; }
  @media (hover: none) { .f { opacity: 1; } }
</style>
