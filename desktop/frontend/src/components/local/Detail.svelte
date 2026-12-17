<script lang="ts">
  // An open release (from Antra-GO's library Detail, without verdicts, likes and upgrades): its own light behind the header,
  // the title, Play / Shuffle / Show in folder, and every file playable from disk.
  import Icon from '../ui/Icon.svelte';
  import Cover from '../cover/Cover.svelte';
  import TrackRow from './TrackRow.svelte';
  import { lightFor, localLight } from '../../lib/light';
  import { artURL, multiDisc, totalSeconds, type LocalTrack, type Release } from '../../lib/local';
  import { t } from '../../lib/i18n';

  let { r, tracks, status, playingId = '', onplay, onshuffle, onfolder, onanalyze, onback, onretry }:
    { r: Release; tracks: LocalTrack[]; status: 'loading' | 'ok' | 'error'; playingId?: string; onplay: (i: number) => void; onshuffle: () => void;
      onfolder: (id: string) => void; onanalyze?: (audioId: string) => void; onback: () => void; onretry: () => void } = $props();

  let head = $state<HTMLElement>();
  $effect(() => {
    const el = head, src = artURL(r.art_id);
    if (!el || !src) return;
    void lightFor(src).then((l) => { if (l && head === el) localLight(el, l); });
  });
  const discs = $derived(multiDisc(tracks));
  const length = $derived.by(() => { const m = Math.round(totalSeconds(tracks) / 60); return m >= 60 ? t('local.hours', { h: Math.floor(m / 60), m: m % 60 }) : t('local.minutes', { m }); });
  const startsDisc = (tr: LocalTrack, i: number) => discs && (i === 0 || (tracks[i - 1].disc || 1) !== (tr.disc || 1));
  const kindLabel = $derived(r.kind === 'playlist' ? t('local.kind_playlist') : t('local.kind_album'));
</script>

<div class="detail">
  <header class="head" bind:this={head}>
    <button class="btn quiet back" onclick={onback}><Icon name="chevron-left" size={16} />{t('local.title')}</button>
    <div class="hgrid">
      <span class="hart">
        <Cover src={artURL(r.art_id)} radius="var(--r-cover-m)" form="tilt" eager />
        {#if !r.art_id}<span class="glyph" aria-hidden="true"><Icon name={r.kind === 'playlist' ? 'lyrics' : 'disc'} size={48} /></span>{/if}
      </span>
      <div class="hbody">
        <h1 class="t-display">{r.title || t('local.untitled')}</h1>
        <p class="t-16 ink-2">{[r.artist, r.year].filter(Boolean).join(' · ')}</p>
        <p class="t-14 ink-2 num meta">
          {kindLabel}{' · '}{#if status === 'ok'}{t('local.tracks', { count: tracks.length })}{#if totalSeconds(tracks) > 0}{' · '}{length}{/if}{:else}{t('local.tracks', { count: r.tracks })}{/if}
        </p>
        <div class="acts">
          <button class="btn primary" disabled={status !== 'ok' || !tracks.length} onclick={() => onplay(0)}><Icon name="play" size={16} strokeWidth={0} class="solid" />{t('local.play')}</button>
          <button class="btn" disabled={status !== 'ok' || tracks.length < 2} onclick={onshuffle}>{t('local.shuffle')}</button>
          <button class="btn quiet" onclick={() => onfolder(r.id)}><Icon name="folder" size={16} />{t('local.show_folder')}</button>
        </div>
      </div>
    </div>
  </header>

  <div class="list">
    {#if status === 'loading'}
      <div class="skel" aria-hidden="true">{#each Array(Math.min(Math.max(r.tracks, 3), 12)) as _, i (i)}<div class="sr"><span class="sn"></span><span class="st" style:width="{38 + ((i * 17) % 30)}%"></span><span class="sd"></span></div>{/each}</div>
      <p class="sr-only" role="status">{t('local.loading_tracks')}</p>
    {:else if status === 'error'}
      <div class="msg" role="alert">
        <p class="t-16">{t('local.tracks_error')}</p>
        <p class="t-14 ink-2">{t('local.tracks_error_hint')}</p>
        <button class="btn" onclick={onretry}><Icon name="retry" size={16} />{t('local.retry')}</button>
      </div>
    {:else if !tracks.length}
      <div class="msg"><p class="t-16 ink-2">{t('local.no_tracks')}</p></div>
    {:else}
      {#each tracks as tr, i (tr.id)}
        {#if startsDisc(tr, i)}<h2 class="disc t-14">{t('local.disc', { n: tr.disc || 1 })}</h2>{/if}
        <TrackRow {tr} n={r.kind === 'playlist' ? i + 1 : tr.track || i + 1} albumArtist={r.kind === 'playlist' ? '' : r.artist}
          playing={playingId === tr.id} onplay={() => onplay(i)} onfolder={() => onfolder(tr.id)} onanalyze={onanalyze ? () => onanalyze(tr.audio_id) : undefined} />
      {/each}
    {/if}
  </div>
</div>

<style>
  .head {
    margin: -16px calc(var(--gutter) * -1) 0; padding: 12px var(--gutter) 36px; background: var(--light-tint);
    transition: background-color var(--t-5, 900ms) var(--ease-out, ease);
  }
  :global(:root[data-motion='still']) .head { transition: none; }
  .back { margin-left: -10px; }
  .hgrid { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: clamp(24px, 4cqi, 48px); align-items: end; margin-top: 20px; }
  .hart { position: relative; display: block; width: clamp(180px, 24cqi, 280px); }
  .hart :global(.cover) { width: 100%; }
  .glyph { position: absolute; inset: 0; display: grid; place-items: center; color: var(--ink-3); pointer-events: none; }
  .hbody { display: flex; flex-direction: column; gap: 8px; min-width: 0; padding-bottom: 4px; }
  .hbody h1 { display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; padding-bottom: .06em; overflow-wrap: anywhere; }
  .meta { margin-top: 2px; }
  .acts { display: flex; gap: 10px; margin-top: 14px; flex-wrap: wrap; }
  .acts :global(.solid) { fill: currentColor; }
  .list { margin-top: 24px; max-width: 1080px; }
  .disc { color: var(--ink-2); font-weight: 600; padding: 20px 0 8px 12px; }
  .disc:first-child { padding-top: 0; }
  .msg { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; margin-top: 24px; }
  .msg .btn { margin-top: 8px; }
  .skel { display: flex; flex-direction: column; animation: late var(--t-1, 120ms) var(--ease-out, ease) 120ms both; }
  @keyframes late { from { opacity: 0; } }
  :global(:root[data-motion='still']) .skel { animation: none; }
  .sr { display: grid; grid-template-columns: 44px 1fr 52px; align-items: center; height: var(--row-h); gap: 8px; }
  .sr span { height: 12px; border-radius: 6px; background: var(--surface); }
  .sn { width: 14px; justify-self: center; }
  .sd { width: 32px; justify-self: end; }
  @container (max-width: 640px) { .hgrid { grid-template-columns: 1fr; } .hart { width: 180px; } }
</style>
