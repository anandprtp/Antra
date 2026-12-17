<script lang="ts">
  // Artist discography picker (C7 Task 9, C7-R15; header from Antra-GO's views/Artist.svelte): every release grouped as
  // albums, singles and EPs, compilations; pick some (per group or all) and "Preview selected" hands their links to the
  // Download screen as one multi-link preview.
  import { onMount } from 'svelte';
  import Icon from '../../components/ui/Icon.svelte';
  import Cover from '../../components/cover/Cover.svelte';
  import { ArtistDiscography } from '../../lib/api';
  import { parseArtistRoute, groupState, togglePicks, previewText, selectable, pickKey, capNote, MAX_PICK, type Group, type Row } from '../../lib/catalog';
  import { openLink } from '../../lib/openLink';
  import { goBack, canBack } from '../../lib/route';
  import { t } from '../../lib/i18n';

  let { id }: { id?: string } = $props();
  type Disco = { Name: string; ArtURL: string; Groups: Group[] | null; Error: string };
  // svelte-ignore state_referenced_locally (the view is keyed by route id)
  const who = parseArtistRoute(id);
  let d = $state<Disco | null>(null), err = $state(who ? '' : t('search.artist.bad_link')), busy = $state(false);
  let picked = $state(new Set<string>());
  let capped = $state(false); // a pick was refused at MAX_PICK: say so until the selection drops under it

  async function load() {
    if (!who) return;
    err = ''; busy = true;
    try { const r = await ArtistDiscography(who.service, who.id); if (r.Error) err = r.Error; else d = r; }
    catch { err = t('search.artist.failed'); }
    busy = false;
  }
  onMount(load);

  const groups = $derived((d?.Groups ?? []).filter((g) => g.Releases?.length));
  const total = $derived(selectable(groups));
  const count = $derived(picked.size);
  const size = (k: string) => groups.find((g) => g.Kind === k)?.Releases?.length ?? 0;
  const counts = $derived([['albums', 'album'], ['singles', 'single'], ['comps', 'compilation']]
    .filter(([, k]) => size(k)).map(([key, k]) => t(`search.artist.${key}`, { count: size(k) })).join(' · '));
  const groupName = (k: string) => (['album', 'single', 'compilation'].includes(k) ? t(`search.artist.group.${k}`) : k);
  const art = $derived(d?.ArtURL?.startsWith('https://') ? d.ArtURL : '');

  const full = $derived(Math.min(total, MAX_PICK));
  // every change goes through togglePicks, which stops at MAX_PICK; the box clicked is put back to the real state
  function apply(rows: Row[], on: boolean, box: HTMLInputElement, shown: () => boolean) {
    const r = togglePicks(picked, rows, on);
    picked = r.picked;
    capped = r.refused || (capped && picked.size >= MAX_PICK);
    box.checked = shown();
  }
  const setGroup = (g: Group, box: HTMLInputElement) => apply(g.Releases ?? [], box.checked, box, () => groupState(g, picked) === 'all');
  const setAll = (box: HTMLInputElement) => apply(box.checked ? groups.flatMap((g) => g.Releases ?? []) : [...picked].map((u) => ({ URL: u }) as Row), box.checked, box, () => picked.size > 0 && picked.size === full);
  const clearAll = () => { picked = new Set(); capped = false; };
  const pick = (r: Row, box: HTMLInputElement) => apply([r], box.checked, box, () => picked.has(pickKey(r)));
  const preview = () => { const s = previewText(groups, picked); if (s) openLink(s); };
  const checkable = (r: Row) => r.URL?.startsWith('https://');
</script>

<div class="artist">
  {#if err}
    <div class="msg" role="alert">
      <p class="t-16">{err}</p>
      <div class="acts">
        {#if who}<button class="btn" disabled={busy} onclick={load}><Icon name="retry" size={16} />{t('search.try_again')}</button>{/if}
        {#if canBack()}<button class="btn quiet" onclick={goBack}><Icon name="chevron-left" size={16} />{t('search.artist.back')}</button>{/if}
      </div>
    </div>
  {:else if !d}
    <div class="skel" aria-hidden="true">
      <div class="head"><span class="b pic"></span><div class="hb"><span class="b name"></span><span class="b ln"></span></div></div>
      <span class="b h2"></span>
      <div class="grid">{#each { length: 10 } as _}<div><span class="b cover"></span><span class="b ln"></span></div>{/each}</div>
    </div>
    <p class="sr-only" role="status">{busy ? t('search.artist.loading') : ''}</p>
  {:else}
    <header class="head">
      <Cover src={art} size={136} radius="50%" eager alt="" />
      <div class="hb">
        <h1 class="t-display"><bdi>{d.Name}</bdi></h1>
        {#if counts}<p class="t-14 ink-2 num">{counts}</p>{/if}
      </div>
    </header>

    {#if !groups.length}
      <p class="t-16 ink-2 msg">{t('search.artist.empty')}</p>
    {:else}
      <div class="bar" role="toolbar" aria-label={t('search.artist.preview')}>
        <label class="ck t-14">
          <input type="checkbox" checked={count > 0 && count === Math.min(total, MAX_PICK)} indeterminate={count > 0 && count < full} onchange={(e) => setAll(e.currentTarget)} />
          {t('search.artist.select_all')}
        </label>
        <p class="t-14 ink-2 num state" aria-live="polite">{count ? t('search.artist.picked', { count }) : t('search.artist.none_picked')}</p>
        {#if count}<button class="btn quiet" onclick={clearAll}>{t('search.artist.clear')}</button>{/if}
        <button class="btn primary" disabled={!count} onclick={preview}>{t('search.artist.preview')}<Icon name="chevron-right" size={16} /></button>
        {#if capped}<p class="cap t-14" role="status"><Icon name="info" size={16} />{capNote(count, total)}</p>{/if}
      </div>

      {#each groups as g (g.Kind)}
        {@const s = groupState(g, picked)}
        <section class="group" aria-labelledby="g-{g.Kind}">
          <header class="gh">
            <h2 class="t-22" id="g-{g.Kind}">{groupName(g.Kind)} <span class="ink-3 num n">{g.Releases?.length}</span></h2>
            <label class="ck t-14 ink-2">
              <input type="checkbox" checked={s === 'all'} indeterminate={s === 'some'} onchange={(e) => setGroup(g, e.currentTarget)} />
              {t('search.artist.select_group', { group: t(`search.artist.group_lower.${g.Kind}`) })}
            </label>
          </header>
          <ul class="grid" class:picking={count > 0}>
            {#each g.Releases ?? [] as r, i (r.ID + ':' + i)}
              {@const on = picked.has(pickKey(r))}
              <li>
                <label class="tile" class:on class:off={!checkable(r)}>
                  <span class="cv">
                    <Cover src={r.ArtURL?.startsWith('https://') ? r.ArtURL : ''} radius="var(--r-cover-s)" alt="" />
                    <input type="checkbox" checked={on} disabled={!checkable(r)} onchange={(e) => pick(r, e.currentTarget)}
                      aria-label={t('search.artist.pick', { title: r.Year ? `${r.Title}, ${r.Year}` : r.Title })} />
                    <span class="mark" aria-hidden="true"><Icon name="check" size={14} /></span>
                  </span>
                  <bdi class="tt t-14" title={r.Title}>{r.Title}</bdi>
                  <span class="t-12 ink-2 num">{r.Year}{#if r.Explicit}{r.Year ? ' · ' : ''}{t('search.explicit')}{/if}</span>
                </label>
              </li>
            {/each}
          </ul>
        </section>
      {/each}
    {/if}
  {/if}
</div>

<style>
  .artist { padding: 8px 0 32px; max-width: 1120px; }
  .head { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: clamp(20px, 3cqi, 40px); align-items: end; margin-top: 8px; }
  .hb { display: flex; flex-direction: column; gap: 10px; min-width: 0; padding-bottom: 6px; }
  h1 { overflow-wrap: anywhere; padding-bottom: .06em; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
  .bar { position: sticky; top: -16px; z-index: 2; display: flex; flex-wrap: wrap; align-items: center; gap: 8px 16px; margin: 32px 0 0; padding: 12px 0;
    background: var(--ground); box-shadow: 0 1px 0 var(--rule); /* the edge covers slide under */ }
  .cap { flex-basis: 100%; display: flex; align-items: center; gap: 8px; padding: 10px 14px; border-radius: 10px; background: var(--surface); color: var(--ink-2); max-width: 880px; }
  .cap :global(.icon) { flex: none; color: var(--ink-3); }
  .state { flex: 1; min-width: 12ch; }
  .ck { display: inline-flex; align-items: center; gap: 8px; cursor: pointer; }
  input[type='checkbox'] { width: 16px; height: 16px; margin: 0; accent-color: var(--ink); cursor: pointer; }
  .group { margin-top: 32px; }
  .gh { display: flex; align-items: center; justify-content: space-between; gap: 16px; margin-bottom: 16px; }
  .n { font-weight: 500; margin-left: 4px; }
  .grid { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(140px, 1fr)); gap: 24px 20px; }
  .tile { display: flex; flex-direction: column; gap: 2px; min-width: 0; cursor: pointer; }
  .tile.off { cursor: default; opacity: .5; }
  .cv { position: relative; display: block; margin-bottom: 8px; border-radius: var(--r-cover-s); }
  .cv :global(.cover) { width: 100%; }
  /* the real checkbox sits over the cover's corner (keyboard and screen readers use it); the mark is what the eye sees */
  .cv input { position: absolute; top: 8px; left: 8px; width: 24px; height: 24px; opacity: 0; z-index: 1; }
  .mark { position: absolute; top: 8px; left: 8px; width: 24px; height: 24px; border-radius: 50%; display: grid; place-items: center;
    background: var(--scrim); color: transparent; border: 1.5px solid rgb(255 255 255 / .75); opacity: 0; transition: opacity var(--t-1, 120ms), background-color var(--t-1, 120ms); }
  .tile:hover .mark, .on .mark, .picking .mark { opacity: 1; }
  .on .mark { background: var(--invert-bg); color: var(--invert-ink); border-color: var(--invert-bg); }
  .cv:has(input:focus-visible) .mark { opacity: 1; outline: 2px solid var(--light); outline-offset: 2px; }
  .cv::after { content: ''; position: absolute; inset: 0; border-radius: inherit; pointer-events: none; box-shadow: inset 0 0 0 0 var(--invert-bg); transition: box-shadow var(--t-1, 120ms); }
  .on .cv::after { box-shadow: inset 0 0 0 3px var(--invert-bg); }
  .tt { display: block; font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; unicode-bidi: isolate; }
  .msg { margin-top: 40px; display: flex; flex-direction: column; align-items: flex-start; gap: 14px; max-width: 60ch; }
  .acts { display: flex; gap: 8px; }
  .skel { animation: late var(--t-1, 120ms) var(--ease-out, ease) 120ms both; }
  @keyframes late { from { opacity: 0; } }
  .b { display: block; height: 14px; border-radius: 6px; background: var(--raised); }
  .b.pic { width: 136px; height: 136px; border-radius: 50%; }
  .b.name { width: 40%; height: 48px; border-radius: 10px; }
  .b.ln { width: 60%; }
  .b.h2 { width: 120px; height: 22px; margin: 48px 0 16px; }
  .b.cover { aspect-ratio: 1; height: auto; border-radius: var(--r-cover-s); margin-bottom: 12px; }
  @media (prefers-reduced-motion: reduce) { .skel { animation: none; } .mark, .cv::after { transition: none; } }
  :global(:root[data-motion='still']) .skel { animation: none; }
  @container (max-width: 640px) { .head { grid-template-columns: 1fr; align-items: start; } }
</style>
