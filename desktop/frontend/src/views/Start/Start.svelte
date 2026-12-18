<script lang="ts">
  // First run (Antra-GO's FirstRun layout, free app): wordmark disc, one line, then two steps.
  // 1 sign in, 2 choose the music folder. Skip exists only at step 2, once signed in.
  import { onMount, tick } from 'svelte';
  import SignInStep from '../../components/firstrun/SignInStep.svelte';
  import Icon from '../../components/ui/Icon.svelte';
  import { accountStatus, getLibrary, pickLibrary } from '../../lib/account';
  import { go } from '../../lib/route';
  import { t } from '../../lib/i18n';
  import { stepFor, canSkip, finishFirstRun, firstRunDone } from '../../components/firstrun/firstrun';

  // ondone: the shell re-reads the account and shows the app (first run finished, or a returning user signed in again)
  let { ondone = () => {} }: { ondone?: () => void } = $props();

  let signedIn = $state<boolean | null>(null);
  let library = $state('');
  let failed = $state(false);
  const step = $derived(signedIn === null ? 'signin' : stepFor(signedIn, library));
  const name = $derived(library.split(/[\\/]/).filter(Boolean).pop() ?? '');

  async function load() { signedIn = (await accountStatus()).signedIn; library = await getLibrary(); }
  // signed in again after a sign-out (first run already done): straight back to the app
  async function signedInNow() { await load(); if (signedIn && firstRunDone()) done(); }
  onMount(() => void load());

  // a step change destroys the focused button: hand keyboard focus to the new step's heading
  let shownStep = '';
  $effect(() => {
    if (signedIn === null) return;
    if (shownStep && shownStep !== step) void tick().then(() => document.getElementById('fr-step')?.focus());
    shownStep = step;
  });

  async function choose() {
    failed = false;
    try { const d = await pickLibrary(); if (d) library = d; } catch { failed = true; }
  }
  function done() { finishFirstRun(); go('download'); ondone(); }
</script>

<main class="fr" aria-labelledby="fr-title">
  <div class="inner">
    <div class="disc" aria-hidden="true"></div>
    <h1 id="fr-title" class="t-display">{t('start.title')}</h1>
    <p class="t-16 ink-2 line">{t('start.line')}</p>

    {#if signedIn !== null}
      <section class="panel" aria-labelledby="fr-step">
        <p class="t-12 ink-3">{t('start.step', { n: step === 'signin' ? 1 : 2 })}</p>
        {#if step === 'signin'}
          <h2 id="fr-step" class="t-20" tabindex="-1">{t('start.signin_title')}</h2>
          <SignInStep onsignedin={signedInNow} />
        {:else}
          <h2 id="fr-step" class="t-20" tabindex="-1">{t('start.folder_title')}</h2>
          <p class="t-14 ink-2">{t('start.folder_text')}</p>
          {#if library}<p class="t-14 ink-2" role="status"><Icon name="check" size={16} /> {t('start.folder_chosen', { name })}</p>{/if}
          {#if failed}<p class="t-14 err" role="alert">{t('start.folder_failed')}</p>{/if}
          <div class="row">
            <button class="btn" class:primary={!library} onclick={choose}><Icon name="folder" size={16} />{library ? t('start.folder_change') : t('start.folder_button')}</button>
            {#if library}<button class="btn primary" onclick={done}>{t('start.finish')}</button>{/if}
            {#if canSkip(step, !!signedIn) && !library}<button class="btn quiet" onclick={done}>{t('start.skip')}</button>{/if}
          </div>
        {/if}
      </section>
    {/if}
  </div>
</main>

<style>
  /* fills the window under the title strip (.page pads 16 + 48), so the card sits centred, not in the top half */
  .fr { display: grid; place-items: center; padding: 32px 0; min-height: calc(100vh - var(--title-h) - 64px); }
  .inner { width: min(640px, 100%); display: flex; flex-direction: column; align-items: flex-start; container-type: inline-size; }
  .disc { width: 56px; height: 56px; border-radius: 50%; background: var(--light); box-shadow: inset 0 0 0 16px var(--ground), inset 0 0 0 19px var(--light); margin-bottom: 28px; }
  h1 { font-size: clamp(40px, 9cqi, 72px); }
  .line { margin-top: 14px; }
  .panel { width: 100%; margin-top: 40px; display: flex; flex-direction: column; gap: 12px; align-items: flex-start; }
  .row { display: flex; gap: 8px; flex-wrap: wrap; }
  .err { color: var(--negative); }
</style>
