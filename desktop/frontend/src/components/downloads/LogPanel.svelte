<script lang="ts">
  // The app's log, live (copied from Antra-GO's LogPanel): polls LogTail every second, only while open. Go redacts every
  // line before it is kept (C6-R11), so nothing here can show a key or token. Save writes the ring through a save dialog.
  import Dialog from '../ui/Dialog.svelte';
  import { LogTail, LogSave } from '../../lib/api';
  import { parseTail, mergeLines, saveText, LOG_POLL_MS } from '../../lib/applog';
  import { toast } from '../../lib/toast';
  import { t } from '../../lib/i18n';

  let { open = $bindable(false) }: { open?: boolean } = $props();
  let lines = $state<string[]>([]);
  let box = $state<HTMLElement>();
  let saving = $state(false);

  $effect(() => {
    if (!open) return;
    let next = 0, live = true, timer = 0;
    lines = [];
    async function tick() {
      const r = parseTail(await LogTail(next).catch(() => null));
      if (!live) return;
      if (r) {
        const stick = !box || box.scrollHeight - box.scrollTop - box.clientHeight < 24; // follow the end unless scrolled up
        lines = mergeLines(lines, r.lines);
        next = r.next;
        if (stick && r.lines.length) requestAnimationFrame(() => { if (box) box.scrollTop = box.scrollHeight; });
      }
      if (live) timer = window.setTimeout(tick, LOG_POLL_MS);
    }
    void tick();
    return () => { live = false; clearTimeout(timer); };
  });

  async function save() {
    saving = true;
    const text = saveText(await LogSave().catch(() => ''));
    saving = false;
    if (text) toast(text);
  }
</script>

<Dialog bind:open title={t('downloads.log.title')} wide>
  <p class="t-14 ink-2 note">{t('downloads.log.note')}</p>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (a scrolling box takes focus so arrow keys can scroll it) -->
  <div class="log t-12" bind:this={box} role="log" aria-live="polite" tabindex="0">
    {#each lines as l, i (i)}<div class="line">{l}</div>{:else}<p class="ink-2">{t('downloads.log.empty')}</p>{/each}
  </div>
  {#snippet actions()}
    <button class="btn quiet" onclick={() => (open = false)}>{t('downloads.log.close')}</button>
    <button class="btn primary" disabled={saving} onclick={() => void save()}>{t('downloads.log.save')}</button>
  {/snippet}
</Dialog>

<style>
  .note { margin: 0 0 12px; }
  .log { height: min(56vh, 520px); overflow-y: auto; padding: 10px 12px; border-radius: 10px; background: var(--hover);
    color: var(--ink); font-variant-numeric: tabular-nums; line-height: 20px; }
  .line { white-space: pre-wrap; overflow-wrap: anywhere; }
  .log p { margin: 0; }
</style>
