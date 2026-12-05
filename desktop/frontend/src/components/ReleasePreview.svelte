<script lang="ts" module>
  export type RowState = { state: string; pct: number; info: string }
</script>

<script lang="ts">
  import { clock, type ReleaseView } from '../lib/account'
  import { player, togglePreview } from '../lib/player.svelte'

  let { release, rows, busy, running, ondownload, oncancel }: {
    release: ReleaseView
    rows: Record<string, RowState>
    busy: boolean
    running: boolean
    ondownload: (rowIds: string[]) => void
    oncancel: () => void
  } = $props()

  // the parent keys each card by release id, so the initial value is the only one
  // svelte-ignore state_referenced_locally
  let picked = $state<Record<string, boolean>>(Object.fromEntries(release.Tracks.map((t) => [t.RowID, true])))
  let count = $derived(release.Tracks.filter((t) => picked[t.RowID]).length)
  let total = $derived(release.Tracks.reduce((s, t) => s + (t.DurationMs || 0), 0))
  const kinds: Record<string, string> = { album: 'Album', playlist: 'Playlist', track: 'Track' }

  function all(on: boolean) { for (const t of release.Tracks) picked[t.RowID] = on }
  function label(r: RowState | undefined): string {
    if (!r) return ''
    if (r.state === 'downloading') return r.pct ? `${r.pct}%` : 'downloading'
    return r.info ? `${r.state}: ${r.info}` : r.state
  }
</script>

<article>
  <header>
    {#if release.ArtURL.startsWith('https://')}<img src={release.ArtURL} alt="" width="96" height="96" />{/if}
    <div class="head">
      <span class="dim">{kinds[release.Kind] ?? release.Kind}{release.Service && release.Service !== 'file' ? ' from ' + release.Service : ''}</span>
      <strong>{release.Title}</strong>
      {#if release.Artist}<span>{release.Artist}</span>{/if}
      <span class="dim">{count} of {release.Tracks.length} selected · {clock(total)}{release.Date ? ' · ' + release.Date : ''}</span>
      {#if release.Truncated}<span class="warn">{release.Note || 'Only part of this list was loaded.'}</span>{/if}
    </div>
    <div class="acts">
      {#if running}
        <button onclick={oncancel}>Cancel</button>
      {:else}
        <button class="primary" disabled={busy || count === 0}
          onclick={() => ondownload(release.Tracks.filter((t) => picked[t.RowID]).map((t) => t.RowID))}>Download now</button>
      {/if}
    </div>
  </header>
  <label class="all"><input type="checkbox" checked={count === release.Tracks.length} disabled={busy}
    onchange={(e) => all(e.currentTarget.checked)} /> Select all</label>
  <ol>
    {#each release.Tracks as t (t.RowID)}
      <li class:failed={rows[t.RowID]?.state === 'failed'}>
        <input type="checkbox" bind:checked={picked[t.RowID]} disabled={busy} aria-label={'Select ' + t.Title} />
        {#if t.PreviewURL}
          <button class="play" onclick={() => togglePreview(t.PreviewURL)} aria-label={player.url === t.PreviewURL ? 'Stop preview' : 'Play preview'}>
            {player.url === t.PreviewURL ? '■' : '▶'}
          </button>
        {:else}<span class="play"></span>{/if}
        <span class="title">{t.Title}{t.Explicit ? ' (E)' : ''}<span class="dim"> {t.Artist}</span></span>
        {#if !t.HasISRC}<span class="dim small">No ISRC: direct sources only</span>{:else if t.Guessed}<span class="dim small">ISRC guessed</span>{/if}
        <span class="dim small state">{label(rows[t.RowID])}</span>
        <span class="dim">{t.DurationMs ? clock(t.DurationMs) : ''}</span>
      </li>
    {/each}
  </ol>
</article>

<style>
  article { border: 1px solid var(--border); border-radius: var(--radius); padding: var(--s4); display: grid; gap: var(--s3); }
  header { display: flex; gap: var(--s4); align-items: flex-start; }
  img { border-radius: var(--radius); object-fit: cover; }
  .head { flex: 1; display: grid; gap: var(--s1); min-width: 0; }
  ol { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--s1); max-height: 360px; overflow: auto; }
  li { display: flex; align-items: center; gap: var(--s2); }
  .title { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .play { width: 28px; padding: 0; flex: none; }
  .small { font-size: var(--fs-sm); }
  .state { min-width: 6em; text-align: right; }
  .dim { color: var(--text-dim); }
  .warn, .failed .state { color: var(--danger); }
  .all { display: flex; gap: var(--s2); align-items: center; }
</style>
