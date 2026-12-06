<script lang="ts">
  // Step 1: the device-code sign-in (folded in from the old SignIn view). The code is shown large; the app never sees a password.
  import { onDestroy } from 'svelte';
  import { startSignIn, pollSignIn, openSignInPage } from '../../lib/account';
  import { t } from '../../lib/i18n';

  let { onsignedin }: { onsignedin: () => void } = $props();
  let code = $state<{ deviceCode: string; userCode: string; verifyUrl: string } | null>(null);
  let message = $state('');
  let waiting = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(timer));

  async function begin() {
    clearTimeout(timer);
    message = '';
    const c = await startSignIn();
    if (c.error) { code = null; message = t('start.failed'); return; }
    code = c; waiting = true;
    openSignInPage(c.verifyUrl);
    let interval = Math.max(c.interval, 2) * 1000;
    const deadline = Date.now() + c.expiresIn * 1000;
    const tick = async () => {
      if (Date.now() > deadline) return stop(t('start.expired'));
      const r = await pollSignIn(c.deviceCode);
      if (r.status === 'signed_in') { waiting = false; onsignedin(); return; }
      if (r.status === 'slow_down') interval += 5000;
      if (['denied', 'expired', 'error'].includes(r.status)) return stop(r.status === 'expired' ? t('start.expired') : t('start.failed'));
      timer = setTimeout(tick, interval);
    };
    timer = setTimeout(tick, interval);
  }
  function stop(why: string) { waiting = false; code = null; message = why; }
</script>

<div class="stack">
  <p class="t-14 ink-2">{t('start.signin_text')}</p>
  {#if code}
    <div class="code t-display" aria-label={t('start.code_label')}>{code.userCode}</div>
    <p class="t-14 ink-3">{t('start.code_hint')}</p>
    <div class="row">
      <button class="btn" onclick={() => openSignInPage(code!.verifyUrl)}>{t('start.open_page')}</button>
    </div>
    {#if waiting}<p class="t-14 ink-3" role="status">{t('start.waiting')}</p>{/if}
  {:else}
    <div class="row"><button class="btn primary" onclick={begin}>{t('start.signin_button')}</button></div>
  {/if}
  {#if message}<p class="t-14 err" role="alert">{message}</p>{/if}
</div>

<style>
  .stack { display: flex; flex-direction: column; gap: 14px; align-items: flex-start; }
  .code { font-size: clamp(32px, 6cqi, 48px); letter-spacing: .12em; font-variant-numeric: tabular-nums; user-select: all; }
  .err { color: var(--negative); }
</style>
