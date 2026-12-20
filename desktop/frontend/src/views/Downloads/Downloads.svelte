<script lang="ts">
  // Download (C6 Task 6, from Antra-GO's Downloads family): paste links or import a playlist file, preview each release and
  // pick its tracks, then watch the persisted Go queue (C6-R1) develop job by job. Failures stay inline (C6-R3); a job's end
  // plays one sound (store.ts) and opens its summary with orphans and Export. The log panel polls only while open.
  import { onMount, tick, untrack } from 'svelte';
  import { fade } from 'svelte/transition';
  import Icon from '../../components/ui/Icon.svelte';
  import Dialog from '../../components/ui/Dialog.svelte';
  import Group from '../../components/downloads/Group.svelte';
  import ReleasePreview from '../../components/downloads/ReleasePreview.svelte';
  import EpisodePicker from '../../components/podcast/EpisodePicker.svelte';
  import LogPanel from '../../components/downloads/LogPanel.svelte';
  import SummaryDialog from '../../components/downloads/SummaryDialog.svelte';
  import { downloads, unseen } from './store';
  import { banner, finished, linkErrorCopy, artistPaste, createPace, createRates, nextSummary, afterClose, deleteOutcome, queueErrorCopy } from '../../lib/downloads';
  import { pickLibrary, previewLinks, pickPlaylistFile, cancelPreview, onPreviewProgress, downloadSelection, type PreviewResult, type ReleaseView } from '../../lib/account';
  import { stopPreview } from '../../lib/player.svelte';
  import { ShowInFolder, ExportTracklist, DeleteOrphans, DismissOrphans, ClipboardGetText } from '../../lib/api';
  import { toast } from '../../lib/toast';
  import { pendingLink, pendingCmd, paletteShown } from '../../lib/palette';
  import { go } from '../../lib/route';
  import { t } from '../../lib/i18n';

  const { queue } = downloads;

  // ── paste and preview ──
  let text = $state('');
  let box: HTMLTextAreaElement | undefined = $state();

  // v2: a right-click on the link box pastes the clipboard at the caret (a release build has no browser context menu)
  async function pasteHere(e: MouseEvent) {
    if (loading || !box) return;
    e.preventDefault();
    const clip = await ClipboardGetText().catch(() => '');
    if (!clip) return;
    const a = box.selectionStart ?? text.length, b = box.selectionEnd ?? text.length;
    text = text.slice(0, a) + clip + text.slice(b);
    await tick();
    box.focus();
    box.setSelectionRange(a + clip.length, a + clip.length);
  }
  let loading = $state(false);
  let progress = $state({ Done: 0, Total: 0 });
  let releases = $state<ReleaseView[]>([]);
  let junk = $state<string[]>([]);
  let linkErrors = $state<{ Link: string; Message: string }[]>([]);
  let note = $state('');

  onMount(() => {
    downloads.start();
    const offProg = onPreviewProgress((p) => { if (loading) progress = p; });
    // palette hand-overs (C6-R4): a link to preview, or a command that lives here
    const offLink = pendingLink.subscribe((l) => { if (l) { pendingLink.set(null); text = l; preview(); } });
    const offCmd = pendingCmd.subscribe((c) => { if (c) { pendingCmd.set(null); runCmd(c); } });
    return () => { offProg(); offLink(); offCmd(); stopPreview(); };
  });

  function show(r: PreviewResult) {
    stopPreview();
    releases = r.Releases ?? []; junk = r.Junk ?? []; linkErrors = r.Errors ?? [];
    note = r.Cancelled ? t('downloads.paste.cancelled') : '';
    // C7-R15: an artist link opens its discography picker; alone, it goes straight there and says what it did not open
    const p = artistPaste(r);
    if (!p) return;
    if (p.open) {
      const id = p.open;
      if (!p.skipped) text = ''; // anything not opened stays in the box (and in the ignored-lines note) for later
      go('artist', id);
      if (p.skipped) toast(t('downloads.paste.artist_skipped', { count: p.skipped }));
    } else {
      const id = p.offer!;
      toast(t('downloads.paste.artist_found', { count: p.count }), { action: { label: t('downloads.paste.artist_open'), run: () => go('artist', id) } });
    }
  }
  async function load(f: () => Promise<PreviewResult>) {
    note = ''; progress = { Done: 0, Total: 0 }; loading = true;
    try { const r = await f(); if (r.Releases || r.Junk || r.Errors || r.Artists) show(r); } catch { note = t('downloads.paste.failed'); } finally { loading = false; }
  }
  const preview = () => { if (text.trim() && !loading) void load(() => previewLinks(text)); };
  const importFile = () => { if (!loading) void load(pickPlaylistFile); };
  function drop(id: string) { stopPreview(); releases = releases.filter((r) => r.ID !== id); }
  async function chooseFolder(): Promise<boolean> {
    try { return !!(await pickLibrary()); } catch { toast(t('downloads.preview.queue_failed'), { tone: 'error' }); return false; }
  }
  async function enqueue(id: string, rowIds: string[]) {
    try { await downloadSelection(id, rowIds); } catch (e) {
      const c = queueErrorCopy(e); // I4: no music folder -> say so and offer the picker, then add the release
      toast(c.text, { tone: 'error', action: c.folder ? { label: t('downloads.preview.choose_folder'), run: () => void chooseFolder().then((ok) => { if (ok) void enqueue(id, rowIds); }) } : undefined });
      return;
    }
    drop(id);
    toast(t('downloads.preview.queued'));
    if (!releases.length) text = '';
    void downloads.refresh();
  }

  // ── queue ──
  const pace = createPace();
  const rates = createRates();
  let now = $state(Date.now());
  const running = $derived($queue.jobs.find((j) => j.state === 'running'));
  const waiting = $derived($queue.jobs.filter((j) => !finished(j)));
  const left = $derived(waiting.reduce((a, j) => a + Math.max(0, j.counts.total - j.counts.done - j.counts.skipped - j.counts.failed), 0));
  const anyFinished = $derived($queue.jobs.some(finished));
  const b = $derived(banner($queue));
  $effect(() => {
    if (!running || $queue.paused) return;
    now = Date.now();
    const id = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(id);
  });
  let speeds = $state<Record<string, number>>({});
  let paceMs = $state(0);
  $effect(() => {
    const rows = running?.rows ?? [];
    const c = running ? running.counts.done + running.counts.skipped + running.counts.failed : 0;
    untrack(() => {
      const at = Date.now();
      rates.observe(rows, at);
      speeds = Object.fromEntries(rows.filter((r) => r.state === 'running').map((r) => [r.id, rates.rate(r.id)]));
      pace.observe(c, !!running && !$queue.paused, at);
      paceMs = pace.ms;
    });
  });

  let confirming = $state(false);
  let logOpen = $state(false);

  async function folder(rowID: string) { try { await ShowInFolder(rowID); } catch { toast(t('downloads.row.folder_failed'), { tone: 'error' }); } }
  async function exportJob(jobID: string, format: string) {
    let name = '';
    try { name = await ExportTracklist(jobID, format); } catch { toast(t('downloads.summary.export_failed'), { tone: 'error' }); return; }
    if (name) toast(t('downloads.summary.exported', { name: name.split(/[\\/]/).pop() || name }));
  }
  async function deleteOrphans(set: string, total: number) {
    let n = 0, err: unknown = null;
    try { n = await DeleteOrphans(set); } catch (e) { err = e || 'failed'; }
    const o = deleteOutcome(total, n, err);
    toast(o.text, o.error ? { tone: 'error' } : undefined);
  }
  async function dismissOrphans(set: string) { await DismissOrphans(set).catch(() => {}); }

  // ── summary: opens by itself for a job that just ended, or from the job's Summary button ──
  let opened = $state('');
  // a summary that opens by itself waits while the palette is up (it would cover it and take its typing)
  const summaryJob = $derived(!opened && $paletteShown ? null : nextSummary($queue.jobs, opened, $unseen));
  function runCmd(c: 'open-log' | 'export') {
    if (c === 'open-log') { logOpen = true; return; }
    const last = [...$queue.jobs].reverse().find((j) => j.summary); // export lives in the newest summary
    if (last) opened = last.id; else toast(t('downloads.palette_nothing'));
  }
  function closeSummary() {
    const id = summaryJob?.id, wasOpened = !!opened;
    opened = '';
    unseen.update((l) => afterClose(l, id, wasOpened, $queue.jobs));
  }
</script>

<div class="dl">
  <section class="paste" aria-labelledby="paste-h">
    <h2 class="sr-only" id="paste-h">{t('downloads.paste.label')}</h2>
    <div class="field">
      <textarea bind:this={box} bind:value={text} oncontextmenu={pasteHere} rows="3" spellcheck="false" placeholder={t('downloads.paste.placeholder')} aria-label={t('downloads.paste.placeholder')}
        disabled={loading} onkeydown={(e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); preview(); } }}></textarea>
      <div class="pa">
        <span class="t-12 ink-3">{t('downloads.paste.hint')}</span>
        <span class="grow"></span>
        {#if loading}<button class="btn quiet" onclick={() => void cancelPreview()}>{t('downloads.paste.cancel')}</button>{/if}
        <button class="btn quiet" disabled={loading} onclick={importFile}><Icon name="file-import" size={16} />{t('downloads.paste.import')}</button>
        <button class="btn primary" disabled={loading || !text.trim()} onclick={preview}>{loading ? t('downloads.paste.loading') : t('downloads.paste.preview')}</button>
      </div>
    </div>
    {#if loading && progress.Total > 0}<p class="t-14 ink-2 msg num" role="status">{t('downloads.paste.checking', { done: progress.Done, total: progress.Total })}</p>{/if}
    {#if note}<p class="t-14 ink-2 msg" role="status">{note}</p>{/if}
    {#if linkErrors.length}
      <ul class="errs t-14" role="alert">{#each linkErrors as e, i (i)}<li><bdi class="lk">{e.Link}</bdi> <span>{linkErrorCopy(e.Message)}</span></li>{/each}</ul>
    {/if}
    {#if junk.length}
      <details class="junk t-14 ink-2"><summary>{t('downloads.paste.ignored', { count: junk.length })}</summary><ul>{#each junk as j, i (i)}<li><bdi>{j}</bdi></li>{/each}</ul></details>
    {/if}
    {#each releases as r (r.ID)}
      {#if r.Kind === 'podcast'}<EpisodePicker release={r} ondownload={(ids) => enqueue(r.ID, ids)} oncancel={() => drop(r.ID)} />
      {:else}<ReleasePreview release={r} ondownload={(ids) => enqueue(r.ID, ids)} oncancel={() => drop(r.ID)} />{/if}
    {/each}
  </section>

  {#if b}
    <div class="banner" class:warn={b.warn} role={b.warn ? 'alert' : 'status'} transition:fade={{ duration: 200 }}>
      <Icon name={b.reason === 'sign_in' ? 'key' : b.reason === 'daily_limit' ? 'history' : b.reason === 'no_library' ? 'folder' : b.warn ? 'alert-triangle' : 'pause'} size={16} />
      <p class="t-14">{b.text}</p>
      {#if b.reason === 'no_library'}<button class="btn quiet" onclick={() => void chooseFolder()}>{t('downloads.banner.choose_folder')}</button>{/if}
      {#if b.action === 'resume'}<button class="btn" onclick={() => downloads.resume()}>{t('downloads.queue.resume')}</button>{/if}
    </div>
  {/if}

  <section class="queue" aria-labelledby="queue-h">
    <header class="bar">
      <div>
        <h2 class="t-22" id="queue-h">{t('downloads.queue.heading')}</h2>
        <p class="t-14 ink-2 num">{left ? t('downloads.queue.left', { count: left }) : t('downloads.queue.nothing')}</p>
      </div>
      <div class="tools">
        {#if $queue.paused}{#if $queue.reason !== 'unreadable'}<button class="btn quiet" onclick={() => downloads.resume()}><Icon name="play" size={16} />{t('downloads.queue.resume')}</button>{/if}
        {:else if waiting.length}<button class="btn quiet" onclick={() => downloads.pause()}><Icon name="pause" size={16} />{t('downloads.queue.pause')}</button>{/if}
        {#if anyFinished}<button class="btn quiet" onclick={() => downloads.clearFinished()}>{t('downloads.queue.clear')}</button>{/if}
        {#if waiting.length}<button class="btn quiet" onclick={() => (confirming = true)}>{t('downloads.queue.cancel_all')}</button>{/if}
        <button class="btn quiet" onclick={() => (logOpen = true)}><Icon name="lyrics" size={16} />{t('downloads.queue.log')}</button>
      </div>
    </header>
    {#each $queue.jobs as job (job.id)}
      <div class="item" out:fade={{ duration: 200 }}>
        <Group {job} paused={$queue.paused} paceMs={job.state === 'running' ? paceMs : 0} sinceMs={job.state === 'running' ? pace.since(now) : 0}
          speeds={job.state === 'running' ? speeds : {}} oncancel={(id) => downloads.cancel(id)} onretry={(id) => downloads.retry(id)}
          onretryfailed={(id) => downloads.retryFailed(id)} ondismiss={(id) => downloads.dismiss(id)} onshow={(id) => void folder(id)}
          onsummary={(id) => (opened = id)} onexport={(id, f) => void exportJob(id, f)} />
      </div>
    {:else}
      {#if !releases.length}<p class="t-16 ink-2 empty">{t('downloads.queue.empty')}</p>{/if}
    {/each}
  </section>
</div>

<LogPanel bind:open={logOpen} />
<SummaryDialog job={summaryJob} onclose={closeSummary} onexport={(id, f) => void exportJob(id, f)} ondeleteorphans={deleteOrphans} ondismissorphans={dismissOrphans} />

<Dialog bind:open={confirming} title={t('downloads.queue.confirm_title')}>
  {t('downloads.queue.confirm', { count: waiting.length })} {t('downloads.queue.confirm_rest')}
  {#snippet actions()}<button class="btn quiet" data-initial onclick={() => (confirming = false)}>{t('downloads.queue.keep_going')}</button><button class="btn primary" onclick={() => { confirming = false; void downloads.cancelAll(); }}>{t('downloads.queue.cancel_all')}</button>{/snippet}
</Dialog>

<style>
  .dl { max-width: 1080px; padding-top: 8px; }
  .field { border-radius: 14px; background: var(--surface); padding: 10px 10px 8px 14px; }
  .field:focus-within { outline: 2px solid var(--light); outline-offset: 2px; }
  textarea { display: block; width: 100%; resize: vertical; min-height: 64px; background: transparent; border: 0; color: var(--ink); font: inherit; font-size: var(--fs-14); }
  textarea:focus, textarea:focus-visible { outline: none; box-shadow: none; }
  textarea::placeholder { color: var(--ink-3); }
  .pa { display: flex; align-items: center; gap: 6px; margin-top: 6px; }
  .grow { flex: 1; }
  .msg { margin-top: 10px; }
  .paste > :global(.ep) { margin-top: 16px; }
  .errs { margin: 10px 0 0; padding-left: 18px; color: var(--negative); }
  .errs li { overflow-wrap: anywhere; }
  .lk { color: var(--ink-2); }
  .junk { margin-top: 10px; overflow-wrap: anywhere; }
  .banner { display: flex; align-items: center; gap: 12px; margin-top: 20px; padding: 10px 10px 10px 16px; border-radius: 14px; background: var(--surface); color: var(--ink-2); }
  .banner p { flex: 1; color: var(--ink); }
  .banner.warn :global(.icon) { color: var(--negative); }
  .banner .btn { height: 32px; }
  .queue { margin-top: 40px; }
  .bar { display: flex; align-items: end; justify-content: space-between; gap: 16px; padding-bottom: 4px; flex-wrap: wrap; }
  .tools { display: flex; gap: 2px; flex-wrap: wrap; margin-right: -10px; }
  .item + .item { border-top: 1px solid var(--rule); }
  .empty { margin-top: 24px; }
</style>
