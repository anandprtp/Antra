<script lang="ts">
  // A job's rows (from Antra-GO's TrackRows): number, title + second line, state, and the action that fits. Failed rows
  // say why in plain words (the failure kind, never the raw error) and offer Retry and Dismiss inline (C6-R3); saved
  // rows open their folder through an opaque row id. Running rows show bytes, speed and time left over a thin bar.
  // Titles are text, never HTML; long or right-to-left titles are isolated and ellipsized (Review Focus 4).
  import Icon from '../ui/Icon.svelte';
  import { rowState, rowSub, rowShare, transferText, type Row } from '../../lib/downloads';
  import { t } from '../../lib/i18n';

  let { rows, jobState = '', only, speeds = {}, onretry, ondismiss, onshow }: {
    rows: Row[]; jobState?: string; only?: (r: Row) => boolean; speeds?: Record<string, number>;
    onretry: (id: string) => void; ondismiss: (id: string) => void; onshow: (id: string) => void;
  } = $props();
  const st = (r: Row) => (r.state === 'running' && transferText(r, speeds[r.id])) || rowState(r, jobState);

  // A long job mounts its rows a slice per frame, so opening 2,000 tracks never stalls one frame past 100 ms.
  const STEP = 250;
  let shown = $state(STEP);
  $effect(() => {
    if (shown >= rows.length) return;
    const id = requestAnimationFrame(() => (shown += STEP));
    return () => cancelAnimationFrame(id);
  });
</script>

<ol class="rows">
  {#each rows.length > shown ? rows.slice(0, shown) : rows as r, i (r.id)}
    {#if !only || only(r)}
    {@const p = r.state === 'running' ? rowShare(r) : undefined}
    {@const sub = rowSub(r)}
    <li class="row" data-state={r.state}>
      <span class="n num t-14">{#if r.state === 'done' || r.state === 'skipped'}<Icon name="check" size={16} label={rowState(r)} />{:else}{i + 1}{/if}</span>
      <span class="tx">
        <bdi class="t t-14" title={r.title}>{r.title}</bdi>
        <bdi class="a t-12 ink-2" title={r.state === 'failed' ? sub : undefined}>{sub}</bdi>
      </span>
      <span class="st t-12 num">{st(r)}</span>
      <span class="act">
        {#if r.state === 'failed'}
          <button class="btn quiet" aria-label={t('downloads.row.retry_label', { title: r.title })} onclick={() => onretry(r.id)}>{t('downloads.row.retry')}</button>
          <button class="icon-btn" aria-label={t('downloads.row.dismiss_label', { title: r.title })} title={t('downloads.row.dismiss')} onclick={() => ondismiss(r.id)}><Icon name="x" size={16} /></button>
        {:else if (r.state === 'done' || r.state === 'skipped') && r.file}
          <button class="icon-btn" aria-label={t('downloads.row.folder_label', { title: r.title })} title={t('downloads.row.folder')} onclick={() => onshow(r.id)}><Icon name="folder" size={16} /></button>
        {/if}
      </span>
      {#if p !== undefined}<span class="bar" role="progressbar" aria-label={r.title} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(p * 100)}><span style:transform="scaleX({p})"></span></span>{/if}
    </li>
    {/if}
  {/each}
</ol>

<style>
  .rows { list-style: none; margin: 16px 0 0; padding: 0; }
  .row {
    position: relative; display: grid; grid-template-columns: 32px minmax(0, 1fr) auto minmax(72px, auto); align-items: center; gap: 12px;
    min-height: 52px; padding: 4px 8px 4px 4px; border-radius: 10px;
    content-visibility: auto; contain-intrinsic-size: auto 52px; /* 2,000 rows: only the ones on screen lay out */
  }
  .row:hover { background: var(--surface); }
  .n { color: var(--ink-3); text-align: right; display: flex; justify-content: flex-end; }
  .tx { display: flex; flex-direction: column; min-width: 0; }
  .t, .a { display: block; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; unicode-bidi: isolate; }
  .t { font-weight: 500; }
  .st { color: var(--ink-3); white-space: nowrap; }
  .act { display: flex; justify-content: flex-end; align-items: center; gap: 2px; }
  .act .btn { height: 30px; }
  .bar { position: absolute; left: 48px; right: 8px; bottom: 4px; height: 2px; border-radius: 2px; background: var(--raised); overflow: hidden; }
  .bar span { display: block; height: 100%; background: var(--light); transform-origin: left; transition: transform 480ms linear; }

  [data-state='running'] .st, [data-state='running'] .t { color: var(--light); }
  [data-state='done'] .n, [data-state='skipped'] .n { color: var(--light); }
  [data-state='failed'] .st, [data-state='failed'] .a { color: var(--negative); }
  [data-state='queued'] .t { color: var(--ink-2); }
  :global(:root[data-motion='still']) .bar span { transition: none; }
</style>
