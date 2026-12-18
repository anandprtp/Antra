<script lang="ts">
  // The run summary at the end of a job (new, in Antra-GO's Dialog): counts, the daily limit and its reset, signed out,
  // Go's release notes, playlist files no longer in the playlist (Delete or Keep through the job's opaque orphan set; the
  // webview never holds their paths), files already removed, and an Export tracklist menu.
  import Dialog from '../ui/Dialog.svelte';
  import Icon from '../ui/Icon.svelte';
  import Kebab, { type MenuItem } from '../ui/Kebab.svelte';
  import { summaryLines, sourcesLine, EXPORT_FORMATS, type Job } from '../../lib/downloads';
  import { t } from '../../lib/i18n';

  let { job, onclose, onexport, ondeleteorphans, ondismissorphans }: {
    job: Job | null; onclose: () => void; onexport: (id: string, format: string) => void;
    ondeleteorphans: (set: string, total: number) => Promise<void> | void; ondismissorphans: (set: string) => Promise<void> | void;
  } = $props();
  let open = $state(false);
  let anchor = $state<HTMLElement | null>(null);
  // orphan sets already answered (Delete or Keep): keyed by set id, so a poll that hands over a new job object never re-offers them
  let handled = $state<string[]>([]);
  let deleted = $state<string[]>([]); // deleted sets drop their "not deleted" list (the toast says what happened)
  const pending = $derived(job?.orphan_set && !handled.includes(job.orphan_set) ? job.orphan_set : '');
  $effect(() => { open = !!job; });
  const s = $derived(summaryLines(job?.summary ?? null));
  const src = $derived(sourcesLine(job?.sources));
  const title = $derived(job ? t(job.state === 'stopped' ? 'downloads.summary.title_stopped' : 'downloads.summary.title', { name: job.name }) : '');
  const exportItems = (): MenuItem[] => EXPORT_FORMATS.map((f) => ({ label: t(`downloads.export.${f}`), run: () => job && onexport(job.id, f) }));
  async function orphans(del: boolean) {
    const set = pending;
    if (!set) return;
    handled = [...handled, set];
    if (del) deleted = [...deleted, set];
    await (del ? ondeleteorphans(set, job?.summary?.Orphans?.length ?? 0) : ondismissorphans(set));
  }
  // closing without choosing keeps the files and lets Go forget the set
  function close() { if (pending) void orphans(false); onclose(); }
</script>

<Dialog bind:open {title} wide onclose={close}>
  <dl class="counts num">
    <div><dt class="t-12 ink-3">{t('downloads.summary.saved')}</dt><dd class="t-22">{s.counts.saved}</dd></div>
    <div><dt class="t-12 ink-3">{t('downloads.summary.skipped')}</dt><dd class="t-22">{s.counts.skipped}</dd></div>
    <div class:bad={s.counts.failed > 0}><dt class="t-12 ink-3">{t('downloads.summary.failed')}</dt><dd class="t-22">{s.counts.failed}</dd></div>
  </dl>
  {#if src}<p class="t-14 line num">{t('downloads.summary.sources', { list: src })}</p>{/if}
  {#each s.lines as l (l)}<p class="t-14 line">{l}</p>{/each}
  {#if s.notes.length}
    <h3 class="t-14 sub">{t('downloads.summary.notes')}</h3>
    <ul class="t-14 list">{#each s.notes as n, i (i)}<li><bdi>{n}</bdi></li>{/each}</ul>
  {/if}
  {#if s.orphans.length && !(job?.orphan_set && deleted.includes(job.orphan_set))}
    <h3 class="t-14 sub">{t('downloads.summary.orphans')}</h3>
    <ul class="t-14 list">{#each s.orphans as n, i (i)}<li><bdi>{n}</bdi></li>{/each}</ul>
    {#if pending}
      <div class="row">
        <button class="btn quiet" onclick={() => void orphans(false)}>{t('downloads.summary.dismiss')}</button>
        <button class="btn" onclick={() => void orphans(true)}><Icon name="trash" size={16} />{t('downloads.summary.delete')}</button>
      </div>
    {/if}
  {/if}
  {#if s.pruned.length}
    <h3 class="t-14 sub">{t('downloads.summary.pruned')}</h3>
    <ul class="t-14 list">{#each s.pruned as n, i (i)}<li><bdi>{n}</bdi></li>{/each}</ul>
  {/if}
  {#snippet actions()}
    <button class="btn quiet" aria-haspopup="menu" aria-expanded={!!anchor} onclick={(e) => (anchor = anchor ? null : (e.currentTarget as HTMLElement))}>{t('downloads.summary.export')}<Icon name="chevron-down" size={16} /></button>
    {#if anchor}<Kebab items={exportItems()} {anchor} align="start" label={t('downloads.summary.export')} onclose={() => (anchor = null)} />{/if}
    <button class="btn primary" data-initial onclick={() => (open = false)}>{t('downloads.summary.close')}</button>
  {/snippet}
</Dialog>

<style>
  .counts { display: grid; grid-template-columns: repeat(3, 1fr); gap: 12px; margin: 0 0 12px; }
  .counts div { padding: 10px 12px; border-radius: 10px; background: var(--hover); }
  dd { margin: 4px 0 0; color: var(--ink); font-weight: 600; }
  .bad dd { color: var(--negative); }
  .line { margin: 6px 0; color: var(--ink); }
  .sub { margin: 14px 0 4px; color: var(--ink); font-weight: 600; }
  .list { margin: 0; padding-left: 18px; max-height: 160px; overflow: auto; overflow-wrap: anywhere; }
  .row { display: flex; gap: 6px; justify-content: flex-end; margin-top: 8px; }
</style>
