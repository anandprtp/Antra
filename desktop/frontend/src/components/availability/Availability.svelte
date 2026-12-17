<script lang="ts">
  // Album availability (Tools tab): paste a Spotify or Deezer album link, see the countries where it plays. Each
  // country reads by its icon and its words; the colour only repeats them.
  import { createLookup, filterCountries, stateInfo, tally, STATE_IDS, type Availability } from '../../lib/availability';
  import { AlbumAvailability } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import Icon from '../ui/Icon.svelte';
  import Field from '../ui/Field.svelte';
  import Segmented from '../settings/Segmented.svelte';

  // kept across tab switches for this session
  const look = createLookup({ AlbumAvailability: (l) => AlbumAvailability(l) as never });
  let link = $state(last.link);
  let res = $state<Availability | null>(last.res);
  let err = $state('');
  let busy = $state(false);
  let q = $state('');
  let show = $state('all');
  let artFailed = $state(false);

  async function check(e?: Event) {
    e?.preventDefault();
    err = '';
    busy = true;
    const r = await look.check(link);
    if (!r) return; // a newer check is running
    busy = false;
    if (r.err) { err = r.err; res = null; last.res = null; return; } // never leave the old album under a new error
    res = r.a; q = ''; show = 'all'; artFailed = false;
    last.link = link; last.res = r.a;
  }
  const list = $derived(res ? filterCountries(res.countries ?? [], q, show) : []);
  const tl = $derived(res ? tally(res.countries ?? []) : null);
  const opts = $derived(tl ? [{ id: 'all', label: t('tools.availability.all', { n: tl.total }) },
    ...STATE_IDS.filter((s) => tl[s] > 0).map((s) => ({ id: s, label: `${stateInfo(s).label} ${tl[s]}` }))] : []);
  const art = $derived(res?.artUrl?.startsWith('https://') ? res.artUrl : '');
</script>

<script lang="ts" module>
  const last: { link: string; res: Availability | null } = { link: '', res: null };
</script>

<div class="av">
  <form class="ask" onsubmit={check}>
    <Field label={t('tools.availability.label')} bind:value={link} placeholder={t('tools.availability.placeholder')} error={err}>
      {#snippet after()}<button class="btn primary" type="submit" disabled={!link.trim()}>{t('tools.availability.check')}</button>{/snippet}
    </Field>
  </form>

  {#if busy}
    <div class="wait" aria-busy="true">
      <p class="t-14 ink-2" role="status">{t('tools.availability.loading')}</p>
      <div class="head"><div class="skel art live"></div><div class="lines"><div class="skel l1 live"></div><div class="skel l2 live"></div><div class="skel l3 live"></div></div></div>
      <div class="grid">{#each Array(24) as _, i (i)}<div class="skel cell live"></div>{/each}</div>
    </div>
  {:else if res && tl}
    <section class="head" aria-labelledby="av-title">
      {#if art && !artFailed}<img class="art" src={art} alt="" width="132" height="132" onerror={() => (artFailed = true)} />{:else}<div class="art blank"><Icon name="disc" size={32} /></div>{/if}
      <div class="lines">
        <h2 id="av-title" class="t-22">{res.title || '—'}</h2>
        {#if res.artist}<p class="t-16 ink-2">{res.artist}</p>{/if}
        <dl class="meta t-14">
          {#if res.label}<div><dt class="ink-3">{t('tools.availability.label_l')}</dt><dd>{res.label}</dd></div>{/if}
          {#if res.upc}<div><dt class="ink-3">{t('tools.availability.upc')}</dt><dd class="num sel">{res.upc}</dd></div>{/if}
        </dl>
        <p class="t-16 big num"><Icon name="globe" size="s" />{t('tools.availability.tally', { ok: tl.ok, total: tl.total })}</p>
      </div>
    </section>

    <div class="filters">
      <div class="search"><Field label={t('tools.availability.filter')} hideLabel bind:value={q} placeholder={t('tools.availability.filter_ph')} /></div>
      {#if opts.length > 2}<Segmented label={t('tools.availability.show')} value={show} options={opts} onchange={(v) => (show = v)} />{/if}
    </div>

    {#if list.length}
      <ul class="grid">
        {#each list as c (c.code)}
          {@const s = stateInfo(c.state)}
          <li class="cell {s.tone}" title="{c.name}: {s.label}">
            <Icon name={s.icon} size="s" label={s.label} />
            <span class="t-14 cn">{c.name}</span>
            <span class="t-12 cc num">{c.code}</span>
          </li>
        {/each}
      </ul>
    {:else}
      <p class="t-14 ink-3 none">{t('tools.availability.none')}</p>
    {/if}

    {#if res.notes?.length}
      <section class="notes" aria-labelledby="av-notes">
        <h3 id="av-notes" class="t-12 ink-3">{t('tools.availability.notes')}</h3>
        <ul>{#each res.notes as n, i (i)}<li class="t-14 ink-2">{n}</li>{/each}</ul>
      </section>
    {/if}
  {:else}
    <div class="empty">
      <Icon name="globe" size={28} />
      <p class="t-16">{t('tools.availability.intro')}</p>
    </div>
  {/if}
</div>

<style>
  .av { display: flex; flex-direction: column; gap: 24px; min-width: 0; }
  .ask { max-width: 760px; }
  .empty { display: flex; flex-direction: column; align-items: flex-start; gap: 12px; padding: 40px 44px; background: var(--surface); border-radius: 20px; color: var(--ink-2); }
  .empty :global(.icon) { color: var(--light); }
  .empty p { max-width: 52ch; color: var(--ink); }

  .head { display: flex; gap: 24px; align-items: center; min-width: 0; }
  .art { width: 132px; height: 132px; border-radius: var(--r-cover-m); object-fit: cover; flex: none; background: var(--surface); }
  .art.blank { display: grid; place-items: center; color: var(--ink-3); }
  .lines { display: flex; flex-direction: column; gap: 6px; min-width: 0; flex: 1; }
  .lines h2 { overflow-wrap: anywhere; }
  .meta { display: flex; gap: 20px; margin: 4px 0 0; flex-wrap: wrap; }
  .meta div { display: flex; gap: 6px; }
  .meta dd { margin: 0; }
  .sel { user-select: text; }
  .big { display: inline-flex; align-items: center; gap: 8px; margin-top: 6px; font-weight: 600; }
  .big :global(.icon) { color: var(--positive); }

  .filters { display: flex; gap: 12px; align-items: center; flex-wrap: wrap; }
  .search { width: 240px; }

  .grid { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(176px, 1fr)); gap: 6px; }
  .cell { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 8px; height: 40px; padding: 0 12px; border-radius: 10px; background: var(--surface); }
  .cn { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink); }
  .cc { color: var(--ink-3); }
  .cell.positive :global(.icon) { color: var(--positive); }
  .cell.caution :global(.icon) { color: var(--caution); }
  .cell.negative :global(.icon) { color: var(--negative); }
  .cell.negative .cn { color: var(--ink-2); }
  .cell.muted :global(.icon) { color: var(--ink-3); }
  .none { padding: 16px 0; }

  .notes h3 { font-weight: 500; margin-bottom: 8px; }
  .notes ul { margin: 0; padding-left: 18px; display: flex; flex-direction: column; gap: 4px; max-width: 80ch; }

  .wait { display: flex; flex-direction: column; gap: 20px; }
  .skel { background: var(--surface); border-radius: 10px; }
  .skel.art { width: 132px; height: 132px; border-radius: var(--r-cover-m); flex: none; }
  .l1 { height: 24px; width: 50%; } .l2 { height: 18px; width: 30%; } .l3 { height: 16px; width: 40%; }
  .skel.cell { height: 40px; }
  .live { animation: breathe 1.6s var(--ease-in-out, ease) infinite; }
  @keyframes breathe { 50% { opacity: .55; } }
  :global(:root[data-motion='still']) .live { animation: none; }
  @media (prefers-reduced-motion: reduce) { .live { animation: none; } }
</style>
