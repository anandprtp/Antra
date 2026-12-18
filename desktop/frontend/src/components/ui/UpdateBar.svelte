<script lang="ts">
  // Update bar (docs/UPDATES.md): a quiet line at the top of the content, like the offline bar. Never blocks;
  // Not now hides it for that version (Settings > About still shows it).
  import { t } from '../../lib/i18n';
  import { OpenExternal } from '../../lib/api';
  import { update, dismissed, banner, dismiss, installUpdate, restartToUpdate, type UpdateAction } from '../../lib/update';
  import { downloads } from '../../views/Downloads/store';
  import { finished } from '../../lib/downloads';

  const { queue } = downloads;
  const busy = $derived($queue.jobs.some((j) => !finished(j)));
  const b = $derived(banner($update, $dismissed, busy));
  const vars = $derived({ version: $update?.latest ?? '', pct: b?.progress ?? 0 });

  function act(a: UpdateAction) {
    const i = $update;
    if (!i) return;
    if (a === 'notes' || a === 'download') void OpenExternal(i.notesUrl).catch(() => {});
    else if (a === 'update' || a === 'retry') void installUpdate();
    else if (a === 'restart') void restartToUpdate();
    else if (a === 'dismiss') dismiss(i.latest);
  }
</script>

{#if b}
  <div class="upd t-14" class:error={b.tone === 'error'} role="status">
    <span class="dot" aria-hidden="true"></span>
    <span class="msg">{t(b.text, vars)}{#if b.detail}{' '}<span class="ink-2">{t(b.detail, vars)}</span>{/if}</span>
    {#if b.progress !== undefined}
      <progress class="bar" max="100" value={b.progress} aria-label={t('update.progress')}></progress>
    {/if}
    {#each b.actions as a (a)}
      <button type="button" class="btn t-14" class:quiet={a === 'dismiss' || a === 'notes'} onclick={() => act(a)}>{t('update.' + a)}</button>
    {/each}
  </div>
{/if}

<style>
  .upd { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; padding: 10px var(--gutter); background: var(--surface); color: var(--ink); border-radius: 14px 14px 0 0; }
  .msg { flex: 1; min-width: 12em; }
  .dot { width: 6px; height: 6px; border-radius: 50%; background: var(--ink-3); flex: none; }
  .error .dot { background: var(--negative); }
  .bar { width: 120px; height: 6px; accent-color: var(--ink); }
  .quiet { background: transparent; }
</style>
