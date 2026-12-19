<script lang="ts">
  // Discover (C7 Task 9, from Antra-GO's views/Home.svelte + components/home): one region's charts from Spotify or Apple
  // Music (Apple also by genre). Top albums as a podium then a ranked list, playlists as shelves. Every card goes to the
  // Download screen's preview. Loaded in Go and cached there for 3 days.
  import { onMount } from 'svelte';
  import Icon from '../../components/ui/Icon.svelte';
  import Cover from '../../components/cover/Cover.svelte';
  import Card from '../../components/home/Card.svelte';
  import Shelf from '../../components/home/Shelf.svelte';
  import Segmented from '../../components/settings/Segmented.svelte';
  import { Discover, DiscoverGenres, DiscoverRegions, PreviewAlbumAudio } from '../../lib/api';
  import { player, togglePreview } from '../../lib/player.svelte';
  import { createDiscover, openCard, list, loadRegion, saveRegion, loadSource, saveSource, type DiscoverState } from '../../lib/discover';
  import { SOURCES, type Row } from '../../lib/catalog';
  import { openLink } from '../../lib/openLink';
  import { t } from '../../lib/i18n';

  const ls = typeof localStorage === 'undefined' ? undefined : localStorage;
  let source = $state<string>(loadSource(ls));
  let region = $state(loadRegion(ls));
  let genre = $state('');
  let regions = $state<{ Code: string; Name: string }[]>([]);
  let st = $state<DiscoverState>({ status: 'loading', source: '', region: '', genre: '', result: null, genres: [], message: '' });

  const d = createDiscover({ discover: Discover, genres: DiscoverGenres }, (s) => (st = s));
  const reload = () => void d.load(source, region, source === 'apple' ? genre : '');
  onMount(() => {
    void DiscoverRegions().then((r) => { regions = r ?? []; }, () => {});
    reload();
  });
  function setSource(s: string) { source = s; genre = ''; saveSource(ls, s); reload(); }
  function setRegion(r: string) { region = r; genre = ''; saveRegion(ls, r); reload(); }
  function setGenre(g: string) { genre = g; reload(); }

  const sources = SOURCES.map((id) => ({ id, label: t(`search.source.${id}`) }));
  // the stored region shows even before the list arrives
  const regionList = $derived(regions.some((r) => r.Code === region) || !region ? regions : [{ Code: region, Name: region.toUpperCase() }, ...regions]);
  const res = $derived(st.status === 'done' ? st.result : null);
  const albums = $derived(list(res?.TopAlbums));
  const genreName = $derived(st.genres.find((g) => g.ID === st.genre)?.Name || '');
  const updated = $derived.by(() => {
    const at = res?.CachedAt ? new Date(res.CachedAt) : null;
    return at && !isNaN(at.getTime()) ? at.toLocaleDateString(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }) : '';
  });
  const open = (r: Row) => openCard(r, openLink);
  // album previews (v2's PreviewAlbum): asked on the first click, kept per card URL; '' = none found
  let pv = $state<Record<string, string>>({});
  async function preview(a: Row) {
    let u: string | undefined = pv[a.URL];
    if (u === undefined) {
      try { u = await PreviewAlbumAudio(a.URL, a.Title, a.Artist); } catch { u = ''; }
      pv[a.URL] = u;
    }
    if (u) togglePreview(u);
  }
  const playing = (a: Row) => !!pv[a.URL] && player.url === pv[a.URL];
  const playLabel = (a: Row) => (playing(a) ? t('discover.preview_stop') : pv[a.URL] === '' ? t('discover.preview_none', { title: a.Title }) : t('discover.preview_play', { title: a.Title }));
  const art = (r: Row) => (r.ArtURL?.startsWith('https://') ? r.ArtURL : '');
</script>

<div class="disc">
  <header class="top">
    <h1 class="t-22">{t('discover.title')}</h1>
    <div class="ctl">
      <Segmented value={source} options={sources} label={t('discover.source_label')} onchange={setSource} />
      <label class="sel t-14">
        <span class="sr-only">{t('discover.region')}</span>
        <Icon name="globe" size={16} />
        <select value={region} onchange={(e) => setRegion(e.currentTarget.value)}>
          {#each regionList as r (r.Code)}<option value={r.Code}>{r.Name}</option>{/each}
        </select>
        <Icon name="chevron-down" size={16} />
      </label>
      {#if source === 'apple' && st.genres.length}
        <label class="sel t-14">
          <span class="sr-only">{t('discover.genre')}</span>
          <select value={genre} onchange={(e) => setGenre(e.currentTarget.value)}>
            <option value="">{t('discover.all_genres')}</option>
            {#each st.genres as g (g.ID)}<option value={g.ID}>{g.Name}</option>{/each}
          </select>
          <Icon name="chevron-down" size={16} />
        </label>
      {/if}
    </div>
  </header>
  {#if updated}<p class="t-12 ink-3 num upd">{t('discover.updated', { when: updated })}</p>{/if}
  {#if st.status === 'done' && st.message}<p class="note t-14" role="status"><Icon name="info" size={16} /><span class="grow">{st.message}</span><button class="btn quiet" onclick={reload}><Icon name="retry" size={16} />{t('discover.try_again')}</button></p>{/if}

  {#if st.status === 'error'}
    <div class="msg" role="alert"><p class="t-16">{st.message}</p><button class="btn" onclick={reload}><Icon name="retry" size={16} />{t('discover.try_again')}</button></div>
  {:else if st.status === 'loading'}
    <div class="skel" aria-hidden="true">
      <span class="b h2"></span>
      <div class="podium">{#each { length: 3 } as _}<div><span class="b cover"></span><span class="b ln"></span></div>{/each}</div>
      <div class="ranks" style:--rows={4}>{#each { length: 8 } as _}<div class="sk-row"><span class="b sq"></span><span class="b ln"></span></div>{/each}</div>
    </div>
  {:else if res}
    {#if albums.length}
      <section class="albums" aria-labelledby="ta-h">
        <h2 class="t-22" id="ta-h">{t('discover.top_albums')}</h2>
        <ol class="podium">
          {#each albums.slice(0, 3) as a, i (a.ID + ':' + i)}
            <li><span class="pr t-display num" aria-hidden="true">{i + 1}</span><Card title={a.Title} sub={a.Artist} art={art(a)} size={0} onopen={() => open(a)}
              onplay={() => preview(a)} playing={playing(a)} noPreview={pv[a.URL] === ''} playLabel={playLabel(a)} /></li>
          {/each}
        </ol>
        {#if albums.length > 3}
          <ol class="ranks" start="4" style:--rows={Math.ceil((albums.length - 3) / 2)}>
            {#each albums.slice(3) as a, i (a.ID + ':' + i)}
              <li>
                <button class="rrow" onclick={() => open(a)} aria-label="{a.Title}, {a.Artist}">
                  <span class="rank num t-16">{i + 4}</span>
                  <Cover src={art(a)} size={48} />
                  <span class="rm"><bdi class="t-14 rt" title={a.Title}>{a.Title}</bdi><bdi class="t-12 ink-2 ra">{a.Artist}</bdi></span>
                  <Icon name="chevron-right" size={16} />
                </button>
                <button class="icon-btn rp" onclick={() => preview(a)} disabled={pv[a.URL] === ''} aria-label={playLabel(a)} title={pv[a.URL] === '' ? playLabel(a) : undefined}>
                  <Icon name={playing(a) ? 'stop' : 'play'} size={16} />
                </button>
              </li>
            {/each}
          </ol>
        {/if}
      </section>
    {/if}
    {#if list(res.GenrePlaylists).length}
      <Shelf title={t('discover.genre_playlists', { genre: genreName || t('discover.genre') })}>
        {#each list(res.GenrePlaylists) as p, i (p.ID + ':' + i)}<Card title={p.Title} sub={p.Artist} art={art(p)} size="m" onopen={() => open(p)} />{/each}
      </Shelf>
    {/if}
    {#if list(res.TopPlaylists).length}
      <Shelf title={t('discover.top_playlists')}>
        {#each list(res.TopPlaylists) as p, i (p.ID + ':' + i)}<Card title={p.Title} sub={p.Artist} art={art(p)} size="m" onopen={() => open(p)} />{/each}
      </Shelf>
    {/if}
  {/if}
</div>

<style>
  .disc { padding: 8px 0 32px; max-width: 1120px; }
  .top { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px 24px; }
  .ctl { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
  .upd { margin-top: 4px; }
  .sel { position: relative; display: flex; align-items: center; gap: 6px; height: 36px; padding: 0 8px 0 12px; border-radius: var(--r-pill); background: var(--raised); color: var(--ink-2); }
  .sel:hover { color: var(--ink); }
  .sel select { appearance: none; background: transparent; border: 0; color: var(--ink); font: inherit; padding: 0 20px 0 0; cursor: pointer; max-width: 22ch; }
  .sel select:focus-visible { outline: none; }
  .sel:has(select:focus-visible) { outline: 2px solid var(--light); outline-offset: 2px; }
  .sel :global(.icon:last-child) { position: absolute; right: 10px; pointer-events: none; }
  .sel option { background: var(--surface); color: var(--ink); }
  .albums { margin-top: 32px; }
  .albums h2 { margin-bottom: 16px; }
  .podium { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: clamp(16px, 3cqi, 40px); }
  .podium li { display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: end; gap: 8px; min-width: 0; }
  .pr { color: var(--ink); line-height: .8; margin-bottom: 52px; }
  .ranks { list-style: none; margin: 32px 0 0; padding: 0; display: grid; grid-template-columns: 1fr 1fr; grid-template-rows: repeat(var(--rows, 1), auto); grid-auto-flow: column; column-gap: 32px; }
  .rrow { width: 100%; display: grid; grid-template-columns: 28px 48px minmax(0, 1fr) auto; align-items: center; gap: 14px; height: 64px; padding: 0 12px 0 4px; border-radius: 10px; text-align: left; color: var(--ink-3); }
  .rrow:hover { background: var(--surface); color: var(--ink-2); }
  .ranks li { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; }
  .rp:disabled { visibility: hidden; }
  .rank { color: var(--ink-3); text-align: right; font-weight: 500; }
  .rm { display: flex; flex-direction: column; min-width: 0; }
  .rt, .ra { display: block; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; unicode-bidi: isolate; }
  .rt { font-weight: 500; color: var(--ink); }
  .note { margin-top: 16px; display: flex; align-items: center; gap: 8px; padding: 10px 14px; border-radius: 10px; background: var(--surface); color: var(--ink-2); max-width: 880px; }
  .note :global(.icon) { flex: none; color: var(--ink-3); }
  .note .grow { flex: 1; }
  .msg { margin-top: 40px; display: flex; flex-direction: column; align-items: flex-start; gap: 14px; max-width: 60ch; }
  .skel { margin-top: 32px; animation: late var(--t-1, 120ms) var(--ease-out, ease) 120ms both; }
  .skel .podium { margin-top: 16px; }
  @keyframes late { from { opacity: 0; } }
  .b { display: block; height: 14px; border-radius: 6px; background: var(--raised); }
  .b.h2 { width: 140px; height: 22px; }
  .b.cover { aspect-ratio: 1; height: auto; border-radius: var(--r-cover-s); margin-bottom: 12px; }
  .b.ln { width: 60%; }
  .sk-row { height: 64px; display: grid; grid-template-columns: 48px minmax(0, 1fr); align-items: center; gap: 14px; padding-left: 32px; min-width: 0; }
  .b.sq { width: 48px; height: 48px; border-radius: var(--r-cover-s); }
  @media (prefers-reduced-motion: reduce) { .skel { animation: none; } }
  :global(:root[data-motion='still']) .skel { animation: none; }
  @container (max-width: 760px) { .ranks { grid-template-columns: 1fr; grid-template-rows: none; grid-auto-flow: row; } .podium { grid-template-columns: 1fr 1fr; } .podium li:nth-child(3) { display: none; } }
</style>
