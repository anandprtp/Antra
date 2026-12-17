<script lang="ts">
  // Import from the old Antra (C7-R12). With `auto`, it asks Go once at start and opens only when there is something
  // to bring over that was never imported nor offered; from Settings > About it is opened on request (bind:open).
  // "Bring everything over" overwrites this app's settings (ImportOld(true)); "Keep my current settings" does not
  // (ImportOld(false)) and leaves the look alone. The old files are never changed.
  import { onMount } from 'svelte';
  import Dialog from '../ui/Dialog.svelte';
  import Icon from '../ui/Icon.svelte';
  import { ImportAvailable, ImportOld } from '../../lib/api';
  import { shouldOffer, markOffered, needsCheck, mapAppPrefs, writeLook, type Offer, type Report } from '../../lib/importer';
  import { setThemePref } from '../../lib/theme';
  import { setArtworkTheme } from '../../lib/artworkTheme';
  import { setFont } from '../../lib/fonts';
  import { setSound, setSoundVol } from '../../lib/palette';
  import { t } from '../../lib/i18n';

  let { open = $bindable(false), auto = false, ondone = () => {} }: { open?: boolean; auto?: boolean; ondone?: () => void } = $props();
  let offer = $state<Offer | null>(null);
  let checking = $state(false);
  let checked = $state(false); // asked Go during this opening (success or failure)
  let readFailed = $state(false);
  let busy = $state(false);
  let report = $state<Report | null>(null);
  const ls = () => { try { return localStorage; } catch { return null; } };

  async function check() {
    checking = true; checked = true; readFailed = false;
    try { offer = (await ImportAvailable()) as Offer; } catch { offer = null; readFailed = true; } finally { checking = false; }
  }
  onMount(async () => {
    if (!auto) return;
    await check();
    if (shouldOffer(offer, ls())) { markOffered(ls()); open = true; }
  });
  $effect(() => { if (needsCheck({ open, auto, checked, checking })) void check(); });

  async function run(overwrite: boolean) {
    busy = true;
    try {
      const r = (await ImportOld(overwrite)) as Report;
      report = r;
      if (!r.Err && overwrite) {
        const look = mapAppPrefs(r.AppPrefs);
        const s = ls();
        if (s) writeLook(look, s);
        if (look.theme) setThemePref(look.theme);
        if (look.artwork !== undefined) setArtworkTheme(look.artwork);
        if (look.font) setFont(look.font);
        if (look.sound) setSound(look.sound);
        if (look.soundvol !== undefined) setSoundVol(look.soundvol);
      }
      if (!r.Err) ondone();
    } catch {
      report = { Settings: 0, History: 0, Tracked: 0, Accounts: null, AppPrefs: null, Err: 'failed' };
    } finally { busy = false; }
  }
  // the next opening asks Go again: an import done meanwhile changes what is found (and sets Already)
  function closed() { report = null; offer = null; checked = false; readFailed = false; }
  const found = $derived(offer ? [
    offer.HasSettings && 'settings', offer.HasHistory && 'history', offer.HasTracked && 'tracked', offer.HasAccounts && 'accounts',
  ].filter(Boolean) as string[] : []);
</script>

<Dialog bind:open wide title={report ? (report.Err ? t('import.failed_title') : t('import.done_title')) : t('import.title')} onclose={closed}>
  {#if report}
    {#if report.Err}
      <p class="err" role="alert">{t('import.failed_body')}</p>
    {:else}
      <ul class="got t-14">
        <li class:none={!report.Settings}>{#if report.Settings}<Icon name="check" size={16} />{:else}<span class="dash" aria-hidden="true">–</span>{/if}{t('import.got_settings', { count: report.Settings })}</li>
        <li class:none={!report.History}>{#if report.History}<Icon name="check" size={16} />{:else}<span class="dash" aria-hidden="true">–</span>{/if}{t('import.got_history', { count: report.History })}</li>
        <li class:none={!report.Tracked}>{#if report.Tracked}<Icon name="check" size={16} />{:else}<span class="dash" aria-hidden="true">–</span>{/if}{t('import.got_tracked', { count: report.Tracked })}</li>
        {#if report.Accounts?.length}<li><Icon name="check" size={16} />{t('import.got_accounts', { names: report.Accounts.map((a) => (a === 'spotify' ? 'Spotify' : 'Apple Music')).join(', ') })}</li>{/if}
      </ul>
    {/if}
  {:else if checking}
    <p aria-busy="true">{t('import.checking')}</p>
  {:else if readFailed}
    <p class="err" role="alert">{t('import.read_failed')}</p>
  {:else if !offer?.Available}
    <p>{t('import.none')}</p>
  {:else}
    <p>{t('import.lead')}</p>
    <ul class="got t-14">{#each found as f (f)}<li><Icon name="check" size={16} />{t(`import.found.${f}`)}</li>{/each}</ul>
    {#if offer.Already}<p class="t-12 ink-3">{t('import.already')}</p>{/if}
    <p class="t-12 ink-3">{t('import.safe')}</p>
  {/if}
  {#snippet actions()}
    {#if readFailed && !report}
      <button class="btn quiet" onclick={() => (open = false)}>{t('import.close')}</button>
      <button class="btn primary" data-initial onclick={check}>{t('import.try_again')}</button>
    {:else if report || checking || !offer?.Available}
      <button class="btn primary" data-initial onclick={() => (open = false)}>{t('import.close')}</button>
    {:else}
      <button class="btn quiet" onclick={() => (open = false)} disabled={busy}>{t('import.not_now')}</button>
      <button class="btn" onclick={() => run(false)} disabled={busy}>{t('import.keep')}</button>
      <button class="btn primary" data-initial onclick={() => run(true)} disabled={busy}>{busy ? t('import.working') : t('import.all')}</button>
    {/if}
  {/snippet}
</Dialog>

<style>
  .got { list-style: none; margin: 10px 0; padding: 0; display: flex; flex-direction: column; gap: 8px; color: var(--ink); }
  .got li { display: flex; gap: 10px; align-items: center; }
  .got li.none { color: var(--ink-3); }
  .dash { width: 16px; text-align: center; } /* nothing of that kind to bring: a dash, not a success tick */
  .got :global(.icon) { color: var(--positive); flex: none; }
  .err { color: var(--negative); overflow-wrap: anywhere; }
</style>
