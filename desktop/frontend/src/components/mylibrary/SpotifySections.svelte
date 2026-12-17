<script lang="ts">
  // Saved albums (open in Preview) and followed artists (open their discography), as cover grids.
  import Cover from '../cover/Cover.svelte';
  import { go } from '../../lib/route';
  import { openLink } from '../../lib/openLink';
  import { artistRoute, type LibAlbum, type LibArtist } from '../../lib/mylibrary';
  import { t } from '../../lib/i18n';

  let { albums = null, artists = null }: { albums?: LibAlbum[] | null; artists?: LibArtist[] | null } = $props();
  let shown = $state(48);
  const art = (u: string) => (u?.startsWith('https://') ? u : '');
</script>

{#if albums}
  {#if !albums.length}<p class="t-14 ink-3 empty">{t('mylibrary.no_albums')}</p>
  {:else}
    <ul class="grid">
      {#each albums.slice(0, shown) as a (a.ID || a.URL)}
        <li><button class="tile" onclick={() => openLink(a.URL)} aria-label={t('mylibrary.preview_named', { name: a.Name })}>
          <Cover src={art(a.ImageURL)} form="tilt" radius="var(--r-cover-m)" />
          <span class="t-14 name"><bdi>{a.Name}</bdi></span>
          <span class="t-12 ink-3 sub"><bdi>{a.Artists}</bdi>{a.Year ? ` · ${a.Year}` : ''}</span>
        </button></li>
      {/each}
    </ul>
    {#if albums.length > shown}<button class="btn more" onclick={() => (shown += 48)}>{t('mylibrary.show_more', { count: albums.length - shown })}</button>{/if}
  {/if}
{:else if artists}
  {#if !artists.length}<p class="t-14 ink-3 empty">{t('mylibrary.no_artists')}</p>
  {:else}
    <ul class="grid people">
      {#each artists.slice(0, shown) as a (a.ID)}
        <li><button class="tile" onclick={() => go('artist', artistRoute('spotify', a.ID))} aria-label={t('mylibrary.artist_named', { name: a.Name })}>
          <Cover src={art(a.ImageURL)} radius="50%" />
          <span class="t-14 name"><bdi>{a.Name}</bdi></span>
        </button></li>
      {/each}
    </ul>
    {#if artists.length > shown}<button class="btn more" onclick={() => (shown += 48)}>{t('mylibrary.show_more', { count: artists.length - shown })}</button>{/if}
  {/if}
{/if}

<style>
  .grid { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(156px, 1fr)); gap: 28px 20px; }
  .people { grid-template-columns: repeat(auto-fill, minmax(132px, 1fr)); }
  .tile { display: flex; flex-direction: column; gap: 4px; width: 100%; text-align: left; border-radius: var(--r-cover-m); }
  .people .tile { align-items: center; text-align: center; }
  .tile :global(.cover) { width: 100%; margin-bottom: 8px; }
  .name, .sub { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .name { font-weight: 500; color: var(--ink); }
  .tile:hover .name { text-decoration: underline; text-underline-offset: 3px; }
  .empty { padding: 24px 0; }
  .more { margin-top: 20px; }
</style>
