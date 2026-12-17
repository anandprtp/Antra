<script lang="ts">
  // Library playlists: cover, name, owner and size, an auto-sync switch (C7-R7) and Preview. Long libraries get a
  // filter and are drawn 60 rows at a time.
  import Cover from '../cover/Cover.svelte';
  import Icon from '../ui/Icon.svelte';
  import SyncToggle from './SyncToggle.svelte';
  import { TrackPlaylist, SetTrackedEnabled } from '../../lib/api';
  import { setSync, trackedFor, canSync, type LibPlaylist, type Tracked } from '../../lib/mylibrary';
  import { openLink } from '../../lib/openLink';
  import { toast } from '../../lib/toast';
  import { t } from '../../lib/i18n';

  // syncReady: the tracked list loaded, so a switch shows the truth (else switching on would re-track a tracked playlist)
  let { playlists, tracked, syncReady = true, onsynced }: { playlists: LibPlaylist[]; tracked: Tracked[]; syncReady?: boolean; onsynced: () => void } = $props();
  let q = $state('');
  let shown = $state(60);
  let busy = $state<Record<string, boolean>>({});
  const list = $derived(q.trim() ? playlists.filter((p) => p.Name.toLowerCase().includes(q.trim().toLowerCase())) : playlists);

  async function sync(p: LibPlaylist, on: boolean) {
    busy[p.URL] = true;
    try {
      await setSync(p.URL, on, tracked, { track: TrackPlaylist, setEnabled: SetTrackedEnabled });
      toast(on ? t('mylibrary.sync_on', { name: p.Name }) : t('mylibrary.sync_off', { name: p.Name }));
      onsynced();
    } catch {
      toast(t('mylibrary.sync_failed', { name: p.Name }), { tone: 'error' });
    } finally { busy[p.URL] = false; }
  }
</script>

{#if playlists.length > 12}
  <label class="filter">
    <Icon name="search" size={16} />
    <span class="sr-only">{t('mylibrary.filter_playlists')}</span>
    <input class="t-14" type="search" bind:value={q} placeholder={t('mylibrary.filter_playlists')} autocomplete="off" spellcheck="false" />
  </label>
{/if}
{#if !list.length}
  <p class="t-14 ink-3 empty">{q ? t('mylibrary.no_match', { q }) : t('mylibrary.no_playlists')}</p>
{:else}
  <ul class="rows">
    {#each list.slice(0, shown) as p (p.ID || p.URL)}
      {@const tr = trackedFor(p.URL, tracked)}
      <li class="row">
        <Cover src={p.ImageURL.startsWith('https://') ? p.ImageURL : ''} size={48} />
        <div class="meta">
          <p class="t-14 name" title={p.Name}><bdi>{p.Name}</bdi></p>
          <p class="t-12 ink-3 sub">{[p.Owner, t('mylibrary.tracks', { count: p.TrackCount, n: p.TrackCount.toLocaleString() }), p.Algorithmic ? t('mylibrary.changes_daily') : ''].filter(Boolean).join(' · ')}</p>
        </div>
        {#if canSync(p, tr)}
          <SyncToggle on={!!tr?.SyncEnabled} busy={!!busy[p.URL]} disabled={!syncReady} label={t('mylibrary.sync_label', { name: p.Name })} onchange={(v) => sync(p, v)} />
        {:else}
          <span class="t-12 ink-3 nosync" data-tip={t('mylibrary.no_sync_generated')}>{t('mylibrary.no_sync_short')}</span>
        {/if}
        <button class="btn quiet" onclick={() => openLink(p.URL)} aria-label={t('mylibrary.preview_named', { name: p.Name })}><Icon name="download" size={16} /><span class="lbl">{t('mylibrary.preview')}</span></button>
      </li>
    {/each}
  </ul>
  {#if list.length > shown}<button class="btn more" onclick={() => (shown += 60)}>{t('mylibrary.show_more', { count: list.length - shown })}</button>{/if}
{/if}

<style>
  .filter { display: flex; align-items: center; gap: 8px; height: 36px; padding: 0 12px; border-radius: var(--r-input); background: var(--raised); color: var(--ink-3); max-width: 320px; margin-bottom: 12px; }
  .filter:focus-within { outline: 2px solid var(--light); }
  .filter input { flex: 1; min-width: 0; border: 0; background: transparent; color: var(--ink); height: 100%; }
  .filter input:focus-visible { outline: none; }
  .rows { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
  .row { display: grid; grid-template-columns: 48px minmax(0, 1fr) auto auto; align-items: center; gap: 14px; min-height: var(--row-h, 56px); padding: 6px 8px; margin: 0 -8px; border-radius: 12px; }
  .row:hover { background: var(--hover); }
  .meta { min-width: 0; }
  .name, .sub { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .name { font-weight: 500; }
  .empty { padding: 24px 0; }
  .more { margin-top: 12px; }
  .nosync { padding: 0 10px; white-space: nowrap; }
  /* narrow: Preview keeps its icon (the only way to open the playlist), the word goes */
  @container (max-width: 640px) { .row .lbl { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); } }
</style>
