<script lang="ts">
  // Search (C7 Task 9, from Antra-GO's views/Search.svelte): one catalogue (Spotify or Apple Music) and one kind at a time.
  // Results as you type (300 ms quiet); a song or release goes to the Download screen's preview, an artist opens its
  // discography picker. Untrusted titles are text, never HTML.
  import { onMount, untrack } from 'svelte';
  import Icon from '../../components/ui/Icon.svelte';
  import Cover from '../../components/cover/Cover.svelte';
  import Card from '../../components/home/Card.svelte';
  import Segmented from '../../components/settings/Segmented.svelte';
  import { SearchCatalog } from '../../lib/api';
  import { createSearch, openRow, loadChoice, saveChoice, KINDS, SOURCES, type Kind, type Source, type SearchState, type Row } from '../../lib/catalog';
  import { openLink } from '../../lib/openLink';
  import { go } from '../../lib/route';
  import { clock } from '../../lib/account';
  import { t } from '../../lib/i18n';

  const ls = typeof localStorage === 'undefined' ? undefined : localStorage;
  let text = $state('');
  let kind = $state(loadChoice(ls, 'kind') as Kind);
  let source = $state(loadChoice(ls, 'source') as Source);
  let st = $state<SearchState>({ status: 'idle', q: '', kind: untrack(() => kind), source: '', rows: [], note: '' });
  let field: HTMLInputElement;

  const search = createSearch((q, k, s) => SearchCatalog(q, k, s), (s) => (st = s));
  $effect(() => { search.set(text, kind, source); });
  onMount(() => { field.focus(); return () => search.dispose(); });

  const kinds = KINDS.map((id) => ({ id, label: t(`search.kind.${id}`) }));
  const sources = SOURCES.map((id) => ({ id, label: t(`search.source.${id}`) }));
  function setKind(id: string) { kind = id as Kind; saveChoice(ls, 'kind', id); }
  function setSource(id: string) { source = id as Source; saveChoice(ls, 'source', id); }
  const sourceName = (s: string) => (s === 'apple' || s === 'spotify' ? t(`search.source.${s}`) : s);
  const open = (r: Row) => openRow(r, st.source, { go, openLink });
  const sub = (r: Row) => [r.Artist, r.Year].filter(Boolean).join(' · ');

  let page: HTMLDivElement;
  function fieldKey(e: KeyboardEvent) {
    if (e.key === 'ArrowDown') { const f = page.querySelector<HTMLElement>('.res button'); if (f) { e.preventDefault(); f.focus(); } }
    else if (e.key === 'Escape' && text) { e.preventDefault(); text = ''; }
  }
  // ↑/↓ walk the song rows; ↑ from the first returns to the field
  function listKey(e: KeyboardEvent) {
    if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return;
    const rows = [...page.querySelectorAll<HTMLElement>('.song')];
    const i = rows.indexOf(document.activeElement as HTMLElement);
    if (i < 0) return;
    e.preventDefault();
    if (e.key === 'ArrowUp' && i === 0) field.focus(); else rows[i + (e.key === 'ArrowDown' ? 1 : -1)]?.focus();
  }
</script>

<div class="search" bind:this={page}>
  <h1 class="sr-only">{t('search.title')}</h1>
  <div class="field">
    <Icon name="search" size={22} />
    <input bind:this={field} bind:value={text} onkeydown={fieldKey} class="t-22" type="search" spellcheck="false" autocomplete="off"
      placeholder={t('search.placeholder')} aria-label={t('search.placeholder')} />
    {#if st.status === 'loading'}<span class="busy t-12 ink-3" role="status">{t('search.searching')}</span>{/if}
    {#if text}<button class="icon-btn" aria-label={t('search.clear')} onclick={() => { text = ''; field.focus(); }}><Icon name="x" size={18} /></button>{/if}
  </div>

  <div class="bar">
    <Segmented value={kind} options={kinds} label={t('search.kind_label')} onchange={setKind} />
    <Segmented value={source} options={sources} label={t('search.source_label')} onchange={setSource} />
    {#if st.status === 'done' && st.rows.length}
      <p class="count t-14 ink-3 num">{t('search.results', { count: st.rows.length })} {t('search.from', { source: sourceName(st.source) })}</p>
    {/if}
  </div>

  {#if st.status === 'idle'}
    <div class="intro">
      <p class="t-16 ink-2">{t('search.intro')}</p>
      <p class="t-14 ink-3">{t('search.intro_artist')}</p>
      <button class="btn" onclick={() => go('discover')}><Icon name="sparkles" size={16} />{t('search.browse')}</button>
    </div>
  {:else if st.status === 'error'}
    <div class="msg" role="alert">
      <p class="t-16">{st.note}</p>
      <button class="btn" onclick={() => search.retry()}><Icon name="retry" size={16} />{t('search.try_again')}</button>
    </div>
  {:else if st.status === 'loading'}
    <div class="skel" aria-hidden="true">
      {#if st.kind === 'song'}
        {#each { length: 7 } as _, i}<div class="sk-row"><span class="b sq"></span><span class="b" style:width="{44 - i * 4}%"></span></div>{/each}
      {:else}
        <div class="grid" class:artists={st.kind === 'artist'}>{#each { length: 10 } as _}<div><span class="b cover" class:round={st.kind === 'artist'}></span><span class="b ln"></span></div>{/each}</div>
      {/if}
    </div>
  {:else if !st.rows.length}
    <p class="t-16 ink-2 msg">{t('search.nothing', { q: st.q })}</p>
  {:else}
    {#if st.note}<p class="note t-14" role="status"><Icon name="info" size={16} />{st.note}</p>{/if}
    <div class="res">
      {#if st.kind === 'song'}
        <!-- svelte-ignore a11y_no_noninteractive_element_interactions (↑/↓ move focus between the row buttons inside) -->
        <ol class="songs" onkeydown={listKey}>
          {#each st.rows as r, i (r.ID + ':' + i)}
            <li>
              <button class="song" onclick={() => open(r)} aria-label={t('search.open', { title: `${r.Title}, ${r.Artist}` })}>
                <Cover src={r.ArtURL.startsWith('https://') ? r.ArtURL : ''} size={44} />
                <span class="tx">
                  <bdi class="tt t-14" title={r.Title}>{r.Title}</bdi>
                  <span class="t-12 ink-2 sa">{#if r.Explicit}<span class="e" title={t('search.explicit')}>E</span>{/if}<bdi>{r.Artist}</bdi></span>
                </span>
                <bdi class="al t-14 ink-2" title={r.Album}>{r.Album}</bdi>
                <span class="t-12 ink-3 num yr">{r.Year}</span>
                <time class="t-12 ink-3 num">{r.DurationMs ? clock(r.DurationMs) : ''}</time>
              </button>
            </li>
          {/each}
        </ol>
      {:else}
        <div class="grid" class:artists={st.kind === 'artist'}>
          {#each st.rows as r, i (r.ID + ':' + i)}
            <Card title={r.Title} sub={st.kind === 'album' ? sub(r) : ''} art={r.ArtURL} size={0} round={st.kind === 'artist'}
              label={st.kind === 'artist' ? t('search.open_artist', { title: r.Title }) : t('search.open', { title: `${r.Title}, ${sub(r)}` })} onopen={() => open(r)} />
          {/each}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .search { padding: 8px 0 32px; max-width: 1120px; }
  .field { display: flex; align-items: center; gap: 12px; height: 60px; padding: 0 10px 0 18px; border-radius: var(--r-input); background: var(--surface); color: var(--ink-3); max-width: 880px; }
  .field:focus-within { color: var(--ink-2); }
  input { flex: 1; min-width: 0; height: 100%; background: transparent; border: 0; color: var(--ink); font: inherit; font-weight: 500; }
  input::placeholder { color: var(--ink-3); font-weight: 400; }
  input:focus-visible { outline: none; box-shadow: none; }
  .field:has(input:focus-visible) { outline: 2px solid var(--light); outline-offset: 2px; }
  input::-webkit-search-cancel-button { display: none; }
  .busy { white-space: nowrap; }
  /* a fast answer never flashes "Searching" or a skeleton: they show only after 120 ms */
  .busy, .skel { animation: late var(--t-1, 120ms) var(--ease-out, ease) 120ms both; }
  @keyframes late { from { opacity: 0; } }
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: 12px 16px; margin-top: 16px; }
  .count { margin-left: auto; }
  .intro { margin-top: 40px; max-width: 60ch; display: flex; flex-direction: column; align-items: flex-start; gap: 8px; }
  .intro .btn { margin-top: 16px; }
  .msg { margin-top: 40px; display: flex; flex-direction: column; align-items: flex-start; gap: 14px; max-width: 60ch; }
  .note { margin-top: 24px; display: flex; align-items: center; gap: 8px; padding: 10px 14px; border-radius: 10px; background: var(--surface); color: var(--ink-2); max-width: 880px; }
  .note :global(.icon) { flex: none; color: var(--ink-3); }
  .res { margin-top: 24px; }
  .songs { list-style: none; margin: 0; padding: 0; }
  .song { width: 100%; display: grid; grid-template-columns: 44px minmax(0, 2fr) minmax(0, 1.4fr) 44px 48px; align-items: center; gap: 16px;
    height: 60px; padding: 0 12px 0 8px; border-radius: 10px; text-align: left; content-visibility: auto; contain-intrinsic-size: auto 60px; }
  .song:hover { background: var(--surface); }
  .tx { display: flex; flex-direction: column; min-width: 0; }
  .tt, .sa, .al { display: block; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; unicode-bidi: isolate; }
  .tt { font-weight: 500; color: var(--ink); }
  .e { display: inline-grid; place-items: center; width: 15px; height: 15px; margin-right: 6px; border-radius: 3px; background: var(--raised); color: var(--ink-2); font-size: 10px; font-weight: 600; vertical-align: 1px; }
  .yr, time { text-align: right; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(164px, 1fr)); gap: 28px 20px; }
  .grid.artists { grid-template-columns: repeat(auto-fill, minmax(144px, 1fr)); }
  .skel { margin-top: 24px; }
  .b { display: block; height: 14px; border-radius: 6px; background: var(--raised); }
  .sk-row { height: 60px; display: grid; grid-template-columns: 44px 1fr; align-items: center; gap: 16px; padding-left: 8px; }
  .b.sq { width: 44px; height: 44px; border-radius: var(--r-cover-s); }
  .b.cover { aspect-ratio: 1; height: auto; border-radius: var(--r-cover-s); margin-bottom: 12px; }
  .b.cover.round { border-radius: 50%; }
  .b.ln { width: 70%; }
  @media (prefers-reduced-motion: reduce) { .busy, .skel { animation: none; } }
  :global(:root[data-motion='still']) .busy, :global(:root[data-motion='still']) .skel { animation: none; }
  @container (max-width: 760px) { .song { grid-template-columns: 44px minmax(0, 1fr) 48px; } .al, .yr { display: none; } }
</style>
