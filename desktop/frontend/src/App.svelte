<script lang="ts">
  import './styles/tokens.css'
  import { onMount } from 'svelte'
  import SignIn from './views/SignIn.svelte'
  import UsageChip from './components/UsageChip.svelte'
  import { accountStatus, signOut, type Status } from './lib/account'

  let status = $state<Status | null>(null)

  async function refresh() { status = await accountStatus() }
  async function leave() { await signOut(); await refresh() }

  onMount(() => {
    refresh()
    const t = setInterval(refresh, 60_000)
    return () => clearInterval(t)
  })
</script>

{#if status === null}
  <p class="dim">Loading…</p>
{:else if !status.signedIn}
  <SignIn onsignedin={refresh} />
{:else}
  <header>
    <h1>Antra</h1>
    <UsageChip {status} />
    <button onclick={leave}>Sign out</button>
  </header>
  <p class="dim body">Signed in. Downloading arrives in the next milestone.</p>
{/if}

<style>
  header { display: flex; align-items: center; gap: var(--s4); padding: var(--s3) var(--s5); border-bottom: 1px solid var(--border); }
  h1 { font-size: var(--fs-lg); margin: 0; flex: 1; }
  .dim { color: var(--text-dim); }
  .body { padding: var(--s5); }
  p.dim:not(.body) { text-align: center; padding-top: 30vh; }
</style>
