<script lang="ts">
  // History (C7 Task 10, C7-R11): every finished download, newest first, under its day. Open again hands the link to the
  // Download screen's Preview (openLink); Clear asks first. Go keeps the list (500 at most) and gives each entry an id.
  import { onMount } from 'svelte';
  import Icon from '../../components/ui/Icon.svelte';
  import Dialog from '../../components/ui/Dialog.svelte';
  import Entry from '../../components/history/Entry.svelte';
  import { History, ClearHistory, RequeueHistory } from '../../lib/api';
  import { groupByDay, totalLine, requeue, createClear, type Entry as E } from '../../lib/history';
  import { openLink } from '../../lib/openLink';
  import { pendingView } from '../../lib/palette';
  import { go } from '../../lib/route';
  import { toast } from '../../lib/toast';
  import { t } from '../../lib/i18n';

  let hist = $state<{ status: 'loading' | 'ok' | 'error'; list: E[] }>({ status: 'loading', list: [] });
  async function load() {
    hist = { status: 'loading', list: [] };
    try { hist = { status: 'ok', list: ((await History()) ?? []) as E[] }; } catch { hist = { status: 'error', list: [] }; }
  }
  onMount(() => {
    void load();
    // palette hand-over: "Clear history" asks here, with the same dialog as the button
    return pendingView.subscribe((c) => { if (c === 'clear-history') { pendingView.set(null); clearing.ask(); } });
  });
  const groups = $derived(groupByDay(hist.list));

  const again = (id: string) => requeue(id, { requeue: RequeueHistory, open: openLink, fail: (m) => toast(m, { tone: 'error' }) });

  const clearing = createClear({ clear: () => ClearHistory() });
  const { asking } = clearing;
  async function confirmClear() {
    if (await clearing.confirm()) { hist = { status: 'ok', list: [] }; toast(t('history.cleared')); }
    else toast(t('history.clear_failed'), { tone: 'error' });
  }
</script>

<div class="hist">
  <header class="top">
    <div>
      <h1 class="t-22">{t('history.title')}</h1>
      <p class="t-14 ink-2 num sum">{hist.status === 'ok' && hist.list.length ? totalLine(hist.list) : t('history.lede')}</p>
    </div>
    {#if hist.status === 'ok' && hist.list.length}
      <button class="btn quiet" onclick={clearing.ask}><Icon name="trash" size={16} />{t('history.clear')}</button>
    {/if}
  </header>

  {#if hist.status === 'loading'}
    <div class="skel" aria-hidden="true">
      <span class="sh"></span>
      {#each Array(6) as _, i (i)}<div class="sr"><span class="sa"></span><span class="sb"><span style:width="{36 + ((i * 13) % 28)}%"></span><span style:width="{24 + ((i * 7) % 20)}%"></span></span></div>{/each}
    </div>
    <p class="sr-only" role="status">{t('history.lede')}</p>
  {:else if hist.status === 'error'}
    <div class="msg" role="alert">
      <p class="t-16">{t('history.error')}</p>
      <button class="btn" onclick={() => void load()}><Icon name="retry" size={16} />{t('history.retry')}</button>
    </div>
  {:else if !hist.list.length}
    <div class="msg">
      <p class="t-16">{t('history.empty')}</p>
      <p class="t-14 ink-2">{t('history.empty_hint')}</p>
      <button class="btn primary" onclick={() => go('download')}><Icon name="download" size={16} />{t('history.empty_action')}</button>
    </div>
  {:else}
    {#each groups as g (g.label)}
      <section class="day" aria-label={g.label}>
        <h2 class="t-14 dh">{g.label}</h2>
        {#each g.items as e (e.id)}<Entry {e} onrequeue={() => void again(e.id)} />{/each}
      </section>
    {/each}
  {/if}
</div>

<Dialog open={$asking} title={t('history.clear_title')} onclose={clearing.cancel}>
  {t('history.clear_body')}
  {#snippet actions()}<button class="btn quiet" data-initial onclick={clearing.cancel}>{t('history.clear_keep')}</button><button class="btn primary" onclick={() => void confirmClear()}>{t('history.clear')}</button>{/snippet}
</Dialog>

<style>
  .hist { padding-top: 8px; }
  .top { display: flex; align-items: end; justify-content: space-between; gap: 16px; margin-bottom: 20px; }
  .sum { margin-top: 4px; }
  .day + .day { margin-top: 28px; }
  .dh { color: var(--ink-2); font-weight: 600; padding: 0 12px 6px; }
  .msg { margin-top: 56px; display: flex; flex-direction: column; align-items: flex-start; gap: 8px; max-width: 640px; }
  .msg .btn { margin-top: 8px; }
  .skel { display: flex; flex-direction: column; animation: late var(--t-1, 120ms) var(--ease-out, ease) 120ms both; }
  :global(:root[data-motion='still']) .skel { animation: none; }
  @keyframes late { from { opacity: 0; } }
  .sh { width: 80px; height: 12px; border-radius: 6px; background: var(--surface); margin: 4px 12px 14px; }
  .sr { display: grid; grid-template-columns: 52px 1fr; gap: 16px; align-items: center; padding: 12px; }
  .sa { width: 52px; height: 52px; border-radius: var(--r-cover-s); background: var(--surface); }
  .sb { display: flex; flex-direction: column; gap: 8px; }
  .sb span { height: 12px; border-radius: 6px; background: var(--surface); }
</style>
