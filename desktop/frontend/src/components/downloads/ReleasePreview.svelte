<script lang="ts">
  // One previewed release (the old ReleasePreview's flow in Antra-GO's "found" card look): cover, kind, title, artist,
  // pick tracks (Select all), 30-second previews through the one shared player, Download now (queues exactly the picked
  // rows) and Cancel (drops the card).
  import Icon from '../ui/Icon.svelte';
  import Cover from '../cover/Cover.svelte';
  import { clock, type ReleaseView, type TrackView } from '../../lib/account';
  import { PreviewAudio } from '../../lib/api';
  import { serviceName } from '../../lib/downloads';
  import { player, togglePreview } from '../../lib/player.svelte';
  import { t } from '../../lib/i18n';

  let { release, ondownload, oncancel }: { release: ReleaseView; ondownload: (rowIds: string[]) => Promise<void> | void; oncancel: () => void } = $props();

  // the parent keys each card by release id, so the initial value is the only one
  // svelte-ignore state_referenced_locally
  let picked = $state<Record<string, boolean>>(Object.fromEntries(release.Tracks.map((x) => [x.RowID, true])));
  let busy = $state(false);
  const count = $derived(release.Tracks.filter((x) => picked[x.RowID]).length);
  const total = $derived(release.Tracks.reduce((s, x) => s + (x.DurationMs || 0), 0));
  const kind = $derived(['album', 'playlist', 'track'].includes(release.Kind) ? t(`downloads.preview.kind.${release.Kind}`) : release.Kind);
  const service = $derived(serviceName(release.Service));
  const head = $derived(service ? t('downloads.preview.from', { kind, service }) : kind);

  // rows without their own preview URL ask Go on the first click (Deezer by ISRC, then iTunes); '' = none found
  let known = $state<Record<string, string>>({});
  let looking = $state('');
  async function play(x: TrackView) {
    let u: string | undefined = x.PreviewURL || known[x.RowID];
    if (u === undefined) {
      looking = x.RowID;
      try { u = await PreviewAudio(release.ID, x.RowID); } catch { u = ''; } finally { looking = ''; }
      known[x.RowID] = u;
    }
    if (u) togglePreview(u);
  }

  function all(on: boolean) { for (const x of release.Tracks) picked[x.RowID] = on; }
  async function go() {
    busy = true;
    try { await ondownload(release.Tracks.filter((x) => picked[x.RowID]).map((x) => x.RowID)); } finally { busy = false; }
  }
</script>

<section class="found" aria-labelledby="p-{release.ID}">
  <header class="fh">
    <Cover src={release.ArtURL.startsWith('https://') ? release.ArtURL : ''} size={96} radius="var(--r-cover-s)" eager />
    <div class="fm">
      <p class="t-12 ink-3">{head}</p>
      <h2 class="t-16" id="p-{release.ID}" title={release.Title}><bdi>{release.Title}</bdi></h2>
      {#if release.Artist}<p class="t-14 ink-2 by"><bdi>{release.Artist}</bdi></p>{/if}
      {#if release.Tracks.length}<p class="t-12 ink-3 num">{t('downloads.preview.selected', { count, total: release.Tracks.length })} · {clock(total)}{release.Date ? ' · ' + release.Date : ''}</p>
      {:else}<p class="t-14 warn" role="alert">{t('downloads.preview.empty')}</p>{/if}
      {#if release.Truncated}<p class="t-12 warn">{release.Note || t('downloads.preview.truncated')}</p>{/if}
    </div>
    <div class="fa">
      <button class="btn quiet" onclick={oncancel}>{t('downloads.preview.cancel')}</button>
      {#if release.Tracks.length}<button class="btn primary" disabled={busy || count === 0} onclick={() => void go()}><Icon name="download" size={16} />{t('downloads.preview.download')}</button>{/if}
    </div>
  </header>
  {#if release.Tracks.length}
  <label class="all t-14"><input type="checkbox" checked={count === release.Tracks.length} indeterminate={count > 0 && count < release.Tracks.length}
    onchange={(e) => all(e.currentTarget.checked)} /> {t('downloads.preview.select_all')}</label>
  <ol class="list scroll">
    {#each release.Tracks as x, i (x.RowID)}
      {@const u = x.PreviewURL || known[x.RowID] || ''}
      {@const none = !x.PreviewURL && known[x.RowID] === ''}
      <li>
        <input type="checkbox" bind:checked={picked[x.RowID]} aria-label={t('downloads.preview.select', { title: x.Title })} />
        <span class="n num t-12 ink-3">{i + 1}</span>
        <button class="icon-btn play" disabled={none} aria-busy={looking === x.RowID}
          aria-label={u && player.url === u ? t('downloads.preview.stop') : none ? t('downloads.preview.none', { title: x.Title }) : t('downloads.preview.play', { title: x.Title })}
          title={none ? t('downloads.preview.none', { title: x.Title }) : undefined}
          onclick={() => play(x)}><Icon name={u && player.url === u ? 'stop' : 'play'} size={14} /></button>
        <span class="tx">
          <bdi class="tt t-14" title={x.Title}>{x.Title}</bdi>
          <span class="t-12 ink-2 sub"><bdi>{x.Artist}</bdi>{#if x.Explicit}{' · '}{t('downloads.preview.explicit')}{/if}{#if !x.HasISRC}{' · '}{t('downloads.preview.no_isrc')}{:else if x.Guessed}{' · '}{t('downloads.preview.guessed')}{/if}</span>
        </span>
        <span class="t-12 ink-3 num">{x.DurationMs ? clock(x.DurationMs) : ''}</span>
      </li>
    {/each}
  </ol>
  {/if}
</section>

<style>
  .found { margin-top: 16px; padding: 12px 16px 12px 12px; border-radius: 14px; background: var(--surface);
    animation: rise var(--t-3, 320ms) var(--ease-out, ease) both; }
  .fh { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 20px; align-items: center; }
  .fm { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .fm h2 { font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .by { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .warn { color: var(--negative); }
  .fa { display: flex; gap: 6px; }
  .all { display: flex; gap: 8px; align-items: center; margin: 12px 0 4px 4px; color: var(--ink-2); }
  .list { list-style: none; margin: 0; padding: 0; max-height: 360px; overflow: auto; }
  li { display: grid; grid-template-columns: auto 24px 32px minmax(0, 1fr) auto; gap: 8px; align-items: center; min-height: 40px; padding: 0 8px 0 4px; border-radius: 8px;
    content-visibility: auto; contain-intrinsic-size: auto 40px; }
  li:hover { background: var(--hover); }
  .n { text-align: right; }
  .play { width: 32px; height: 32px; }
  .tx { display: flex; flex-direction: column; min-width: 0; }
  .tt, .sub { display: block; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; unicode-bidi: isolate; }
  @keyframes rise { from { opacity: 0; transform: translateY(8px); } to { opacity: 1; transform: none; } }
  :global([data-motion='still']) .found { animation: none; }
  @media (prefers-reduced-motion: reduce) { .found { animation: none; } }
  @container (max-width: 600px) { .fh { grid-template-columns: auto minmax(0, 1fr); } .fa { grid-column: 1 / -1; justify-content: flex-end; } }
</style>
