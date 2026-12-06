<script lang="ts">
  import { onMount, onDestroy } from 'svelte'
  import { getSettings, saveSettings, ffmpegFound, FORMATS, pickLibrary, cancelDownload, previewLinks, pickPlaylistFile, downloadSelection,
    cancelPreview, onPreviewProgress, onRow, onSummary, type Prefs, type PreviewResult, type ReleaseView } from '../lib/account'
  import { stopPreview } from '../lib/player.svelte'
  import ReleasePreview, { type RowState } from '../components/ReleasePreview.svelte'

  let { onfinished }: { onfinished: () => void } = $props()

  let library = $state('')
  let prefs = $state<Prefs>({ library: '', format: 'flac', prefer_explicit: true, strict_matching: false, allow_16bit_fallback: true })
  let ff = $state(true)
  let text = $state('')
  let loading = $state(false)
  let progress = $state({ Done: 0, Total: 0 }) // tracks checked while a preview loads
  let releases = $state<ReleaseView[]>([])
  let junk = $state<string[]>([])
  let linkErrors = $state<{ Link: string; Message: string }[]>([])
  let running = $state('') // id of the release downloading
  let rows = $state<Record<string, RowState>>({})
  let summary = $state('')
  let error = $state('')
  let offs: (() => void)[] = []

  onMount(async () => {
    prefs = await getSettings()
    library = prefs.library
    ff = await ffmpegFound()
    offs = [
      onPreviewProgress((p) => { if (loading) progress = p }),
      onRow((e) => {
        const info = e.Kind === 'no_ffmpeg' ? 'This format needs FFmpeg. Install FFmpeg and try again.'
          : e.Kind === 'signed_out' ? 'signed out' : e.Kind === 'daily_limit' ? "today's free limit reached"
          : e.State === 'failed' ? e.Err : e.Result ? (e.Result.Skipped ? 'already in library' : [e.Result.Source, e.Result.Format].filter(Boolean).join(', ')) : ''
        const notes = (e.Notes ?? []).join('. ') // saved, but something after saving went wrong
        rows[e.RowID] = { state: e.State, pct: e.Total > 0 ? Math.round((100 * e.Done) / e.Total) : 0, info: notes ? (info ? info + '. ' : '') + notes : info }
      }),
      onSummary((s) => {
        if (s.Cancelled) for (const [id, r] of Object.entries(rows)) if (r.state === 'waiting' || r.state === 'downloading') rows[id] = { state: 'cancelled', pct: 0, info: '' }
        summary = `${s.Cancelled ? 'Cancelled. ' : ''}Saved ${s.Done}, already in library ${s.Skipped}, failed ${s.Failed}.` +
          (s.DailyLimit ? ` ${s.DailyLimit} ${s.DailyLimit === 1 ? 'track' : 'tracks'} hit today's free limit.` : '') +
          (s.Reset ? ` The limit resets at ${new Date(s.Reset).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false })} (your local time).` : '') +
          (s.SignedOut ? ' You are signed out. Sign in again.' : '') +
          ((s.Notes ?? []).length ? ' ' + (s.Notes ?? []).join('. ') + '.' : '') +
          ((s.Orphans ?? []).length ? ` No longer in the playlist (not deleted): ${(s.Orphans ?? []).join(', ')}.` : '') +
          ((s.Pruned ?? []).length ? ` Removed (no longer in the playlist): ${(s.Pruned ?? []).join(', ')}.` : '')
        running = ''
        onfinished()
      }),
    ]
  })
  onDestroy(() => { offs.forEach((f) => f()); stopPreview() })

  async function save() { await saveSettings(prefs) }
  async function choose() { const p = await pickLibrary(); if (p) { library = p; prefs.library = p } }
  function show(r: PreviewResult) {
    stopPreview()
    releases = r.Releases ?? []; junk = r.Junk ?? []; linkErrors = r.Errors ?? []; rows = {}
    summary = r.Cancelled ? 'Preview cancelled. Showing what loaded before the cancel.' : ''
  }
  async function load(f: () => Promise<PreviewResult>) {
    error = ''; progress = { Done: 0, Total: 0 }; loading = true
    try { const r = await f(); if (r.Releases || r.Junk || r.Errors) show(r) } catch (e) { error = String(e) } finally { loading = false }
  }
  const preview = () => text.trim() && load(() => previewLinks(text))
  const pickFile = () => load(pickPlaylistFile)
  async function start(id: string, rowIds: string[]) {
    error = ''; summary = ''; rows = {}
    running = id // set first so a fast summary is never overwritten
    try { await downloadSelection(id, rowIds) } catch (e) { error = String(e); running = '' }
  }
</script>

<main>
  <section>
    <span class="dim">Music folder</span>
    <code>{library || 'not chosen yet'}</code>
    <button onclick={choose} disabled={!!running}>Choose</button>
  </section>
  <section class="links">
    <textarea bind:value={text} rows="4" placeholder="Paste links, one or more per line (Ctrl+Enter to preview)" disabled={loading || !!running}
      onkeydown={(e) => e.key === 'Enter' && e.ctrlKey && !loading && preview()}></textarea>
    <div class="col">
      <button class="primary" onclick={preview} disabled={loading || !!running || !text.trim()}>{loading ? 'Loading...' : 'Preview'}</button>
      <button onclick={pickFile} disabled={loading || !!running}>Playlist file</button>
      {#if loading}<button onclick={cancelPreview}>Cancel</button>{/if}
    </div>
  </section>
  <section>
    <select bind:value={prefs.format} onchange={save} disabled={!!running} aria-label="Format">
      {#each FORMATS as [v, label]}<option value={v}>{label}</option>{/each}
    </select>
    <span class="dim">{ff ? 'FFmpeg found' : 'FFmpeg not found: other formats may not work'}</span>
  </section>
  <section class="opts">
    <label><input type="checkbox" bind:checked={prefs.prefer_explicit} onchange={save} disabled={!!running} /> Prefer explicit</label>
    <label><input type="checkbox" bind:checked={prefs.strict_matching} onchange={save} disabled={!!running} /> Strict matching</label>
    {#if prefs.format === 'flac24'}<label><input type="checkbox" bind:checked={prefs.allow_16bit_fallback} onchange={save} disabled={!!running} /> Allow 16-bit fallback</label>{/if}
  </section>
  {#if loading && progress.Total > 0}<p role="status" class="dim">Checking tracks: {progress.Done} of {progress.Total}</p>{/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if summary}<p role="status">{summary}</p>{/if}
  {#if linkErrors.length}<ul class="error">{#each linkErrors as e}<li>{e.Link}: {e.Message}</li>{/each}</ul>{/if}
  {#if junk.length}<details><summary>Ignored text ({junk.length})</summary><ul>{#each junk as j}<li>{j}</li>{/each}</ul></details>{/if}
  {#each releases as r (r.ID)}
    <ReleasePreview release={r} {rows} busy={!!running} running={running === r.ID} ondownload={(ids) => start(r.ID, ids)} oncancel={cancelDownload} />
  {/each}
</main>

<style>
  main { max-width: 820px; margin: 0 auto; padding: var(--s5) var(--s4); display: grid; gap: var(--s4); }
  section { display: flex; align-items: center; gap: var(--s3); }
  code { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  input { flex: 1; }
  textarea { flex: 1; resize: vertical; font: inherit; }
  .links { align-items: stretch; }
  .col { display: grid; gap: var(--s2); align-content: start; }
  .opts { gap: var(--s4); flex-wrap: wrap; }
  .opts input { flex: none; }
  .dim { color: var(--text-dim); }
  .error { color: var(--danger); }
</style>
