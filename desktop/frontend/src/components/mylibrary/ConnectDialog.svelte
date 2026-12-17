<script lang="ts">
  // Connect Spotify or Apple Music (C7-R4): "Log in with browser" first (Go opens the user's own Chrome, Edge, Brave or
  // Chromium and reads the session itself; nothing captured ever reaches this webview), "Paste instead" second.
  // A pasted value is checked here for shape, handed to Go once, and dropped from the component straight after.
  import Dialog from '../ui/Dialog.svelte';
  import Field from '../ui/Field.svelte';
  import Icon from '../ui/Icon.svelte';
  import { BrowserLoginStart, BrowserLoginStatus, BrowserLoginCancel, ConnectSpotify, ConnectApple } from '../../lib/api';
  import { loginFlow, wantsPaste, loginErrKey, connErrKey, credShape, serviceName, type Service, type LoginState, type ConnState } from '../../lib/mylibrary';
  import { t } from '../../lib/i18n';

  let { open = $bindable(false), service, onconnected }:
    { open?: boolean; service: Service; onconnected: (c: ConnState) => void } = $props();

  let mode = $state<'choose' | 'browser' | 'paste'>('choose');
  let login = $state<LoginState | null>(null);
  let value = $state('');
  let error = $state('');
  let note = $state('');
  let busy = $state(false);
  let flow: ReturnType<typeof loginFlow> | null = null;
  const name = $derived(serviceName(service));
  const STEPS = ['launching', 'waiting', 'validating'];
  const stepAt = $derived(login ? STEPS.indexOf(login.Stage) : -1);

  function reset() { mode = 'choose'; login = null; value = ''; error = ''; note = ''; busy = false; }
  // the dialog closing by any route (Esc, backdrop, Cancel, done) ends a running login: the browser is closed by Go
  function close() { void flow?.cancel(); flow = null; reset(); }

  async function browser() {
    mode = 'browser'; error = ''; note = '';
    login = { Service: service, Stage: 'launching', Browser: '', Message: '' };
    flow = loginFlow(service, {
      start: (s) => BrowserLoginStart(s) as Promise<LoginState>,
      status: () => BrowserLoginStatus() as Promise<LoginState>,
      cancel: () => BrowserLoginCancel(),
      every: (f, ms) => setInterval(f, ms),
      stopEvery: (h) => clearInterval(h as ReturnType<typeof setInterval>),
    }, onState);
    try { await flow.start(); } catch { if (login) login = { ...login, Stage: 'failed' }; error = t('mylibrary.login_failed'); }
  }
  function onState(s: LoginState) {
    if (s.Service && s.Service !== service) return;
    login = s;
    if (s.Stage === 'done') {
      const c = s.Conn ?? { Connected: true, Name: '', Err: '' };
      if (c.Connected) { onconnected(c); open = false; return; }
      error = t(`mylibrary.${loginErrKey(s)}`, { name });
    } else if (s.Stage === 'failed' && wantsPaste(s)) {
      note = t('mylibrary.no_browser'); mode = 'paste';
    }
  }
  async function cancelLogin() { await flow?.cancel(); flow = null; mode = 'choose'; login = null; }

  async function paste(e: SubmitEvent) {
    e.preventDefault();
    const shape = credShape(service, value);
    if (!shape.ok) { error = t(`mylibrary.shape.${shape.reason}`, { name }); return; }
    busy = true; error = '';
    try {
      const c = (await (service === 'spotify' ? ConnectSpotify(shape.value) : ConnectApple(shape.value))) as ConnState;
      if (c.Connected) { onconnected(c); open = false; } else error = t(`mylibrary.${connErrKey(c.Err)}`, { name });
    } catch {
      error = t('mylibrary.connect_failed', { name });
    } finally { value = ''; busy = false; }
  }
</script>

<Dialog bind:open wide={mode === 'paste'} title={t('mylibrary.connect_title', { name })} onclose={close}>
  {#if mode === 'choose'}
    <p>{t(`mylibrary.connect_lead.${service}`)}</p>
    <div class="ways">
    <button class="way" data-initial onclick={browser}>
      <Icon name="globe" size={20} />
      <span class="wt"><span class="t-14 ink">{t('mylibrary.browser_button')}</span><span class="t-12 ink-3">{t('mylibrary.browser_hint')}</span></span>
      <Icon name="chevron-right" size={16} />
    </button>
    <button class="way" onclick={() => { mode = 'paste'; error = ''; }}>
      <Icon name="key" size={20} />
      <span class="wt"><span class="t-14 ink">{t('mylibrary.paste_instead')}</span><span class="t-12 ink-3">{t(`mylibrary.paste_hint.${service}`)}</span></span>
      <Icon name="chevron-right" size={16} />
    </button>
    </div>
    <p class="t-12 ink-3">{t('mylibrary.private')}</p>
  {:else if mode === 'browser' && login}
    {#if login.Stage !== 'failed' && login.Stage !== 'cancelled'}
      <p>{login.Browser ? t('mylibrary.browser_lead', { browser: login.Browser, name }) : t('mylibrary.browser_lead_any', { name })}</p>
    {/if}
    <ol class="steps" aria-live="polite">
      {#each STEPS as s, i (s)}
        <li class="t-14" class:now={i === stepAt} class:past={i < stepAt || login.Stage === 'done'}>
          <span class="dot" aria-hidden="true">{#if i < stepAt}<Icon name="check" size={12} strokeWidth={2.4} />{/if}</span>
          {t(`mylibrary.stage.${s}`, { browser: login.Browser || t('mylibrary.your_browser'), name })}
        </li>
      {/each}
    </ol>
    {#if login.Stage === 'failed' || login.Stage === 'cancelled' || error}
      <p class="err t-14" role="alert">{error || t(`mylibrary.${loginErrKey(login)}`, { name })}</p>
    {/if}
  {:else}
    {#if note}<p class="note t-14" role="status"><Icon name="info" size={16} /> {note}</p>{/if}
    <ol class="how t-14">
      {#each [1, 2, 3] as k (k)}<li>{t(`mylibrary.help.${service}_${k}`)}</li>{/each}
    </ol>
    <form id="paste-{service}" onsubmit={paste}>
      <Field label={t(`mylibrary.field.${service}`)} type="password" bind:value {error} placeholder={service === 'spotify' ? 'AQ…' : ''} disabled={busy} />
    </form>
  {/if}
  {#snippet actions()}
    {#if mode === 'browser'}
      {#if login && (login.Stage === 'failed' || login.Stage === 'cancelled' || error)}
        <button class="btn quiet" onclick={() => { mode = 'paste'; error = ''; }}>{t('mylibrary.paste_instead')}</button>
        <button class="btn primary" onclick={browser}>{t('mylibrary.try_again')}</button>
      {:else}
        <button class="btn" onclick={cancelLogin}>{t('mylibrary.cancel')}</button>
      {/if}
    {:else if mode === 'paste'}
      <button class="btn quiet" onclick={() => { mode = 'choose'; error = ''; note = ''; value = ''; }}>{t('mylibrary.back')}</button>
      <button class="btn primary" type="submit" form="paste-{service}" disabled={busy}>{busy ? t('mylibrary.checking') : t('mylibrary.connect')}</button>
    {:else}
      <button class="btn quiet" onclick={() => (open = false)}>{t('mylibrary.cancel')}</button>
    {/if}
  {/snippet}
</Dialog>

<style>
  .ways { display: flex; flex-direction: column; gap: 8px; margin: 8px 0; }
  .way:focus-visible { outline: 2px solid var(--light); outline-offset: 2px; }
  .way { display: flex; align-items: center; gap: 14px; width: 100%; padding: 14px 16px; border-radius: 14px; background: var(--raised); color: var(--ink-2); text-align: left; transition: background-color var(--t-1, 120ms), transform var(--t-1, 120ms) var(--ease-press, ease); }
  .way:hover { background: color-mix(in oklch, var(--raised) 80%, var(--ink) 8%); }
  .way:active { transform: scale(.99); }
  .wt { flex: 1; display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .ink { color: var(--ink); font-weight: 500; }
  .steps { list-style: none; margin: 14px 0 4px; padding: 0; display: flex; flex-direction: column; gap: 10px; }
  .steps li { display: flex; align-items: center; gap: 10px; color: var(--ink-3); }
  .steps li.now, .steps li.past { color: var(--ink); }
  .dot { flex: none; width: 18px; height: 18px; border-radius: 50%; display: grid; place-items: center; background: var(--raised); }
  .past .dot { background: var(--invert-bg); color: var(--invert-ink); }
  .now .dot { box-shadow: inset 0 0 0 2px var(--light); animation: pulse 1.4s var(--ease-out, ease) infinite; }
  @keyframes pulse { 50% { box-shadow: inset 0 0 0 5px var(--light); } }
  :global(:root[data-motion='still']) .now .dot { animation: none; }
  @media (prefers-reduced-motion: reduce) { .now .dot { animation: none; } }
  .how { margin: 12px 0; padding-left: 20px; display: flex; flex-direction: column; gap: 6px; color: var(--ink-2); }
  .note { display: flex; gap: 8px; align-items: flex-start; color: var(--ink); background: var(--raised); border-radius: 10px; padding: 10px 12px; }
  .err { color: var(--negative); }
  form { margin-top: 12px; }
</style>
