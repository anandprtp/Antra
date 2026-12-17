<script lang="ts">
  // A podcast in the Download preview (C7-R6): the show, its episodes newest first, a filter for long back catalogues,
  // pick and Download. The same contract as ReleasePreview (Task 13 mounts it for kind "podcast").
  import Cover from '../cover/Cover.svelte';
  import Icon from '../ui/Icon.svelte';
  import { newestFirst, firstPick, matches, type Episode } from './episodes';
  import { clock } from '../../lib/account';
  import { t } from '../../lib/i18n';

  type Show = { ID: string; Title: string; Artist: string; ArtURL: string; Tracks: Episode[] };
  let { release, ondownload, oncancel }: { release: Show; ondownload: (rowIds: string[]) => Promise<void> | void; oncancel: () => void } = $props();

  // the parent keys each card by release id, so the initial value is the only one
  // svelte-ignore state_referenced_locally
  let picked = $state<Set<string>>(new Set(firstPick(release.Tracks)));
  let q = $state('');
  let shown = $state(50);
  let busy = $state(false);
  const eps = $derived(newestFirst(release.Tracks));
  const list = $derived(eps.filter((e) => matches(e, q)));
  const total = $derived(eps.filter((e) => picked.has(e.RowID)).reduce((s, e) => s + (e.DurationMs || 0), 0));
  const fmtDate = (d?: string) => {
    if (!d || !/^\d{4}-\d{2}-\d{2}/.test(d)) return '';
    const x = new Date(d.slice(0, 10) + 'T12:00:00');
    return x.toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: x.getFullYear() === new Date().getFullYear() ? undefined : 'numeric' });
  };
  function flip(id: string) { const s = new Set(picked); if (s.has(id)) s.delete(id); else s.add(id); picked = s; }
  function setVisible(on: boolean) { const s = new Set(picked); for (const e of list) { if (on) s.add(e.RowID); else s.delete(e.RowID); } picked = s; }
  async function go() { busy = true; try { await ondownload(eps.filter((e) => picked.has(e.RowID)).map((e) => e.RowID)); } finally { busy = false; } }
</script>

<section class="ep" aria-labelledby="ep-{release.ID}">
  <header class="eh">
    <Cover src={release.ArtURL?.startsWith('https://') ? release.ArtURL : ''} size={96} radius="var(--r-cover-s)" eager />
    <div class="em">
      <p class="t-12 ink-3">{t('mylibrary.podcast.kind')}</p>
      <h2 class="t-16" id="ep-{release.ID}" title={release.Title}><bdi>{release.Title}</bdi></h2>
      {#if release.Artist}<p class="t-14 ink-2"><bdi>{release.Artist}</bdi></p>{/if}
      <p class="t-12 ink-3 num">{t('mylibrary.podcast.picked', { count: picked.size, total: eps.length })}{picked.size ? ' · ' + clock(total) : ''}</p>
    </div>
  </header>

  {#if eps.length > 8}
    <div class="tools">
      <label class="filter">
        <Icon name="search" size={16} />
        <span class="sr-only">{t('mylibrary.podcast.filter')}</span>
        <input class="t-14" type="search" bind:value={q} placeholder={t('mylibrary.podcast.filter')} autocomplete="off" spellcheck="false" />
      </label>
      <button class="btn quiet" onclick={() => setVisible(true)} disabled={!list.length}>{q ? t('mylibrary.podcast.pick_shown') : t('mylibrary.podcast.pick_all')}</button>
      <button class="btn quiet" onclick={() => setVisible(false)} disabled={!picked.size}>{t('mylibrary.podcast.pick_none')}</button>
    </div>
  {/if}

  {#if !eps.length}
    <p class="t-14 ink-3 empty">{t('mylibrary.podcast.none')}</p>
  {:else if !list.length}
    <p class="t-14 ink-3 empty">{t('mylibrary.no_match', { q })}</p>
  {:else}
    <ul class="list scroll" aria-label={t('mylibrary.podcast.episodes')}>
      {#each list.slice(0, shown) as e (e.RowID)}
        <li>
          <label class="row" class:on={picked.has(e.RowID)}>
            <input type="checkbox" checked={picked.has(e.RowID)} onchange={() => flip(e.RowID)} />
            <span class="box" aria-hidden="true"><Icon name="check" size={12} strokeWidth={2.6} /></span>
            <span class="t-14 title" title={e.Title}><bdi>{e.Title}</bdi></span>
            <span class="t-12 ink-3 num date">{fmtDate(e.Date)}</span>
            <span class="t-12 ink-3 num">{e.DurationMs ? clock(e.DurationMs) : ''}</span>
          </label>
        </li>
      {/each}
    </ul>
    {#if list.length > shown}<button class="btn more" onclick={() => (shown += 50)}>{t('mylibrary.show_more', { count: list.length - shown })}</button>{/if}
  {/if}

  <footer class="acts">
    <button class="btn quiet" onclick={oncancel}>{t('mylibrary.cancel')}</button>
    <button class="btn primary" data-g="down" onclick={go} disabled={!picked.size || busy}><Icon name="download" size={16} />{t('mylibrary.podcast.download', { count: picked.size })}</button>
  </footer>
</section>

<style>
  .ep { background: var(--surface); border-radius: 20px; padding: 20px; display: flex; flex-direction: column; gap: 14px; container-type: inline-size; }
  .eh { display: flex; gap: 16px; align-items: flex-end; }
  .em { min-width: 0; display: flex; flex-direction: column; gap: 2px; }
  .em h2 { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .num { font-variant-numeric: tabular-nums; }
  .tools { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
  .filter { display: flex; align-items: center; gap: 8px; height: 36px; padding: 0 12px; border-radius: var(--r-input); background: var(--raised); color: var(--ink-3); flex: 1; max-width: 320px; }
  .filter:focus-within { outline: 2px solid var(--light); }
  .filter input { flex: 1; min-width: 0; border: 0; background: transparent; color: var(--ink); height: 100%; }
  .filter input:focus-visible { outline: none; }
  .list { list-style: none; margin: 0; padding: 0; max-height: 440px; overflow-y: auto; }
  .row { display: grid; grid-template-columns: 20px minmax(0, 1fr) auto 52px; align-items: center; gap: 12px; min-height: 44px; padding: 0 10px; border-radius: 10px; cursor: pointer; }
  .row:hover { background: var(--hover); }
  .row input { position: absolute; opacity: 0; pointer-events: none; }
  .box { width: 18px; height: 18px; border-radius: 5px; box-shadow: inset 0 0 0 1.5px var(--control); display: grid; place-items: center; color: transparent; transition: background-color var(--t-1, 120ms); }
  .on .box { background: var(--invert-bg); color: var(--invert-ink); box-shadow: none; }
  .row:has(input:focus-visible) { outline: 2px solid var(--light); outline-offset: -2px; }
  .title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .row .num:last-child { text-align: right; }
  .empty { padding: 16px 0; }
  .acts { display: flex; justify-content: flex-end; gap: 8px; }
  @container (max-width: 520px) { .date { display: none; } .row { grid-template-columns: 20px minmax(0, 1fr) 52px; } }
</style>
