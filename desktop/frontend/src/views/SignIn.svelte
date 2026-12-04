<script lang="ts">
  import { onDestroy } from 'svelte'
  import { startSignIn, pollSignIn, openSignInPage } from '../lib/account'

  let { onsignedin }: { onsignedin: () => void } = $props()

  let code = $state<{ deviceCode: string; userCode: string; verifyUrl: string } | null>(null)
  let message = $state('')
  let waiting = $state(false)
  let timer: ReturnType<typeof setTimeout> | undefined

  onDestroy(() => clearTimeout(timer))

  async function begin() {
    clearTimeout(timer)
    message = ''
    const c = await startSignIn()
    if (c.error) { code = null; message = c.error; return }
    code = c
    waiting = true
    openSignInPage(c.verifyUrl)
    let interval = Math.max(c.interval, 2) * 1000
    const deadline = Date.now() + c.expiresIn * 1000
    const tick = async () => {
      if (Date.now() > deadline) { stop('The sign-in code expired. Start again.'); return }
      const r = await pollSignIn(c.deviceCode)
      if (r.status === 'signed_in') { waiting = false; onsignedin(); return }
      if (r.status === 'slow_down') interval += 5000
      if (['denied', 'expired', 'error'].includes(r.status)) { stop(r.error); return }
      timer = setTimeout(tick, interval)
    }
    timer = setTimeout(tick, interval)
  }

  function stop(why: string) { waiting = false; code = null; message = why }
</script>

<main>
  <h1>Sign in to Antra</h1>
  <p class="dim">Free downloads need a free Antra account. You sign in on the website; this app never sees your password.</p>

  {#if code}
    <div class="code" aria-label="Sign-in code">{code.userCode}</div>
    <p class="dim">Enter this code on the sign-in page.</p>
    <button onclick={() => openSignInPage(code!.verifyUrl)}>Open the sign-in page</button>
    {#if waiting}<p class="dim" role="status">Waiting for you to finish in the browser…</p>{/if}
  {:else}
    <button class="primary" onclick={begin}>Sign in</button>
  {/if}

  {#if message}<p class="error" role="alert">{message}</p>{/if}
</main>

<style>
  main { max-width: 440px; margin: 0 auto; padding: var(--s6) var(--s4); text-align: center; }
  h1 { font-size: var(--fs-xl); margin: 0 0 var(--s3); }
  .dim { color: var(--text-dim); }
  .code { font: 700 var(--fs-code)/1.2 var(--mono); letter-spacing: 0.1em; margin: var(--s5) 0 var(--s2);
    padding: var(--s4); background: var(--surface); border: 1px solid var(--border); border-radius: var(--radius); user-select: all; }
  .error { color: var(--danger); }
</style>
