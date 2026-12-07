<script lang="ts">
  // Settings > Account: sign-in status and usage, sign out, and the network check (a report the user can copy and
  // send; Go writes it already redacted, and only its friendly summary and advice are shown here).
  import { onMount } from 'svelte';
  import { t } from '../../lib/i18n';
  import { toast } from '../../lib/toast';
  import { accountStatus, usageText, resetText, type Status } from '../../lib/account';
  import { DiagnoseNetwork } from '../../lib/api';
  import Row from '../../components/settings/Row.svelte';
  import Dialog from '../../components/ui/Dialog.svelte';

  let { onsignout = () => {} }: { onsignout?: () => void } = $props();
  let status = $state<Status | null>(null);
  let open = $state(false);
  let busy = $state(false);
  let report = $state<{ summary: string; advice?: string; text?: string } | null>(null);

  async function refresh() { try { status = await accountStatus(); } catch { status = null; } }
  async function check() {
    open = true; busy = true; report = null;
    try { report = await DiagnoseNetwork(); } catch { report = { summary: t('settings.diag_failed') }; } finally { busy = false; }
  }
  async function copy() {
    try { await navigator.clipboard.writeText(report?.text ?? ''); toast(t('settings.diag_copied')); }
    catch { toast(t('settings.diag_copy_failed'), { tone: 'error' }); }
  }
  async function out() { await onsignout(); await refresh(); }
  onMount(refresh);
</script>

<div data-key="account_status">
  <Row label={t('settings.acct_status')}>
    {#if status?.signedIn}
      <p class="t-14">{t('settings.acct_signed_in')}</p>
      <p class="t-12 ink-3 num">{usageText(status)}{#if status.usageKnown && resetText(status.resetsAt)}{' · '}{resetText(status.resetsAt)}{/if}</p>
      <div><button class="btn quiet" onclick={out}>{t('settings.signout')}</button></div>
    {:else}
      <p class="t-14 ink-2">{t('settings.acct_signed_out')}</p>
    {/if}
  </Row>
</div>
<div data-key="network">
  <Row label={t('settings.diag')} help={t('settings.diag_help')}>
    <div><button class="btn" onclick={check}>{t('settings.diag_run')}</button></div>
  </Row>
</div>

<Dialog bind:open title={t('settings.diag')} wide>
  {#if busy}<p>{t('settings.diag_running')}</p>
  {:else if report}
    <p class="ink">{report.summary}</p>
    {#if report.advice}<p>{report.advice}</p>{/if}
  {/if}
  {#snippet actions()}
    {#if report?.text}<button class="btn quiet" onclick={copy}>{t('settings.diag_copy')}</button>{/if}
    <button class="btn primary" data-initial onclick={() => (open = false)}>{t('settings.close')}</button>
  {/snippet}
</Dialog>

<style>
  .num { font-variant-numeric: tabular-nums; }
  .ink { color: var(--ink); }
</style>
