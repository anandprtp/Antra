<script lang="ts">
  // The Downloaded Music view's own player bar (not the C4 preview player): the song, previous / play / next, a seek bar with
  // both times, lyrics and volume. It floats at the foot of the view while something is loaded.
  import Icon from '../ui/Icon.svelte';
  import Cover from '../cover/Cover.svelte';
  import { clock, current, type Player, type PlayerState } from '../../lib/local';
  import { t } from '../../lib/i18n';

  let { player, st, art = '', lyricsOpen = $bindable(false), onopen }:
    { player: Player; st: PlayerState; art?: string; lyricsOpen?: boolean; onopen?: () => void } = $props();

  const tr = $derived(current(st));
  const dur = $derived(st.duration || tr?.duration_s || 0);
  let muteFrom = 1;
  function mute() { if (st.volume > 0) { muteFrom = st.volume; player.setVolume(0); } else player.setVolume(muteFrom || 1); }
  const volIcon = $derived(st.volume === 0 ? 'volume-off' : st.volume < 0.5 ? 'volume-low' : 'volume');
</script>

{#if tr}
  <div class="bar" role="region" aria-label={t('local.player')}>
    <div class="now">
      <Cover src={art} size={44} radius="var(--r-cover-s)" eager />
      <button class="who" onclick={onopen} disabled={!onopen} title={tr.title}>
        <span class="tt t-14">{tr.title}</span>
        <span class="ar t-12">{tr.artist}</span>
      </button>
    </div>

    <div class="mid">
      <div class="ctl">
        <button class="icon-btn" data-g="prev" onclick={() => player.prev()} aria-label={t('local.prev')}><Icon name="chevron-left" size={20} /></button>
        <button class="pp" onclick={() => player.toggle()} aria-label={st.playing ? t('local.pause') : t('local.play')}>
          <Icon name={st.playing ? 'pause' : 'play'} size={18} strokeWidth={0} class="solid" />
        </button>
        <button class="icon-btn" data-g="next" onclick={() => player.next()} aria-label={t('local.next')} disabled={st.i + 1 >= st.list.length}><Icon name="chevron-right" size={20} /></button>
      </div>
      <div class="seek">
        <time class="t-12 num">{clock(st.time)}</time>
        <input type="range" min="0" max={dur || 0} step="1" value={st.time} disabled={!dur}
          aria-label={t('local.seek')} aria-valuetext={t('local.seek_text', { at: clock(st.time), of: clock(dur) })}
          style:--p="{dur ? Math.min(100, (st.time / dur) * 100) : 0}%"
          oninput={(e) => player.seek(Number((e.currentTarget as HTMLInputElement).value))} />
        <time class="t-12 num">{clock(dur)}</time>
      </div>
      {#if st.error}<p class="err t-12" role="alert">{t('local.play_error')}</p>{/if}
    </div>

    <div class="end">
      <button class="icon-btn" aria-pressed={lyricsOpen} onclick={() => (lyricsOpen = !lyricsOpen)} aria-label={t('local.lyrics')} title={t('local.lyrics')}><Icon name="lyrics" size={18} /></button>
      <button class="icon-btn" onclick={mute} aria-label={st.volume === 0 ? t('local.unmute') : t('local.mute')}><Icon name={volIcon} size={18} /></button>
      <input class="vol" type="range" min="0" max="1" step="0.01" value={st.volume} aria-label={t('local.volume')} style:--p="{st.volume * 100}%"
        oninput={(e) => player.setVolume(Number((e.currentTarget as HTMLInputElement).value))} />
    </div>
  </div>
{/if}

<style>
  .bar {
    display: grid; grid-template-columns: minmax(0, 1fr) minmax(280px, 2fr) minmax(0, 1fr); align-items: center; gap: 16px;
    padding: 10px 14px; border-radius: 16px; background: var(--surface); box-shadow: 0 8px 24px rgb(0 0 0 / .24);
  }
  .now { display: flex; align-items: center; gap: 12px; min-width: 0; }
  .who { display: flex; flex-direction: column; min-width: 0; text-align: left; border-radius: 6px; }
  .who:not(:disabled):hover .tt { text-decoration: underline; text-underline-offset: 3px; }
  .who:focus-visible { outline: 2px solid var(--light); outline-offset: 2px; }
  .tt { font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .ar { color: var(--ink-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .mid { display: flex; flex-direction: column; align-items: center; gap: 4px; min-width: 0; }
  .ctl { display: flex; align-items: center; gap: 8px; }
  .pp { width: 38px; height: 38px; border-radius: 50%; display: grid; place-items: center; background: var(--invert-bg); color: var(--invert-ink); transition: transform var(--t-1, 120ms); }
  .pp :global(.solid) { fill: currentColor; }
  .pp:active { transform: scale(.94); }
  .pp:focus-visible { outline: 2px solid var(--light); outline-offset: 2px; }
  .seek { display: grid; grid-template-columns: 44px minmax(0, 1fr) 44px; align-items: center; gap: 8px; width: 100%; }
  .seek time { color: var(--ink-3); }
  .seek time:first-child { text-align: right; }
  .err { color: var(--negative); }
  .end { display: flex; align-items: center; justify-content: flex-end; gap: 2px; }
  .vol { width: 96px; margin-left: 4px; }
  input[type='range'] { -webkit-appearance: none; appearance: none; height: 16px; background: transparent; cursor: pointer; }
  input[type='range']:disabled { cursor: default; opacity: .5; }
  input[type='range']::-webkit-slider-runnable-track {
    height: 4px; border-radius: 2px;
    background: linear-gradient(to right, var(--ink) var(--p), var(--control) var(--p)); /* taste-skill-ignore: a two-stop fill, not a gradient */
  }
  input[type='range']::-webkit-slider-thumb { -webkit-appearance: none; width: 12px; height: 12px; margin-top: -4px; border-radius: 50%; background: var(--ink); opacity: 0; transition: opacity var(--t-1, 120ms); }
  input[type='range']:hover::-webkit-slider-thumb, input[type='range']:focus-visible::-webkit-slider-thumb { opacity: 1; }
  input[type='range']:hover::-webkit-slider-runnable-track { background: linear-gradient(to right, var(--light) var(--p), var(--control) var(--p)); } /* taste-skill-ignore */
  input[type='range']:focus-visible { outline: 2px solid var(--light); outline-offset: 2px; border-radius: 4px; }
  input[type='range']::-moz-range-track { height: 4px; border-radius: 2px; background: var(--control); }
  input[type='range']::-moz-range-progress { height: 4px; border-radius: 2px; background: var(--ink); }
  input[type='range']::-moz-range-thumb { width: 12px; height: 12px; border: 0; border-radius: 50%; background: var(--ink); }
  :global(:root[data-motion='still']) .pp, :global(:root[data-motion='still']) input[type='range']::-webkit-slider-thumb { transition: none; }
  @container (max-width: 760px) { .bar { grid-template-columns: minmax(0, 1fr) auto; } .mid { grid-column: 1 / -1; grid-row: 2; } .vol { display: none; } }
</style>
