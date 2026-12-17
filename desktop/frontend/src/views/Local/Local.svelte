<script lang="ts">
  // Downloaded Music (C7 Task 10, from Antra-GO's views/Library.svelte trimmed to what the free app has): what is in
  // the music folder as covers, albums and playlists apart; a release opens in place and every file plays from disk through
  // the view's own small player, with the file's own lyrics. Ids only: Go maps them to files (C7-R10).
  // Routes: local (albums) · local/playlists · local/r:<release id>.
  import { onMount, untrack } from 'svelte';
  import Icon from '../../components/ui/Icon.svelte';
  import Field from '../../components/ui/Field.svelte';
  import Tile from '../../components/local/Tile.svelte';
  import Detail from '../../components/local/Detail.svelte';
  import PlayerBar from '../../components/local/PlayerBar.svelte';
  import Lyrics from '../../components/local/Lyrics.svelte';
  import { LocalLibrary, LocalRelease, LocalLyrics, LocalShowInFolder } from '../../lib/api';
  import { byKind, search, tabOf, openOf, artURL, current, createPlayer, type Release, type LocalTrack, type Lyrics as L, type Player } from '../../lib/local';
  import { stopPreview } from '../../lib/player.svelte';
  import { analyzeLocalFile } from '../Tools/store';
  import { route, go } from '../../lib/route';
  import { toast } from '../../lib/toast';
  import { t } from '../../lib/i18n';

  // ── the library ──
  let lib = $state<{ status: 'loading' | 'ok' | 'error'; list: Release[] }>({ status: 'loading', list: [] });
  let refreshing = $state(false);
  async function load(again = false) {
    if (again) refreshing = true; else lib = { status: 'loading', list: [] };
    try { lib = { status: 'ok', list: ((await LocalLibrary()) ?? []) as Release[] }; }
    catch { if (!again) lib = { status: 'error', list: [] }; else toast(t('local.refresh_failed'), { tone: 'error' }); }
    finally { refreshing = false; }
  }
  onMount(() => { void load(); });

  const tab = $derived(tabOf($route.id));
  const openId = $derived(openOf($route.id));
  let qIn = $state('');
  let q = $state('');
  // the grid re-filters after a 120 ms pause, not on every keystroke (thousands of tiles)
  $effect(() => { const v = qIn; const id = setTimeout(() => (q = v), 120); return () => clearTimeout(id); });
  const ofTab = $derived(byKind(lib.list, tab));
  const shown = $derived(search(ofTab, q));
  const albums = $derived(lib.list.filter((r) => r.kind === 'album').length);
  const lists = $derived(lib.list.filter((r) => r.kind === 'playlist').length);
  const songs = $derived(lib.list.reduce((a, r) => a + (r.tracks || 0), 0));

  // ── an open release ──
  const open = $derived(openId ? lib.list.find((r) => r.id === openId) ?? null : null);
  let rel = $state<{ id: string; status: 'loading' | 'ok' | 'error'; tracks: LocalTrack[] }>({ id: '', status: 'loading', tracks: [] });
  const cache = new Map<string, LocalTrack[]>();
  async function tracksOf(id: string): Promise<LocalTrack[]> {
    const hit = cache.get(id);
    if (hit) return hit;
    const ts = ((await LocalRelease(id)) ?? []) as LocalTrack[];
    cache.set(id, ts);
    return ts;
  }
  async function loadRel(id: string) {
    rel = { id, status: cache.has(id) ? 'ok' : 'loading', tracks: cache.get(id) ?? [] };
    try { const ts = await tracksOf(id); if (rel.id === id) rel = { id, status: 'ok', tracks: ts }; }
    catch { if (rel.id === id) rel = { id, status: 'error', tracks: [] }; }
  }
  $effect(() => { const id = openId; if (id) untrack(() => { if (rel.id !== id || rel.status === 'error') void loadRel(id); }); });

  // ── the player ──
  let audio = $state<HTMLAudioElement>();
  let player = $state<Player | null>(null);
  $effect(() => { if (audio && !player) player = createPlayer(audio); });
  $effect(() => () => audio?.pause());
  let from = $state<Release | null>(null); // the release that is playing, for its art and the bar's link
  const st = $derived(player ? $player : null);
  const now = $derived(st ? current(st) : null);

  function play(r: Release, list: LocalTrack[], i: number) {
    if (!player || !list.length) return;
    stopPreview();
    from = r;
    player.playList(list, i);
  }
  async function playRelease(r: Release, shuffle = false) {
    let ts: LocalTrack[] = [];
    try { ts = await tracksOf(r.id); } catch { toast(t('local.tracks_error'), { tone: 'error' }); return; }
    if (!ts.length) { toast(t('local.no_tracks')); return; }
    if (shuffle) { ts = [...ts]; for (let i = ts.length - 1; i > 0; i--) { const j = Math.floor(Math.random() * (i + 1)); [ts[i], ts[j]] = [ts[j], ts[i]]; } }
    play(r, ts, 0);
  }
  async function folder(id: string) { try { await LocalShowInFolder(id); } catch { toast(t('local.folder_failed'), { tone: 'error' }); } }

  // ── lyrics of the playing song, read when the panel is open ──
  let lyricsOpen = $state(false);
  let lyr = $state<{ id: string; status: 'loading' | 'ok' | 'error' | 'none'; data: L | null }>({ id: '', status: 'none', data: null });
  $effect(() => {
    const tr = now;
    if (!lyricsOpen || !tr) return;
    untrack(() => {
      if (lyr.id === tr.id && lyr.status !== 'error') return;
      if (!tr.has_lyrics) { lyr = { id: tr.id, status: 'none', data: null }; return; }
      lyr = { id: tr.id, status: 'loading', data: null };
      LocalLyrics(tr.id).then((d) => { if (lyr.id === tr.id) lyr = { id: tr.id, status: 'ok', data: d as L }; }, () => { if (lyr.id === tr.id) lyr = { id: tr.id, status: 'error', data: null }; });
    });
  });

  // Space plays and pauses when the focus is not on a control
  // a file opens in Tools > Audio analyzer by its id (Go maps it to the file, C7-R10)
  async function analyze(id: string) { if (!(await analyzeLocalFile(id))) toast(t('local.analyze_failed'), { tone: 'error' }); }
  function onkey(e: KeyboardEvent) {
    if (!player || !now || e.key !== ' ' || e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return;
    if ((e.target as HTMLElement).closest?.('input, textarea, select, button, a, [contenteditable="true"], dialog')) return;
    e.preventDefault();
    player.toggle();
  }
</script>

<svelte:window onkeydown={onkey} />

<!-- svelte-ignore a11y_media_has_caption -->
<audio bind:this={audio} preload="metadata" ontimeupdate={() => player?.onTime()} onloadedmetadata={() => player?.onTime()}
  onended={() => player?.onEnded()} onerror={() => player?.onError()} onpause={() => player?.onPause()} onplay={() => player?.onPlay()}></audio>

<div class="loc" class:lyr-open={lyricsOpen && !!now} class:docked={!!(player && st && now)}>
  {#if openId}
    {#if open}
      <Detail r={open} tracks={rel.tracks} status={rel.id === open.id ? rel.status : 'loading'} playingId={from?.id === open.id ? now?.id ?? '' : ''}
        onplay={(i) => play(open, rel.tracks, i)} onshuffle={() => void playRelease(open, true)} onfolder={(id) => void folder(id)} onanalyze={(id) => void analyze(id)}
        onback={() => go('local', open.kind === 'playlist' ? 'playlists' : undefined)} onretry={() => void loadRel(open.id)} />
    {:else if lib.status === 'loading'}
      <div class="skel head" aria-hidden="true"><span class="sa"></span><span class="sl"></span></div>
    {:else}
      <div class="msg">
        <p class="t-16">{t('local.gone')}</p>
        <button class="btn" onclick={() => go('local')}><Icon name="chevron-left" size={16} />{t('local.title')}</button>
      </div>
    {/if}
  {:else}
    <header class="top">
      <div>
        <h1 class="sr-only">{t('local.title')}</h1>
        <div class="tabs" role="group" aria-label={t('local.title')}>
          <button class="t-22" aria-pressed={tab === 'albums'} onclick={() => go('local')}>{t('local.albums')}</button>
          <button class="t-22" aria-pressed={tab === 'playlists'} onclick={() => go('local', 'playlists')}>{t('local.playlists')}</button>
        </div>
        <p class="t-14 ink-2 num sum">
          {#if lib.status === 'ok' && lib.list.length}{t('local.summary_albums', { count: albums })} · {t('local.summary_playlists', { count: lists })} · {t('local.summary_songs', { count: songs })}
          {:else if lib.status === 'loading'}{t('local.reading')}{:else}&nbsp;{/if}
        </p>
      </div>
      {#if lib.status === 'ok'}
        <button class="btn quiet" onclick={() => void load(true)} aria-busy={refreshing}>
          <Icon name="refresh" size={16} class={refreshing ? 'spin' : ''} />{refreshing ? t('local.refreshing') : t('local.refresh')}
        </button>
      {/if}
    </header>

    {#if lib.status === 'error'}
      <div class="msg" role="alert">
        <p class="t-16">{t('local.error')}</p>
        <p class="t-14 ink-2">{t('local.error_hint')}</p>
        <div class="ea"><button class="btn primary" onclick={() => void load()}><Icon name="retry" size={16} />{t('local.retry')}</button><button class="btn quiet" onclick={() => go('settings')}>{t('local.open_settings')}</button></div>
      </div>
    {:else if lib.status === 'loading'}
      <div class="skel grid" aria-hidden="true">{#each Array(12) as _, i (i)}<div><span class="sa"></span><span class="sl"></span><span class="sl s2"></span></div>{/each}</div>
    {:else if !lib.list.length}
      <div class="msg">
        <p class="t-16">{t('local.empty')}</p>
        <p class="t-14 ink-2">{t('local.empty_hint')}</p>
        <div class="ea"><button class="btn primary" onclick={() => go('download')}><Icon name="download" size={16} />{t('local.go_download')}</button><button class="btn quiet" onclick={() => go('settings')}>{t('local.open_settings')}</button></div>
      </div>
    {:else}
      <div class="tools"><div class="search"><Field label={t('local.search')} hideLabel placeholder={t('local.search_hint')} bind:value={qIn} /></div>
        {#if q.trim()}<p class="t-14 ink-2 num">{t('local.matches', { count: shown.length, all: ofTab.length })}</p>{/if}</div>
      {#if shown.length}
        <div class="grid" role="list" aria-label={tab === 'playlists' ? t('local.playlists') : t('local.albums')}>
          {#each shown as r (r.id)}<div role="listitem"><Tile {r} playing={from?.id === r.id && !!st?.playing} onopen={() => go('local', 'r:' + r.id)} onplay={() => void playRelease(r)} /></div>{/each}
        </div>
      {:else if q.trim()}
        <div class="msg"><p class="t-16 ink-2">{t('local.no_match')}</p><button class="btn quiet" onclick={() => { qIn = ''; q = ''; }}>{t('local.clear_search')}</button></div>
      {:else}
        <div class="msg"><p class="t-16 ink-2">{tab === 'playlists' ? t('local.no_playlists') : t('local.no_albums')}</p></div>
      {/if}
    {/if}
  {/if}

  {#if player && st && now}
    <div class="dock">
      {#if lyricsOpen}<div class="lyrcard"><Lyrics lyrics={lyr.data} status={lyr.id === now.id ? lyr.status : 'loading'} ms={st.time * 1000} onseek={(s) => player?.seek(s)} /></div>{/if}
      <div class="barwrap"><PlayerBar {player} {st} art={artURL(from?.art_id ?? '')} bind:lyricsOpen onopen={from ? () => go('local', 'r:' + from!.id) : undefined} /></div>
    </div>
  {/if}
</div>

<style>
  .loc { padding-top: 8px; }
  /* with the player up the page fills the window, so the bar sits at its foot even under a one-track release (the page's own
     48px foot padding is cancelled: the bar's ground strip takes its place) */
  .loc.docked { display: flex; flex-direction: column; min-height: calc(100vh - var(--title-h) - 16px); margin-bottom: -48px; }
  .top { display: flex; align-items: end; justify-content: space-between; gap: 16px; }
  .sum { margin-top: 4px; }
  .top :global(.spin) { animation: spin 1s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
  :global(:root[data-motion='still']) .top :global(.spin) { animation: none; }
  .tabs { display: flex; gap: 4px 20px; flex-wrap: wrap; }
  .tabs button { white-space: nowrap; color: var(--ink-3); border-radius: 6px; transition: color var(--t-1, 120ms); }
  .tabs button:hover, .tabs button[aria-pressed='true'] { color: var(--ink); }
  .tabs button:focus-visible { outline: 2px solid var(--light); outline-offset: 4px; }

  .tools { display: flex; align-items: center; gap: 16px; margin: 24px 0 28px; flex-wrap: wrap; }
  .search { flex: 1 1 260px; max-width: 420px; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(168px, 1fr)); gap: 32px 24px; }

  .msg { margin-top: 56px; display: flex; flex-direction: column; align-items: flex-start; gap: 8px; max-width: 640px; }
  .ea { display: flex; gap: 8px; margin-top: 12px; flex-wrap: wrap; }
  .msg > .btn { margin-top: 8px; }

  .skel { animation: late var(--t-1, 120ms) var(--ease-out, ease) 120ms both; }
  :global(:root[data-motion='still']) .skel { animation: none; }
  @keyframes late { from { opacity: 0; } }
  .skel.grid { margin-top: 28px; }
  .skel.grid div { display: flex; flex-direction: column; gap: 8px; }
  .skel .sa { display: block; aspect-ratio: 1; border-radius: var(--r-cover-s); background: var(--surface); margin-bottom: 2px; }
  .skel .sl { display: block; height: 12px; width: 70%; border-radius: 6px; background: var(--surface); }
  .skel .sl.s2 { width: 45%; }
  .skel.head { display: flex; flex-direction: column; gap: 16px; margin-top: 40px; }
  .skel.head .sa { width: 240px; }
  .skel.head .sl { width: 320px; height: 28px; }

  .dock { position: sticky; bottom: 0; z-index: 5; margin-top: auto; padding-top: 32px; display: flex; flex-direction: column; gap: 8px; pointer-events: none; }
  .dock > * { pointer-events: auto; } /* the gap above the bar must not swallow clicks on the rows scrolling under it */
  /* a strip of page ground under the bar, so rows never show through the gap at the window's foot */
  .barwrap { background: var(--ground); padding-bottom: 12px; }
  .lyrcard { border-radius: 16px; background: var(--surface); box-shadow: 0 8px 24px rgb(0 0 0 / .24); }
  /* wide: the lyrics take their own column on the right and the page keeps clear of it; narrow: a full-width panel */
  @container (min-width: 1100px) {
    .lyrcard { align-self: flex-end; width: 460px; }
    .lyr-open :global(.detail .list), .lyr-open .grid, .lyr-open .tools { margin-right: 476px; }
  }
</style>
