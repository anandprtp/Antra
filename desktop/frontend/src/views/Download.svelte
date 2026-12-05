<script lang="ts">
  import { onMount, onDestroy } from 'svelte'
  import { getSettings, saveSettings, ffmpegFound, FORMATS, pickLibrary, downloadLink, cancelDownload, onDownload, type Prefs } from '../lib/account'

  let { onfinished }: { onfinished: () => void } = $props()

  let library = $state('')
  let prefs = $state<Prefs>({ Library: '', Format: 'flac', PreferExplicit: true, StrictMatching: false, Allow16: true })
  let ff = $state(true)
  let reasons = $state<string[]>([])
  let dailyNote = $state(false)
  let link = $state('')
  let busy = $state(false)
  let pct = $state(0)
  let result = $state('')
  let error = $state('')
  let kind = $state('')
  let offs: (() => void)[] = []

  onMount(async () => {
    prefs = await getSettings()
    library = prefs.Library
    ff = await ffmpegFound()
    offs = [
      onDownload('progress', (d) => { pct = d.total > 0 ? Math.round((100 * d.done) / d.total) : 0 }),
      onDownload('done', (d) => {
        busy = false
        result = (d.skipped ? 'Already in your library: ' : `Saved from ${d.source}${d.format ? ' (' + d.format + ')' : ''}: `) + d.path
        reasons = d.reasons ?? []
        dailyNote = !!d.daily_limit
        onfinished()
      }),
      onDownload('error', (d) => { busy = false; kind = d.kind ?? ''; error = kind === 'no_ffmpeg' ? 'This format needs FFmpeg. Install FFmpeg and try again.' : d.message; reasons = d.reasons ? d.reasons.split("\n") : []; onfinished() }),
    ]
  })
  onDestroy(() => offs.forEach((f) => f()))

  async function save() { await saveSettings(prefs) }
  async function choose() { const p = await pickLibrary(); if (p) { library = p; prefs.Library = p } }
  async function go() {
    error = ''; kind = ''; result = ''; reasons = []; dailyNote = false; pct = 0
    busy = true // events (done/error) clear it; set first so a fast event is never overwritten
    try { await downloadLink(link) } catch (e) {
      error = String(e)
      if (!error.includes('already running')) busy = false
    }
  }
</script>

<main>
  <section>
    <span class="dim">Music folder</span>
    <code>{library || 'not chosen yet'}</code>
    <button onclick={choose} disabled={busy}>Choose</button>
  </section>
  <section>
    <input bind:value={link} placeholder="https://www.deezer.com/track/…" disabled={busy} onkeydown={(e) => e.key === 'Enter' && !busy && go()} />
    {#if busy}
      <button onclick={cancelDownload}>Cancel</button>
    {:else}
      <button class="primary" onclick={go} disabled={!link.trim()}>Download</button>
    {/if}
  </section>
  <section>
    <select bind:value={prefs.Format} onchange={save} disabled={busy} aria-label="Format">
      {#each FORMATS as [v, label]}<option value={v}>{label}</option>{/each}
    </select>
    <span class="dim">{ff ? 'FFmpeg found' : 'FFmpeg not found: other formats may not work'}</span>
  </section>
  <section class="opts">
    <label><input type="checkbox" bind:checked={prefs.PreferExplicit} onchange={save} disabled={busy} /> Prefer explicit</label>
    <label><input type="checkbox" bind:checked={prefs.StrictMatching} onchange={save} disabled={busy} /> Strict matching</label>
    {#if prefs.Format === 'flac24'}<label><input type="checkbox" bind:checked={prefs.Allow16} onchange={save} disabled={busy} /> Allow 16-bit fallback</label>{/if}
  </section>
  {#if busy}<progress max="100" value={pct}></progress>{/if}
  {#if result}<p role="status">{result}</p>{/if}
  {#if dailyNote}<p class="dim">Today's free limit is used up, so this track came from another source.</p>{/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if reasons.length}<details><summary>Why?</summary><ul>{#each reasons as r}<li>{r}</li>{/each}</ul></details>{/if}
</main>

<style>
  main { max-width: 640px; margin: 0 auto; padding: var(--s5) var(--s4); display: grid; gap: var(--s4); }
  section { display: flex; align-items: center; gap: var(--s3); }
  code { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  input { flex: 1; }
  progress { width: 100%; }
  .opts { gap: var(--s4); flex-wrap: wrap; }
  .opts input { flex: none; }
  .dim { color: var(--text-dim); }
  .error { color: var(--danger); }
</style>
