<script lang="ts">
  import { onMount, onDestroy } from 'svelte'
  import { getLibrary, pickLibrary, downloadLink, cancelDownload, onDownload } from '../lib/account'

  let { onfinished }: { onfinished: () => void } = $props()

  let library = $state('')
  let link = $state('')
  let busy = $state(false)
  let pct = $state(0)
  let result = $state('')
  let error = $state('')
  let offs: (() => void)[] = []

  onMount(async () => {
    library = await getLibrary()
    offs = [
      onDownload('progress', (d) => { pct = d.total > 0 ? Math.round((100 * d.done) / d.total) : 0 }),
      onDownload('done', (d) => {
        busy = false
        result = (d.skipped ? 'Already in your library: ' : `Saved from ${d.source}: `) + d.path
        onfinished()
      }),
      onDownload('error', (d) => { busy = false; error = d.message; onfinished() }),
    ]
  })
  onDestroy(() => offs.forEach((f) => f()))

  async function choose() { library = (await pickLibrary()) || library }
  async function go() {
    error = ''; result = ''; pct = 0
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
  {#if busy}<progress max="100" value={pct}></progress>{/if}
  {#if result}<p role="status">{result}</p>{/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
</main>

<style>
  main { max-width: 640px; margin: 0 auto; padding: var(--s5) var(--s4); display: grid; gap: var(--s4); }
  section { display: flex; align-items: center; gap: var(--s3); }
  code { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  input { flex: 1; }
  progress { width: 100%; }
  .dim { color: var(--text-dim); }
  .error { color: var(--danger); }
</style>
