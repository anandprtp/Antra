<script lang="ts">
  // One finished download: its cover, title and time, what was saved / skipped / failed, the services that served it,
  // the first error, an Auto-sync mark when the schedule started it, and Open again (Preview, never a blind download).
  import Icon from '../ui/Icon.svelte';
  import Cover from '../cover/Cover.svelte';
  import { countParts, sourceLine, errorLine, originBadge, titleOf, timeOf, type Entry } from '../../lib/history';
  import { t } from '../../lib/i18n';

  let { e, onrequeue }: { e: Entry; onrequeue: () => void } = $props();
  const parts = $derived(countParts(e));
  const src = $derived(sourceLine(e));
  const err = $derived(errorLine(e));
  const badge = $derived(originBadge(e));
  const title = $derived(titleOf(e));
  const art = $derived(/^https:\/\//i.test(e.artwork_url || '') ? e.artwork_url! : '');
</script>

<article class="entry" aria-label={title}>
  <span class="art"><Cover src={art} size={52} radius="var(--r-cover-s)" />{#if !art}<span class="glyph" aria-hidden="true"><Icon name="music" size={20} /></span>{/if}</span>
  <div class="body">
    <p class="head"><bdi class="tt t-14" title={title}>{title}</bdi>{#if badge}<span class="pill t-12">{badge}</span>{/if}</p>
    <p class="meta t-12 num">
      {#if timeOf(e.date)}<time datetime={e.date}>{timeOf(e.date)}</time><span class="dot" aria-hidden="true">·</span>{/if}
      {#each parts as p, i (i)}{#if i}<span class="dot" aria-hidden="true">·</span>{/if}<span class:bad={p.bad}>{p.text}</span>{/each}
    </p>
    {#if src}<p class="src t-12 num">{src}</p>{/if}
    {#if err}<p class="err t-12"><Icon name="alert-circle" size={14} /><bdi title={e.error}>{err}</bdi></p>{/if}
  </div>
  {#if e.url}<button class="btn quiet again" onclick={onrequeue} aria-label={t('history.requeue_label', { title })}><Icon name="retry" size={16} />{t('history.requeue')}</button>{/if}
</article>

<style>
  .entry { display: grid; grid-template-columns: 52px minmax(0, 1fr) auto; gap: 16px; align-items: center; padding: 12px 12px; border-radius: 12px; }
  .entry:hover, .entry:focus-within { background: var(--surface); }
  .art { position: relative; display: block; }
  .glyph { position: absolute; inset: 0; display: grid; place-items: center; color: var(--ink-3); pointer-events: none; }
  .body { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
  .head { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .tt { font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  .pill { flex: none; padding: 1px 8px; border-radius: var(--r-pill); background: var(--raised); color: var(--ink-2); }
  .meta { color: var(--ink-2); display: flex; flex-wrap: wrap; column-gap: 6px; }
  .dot { color: var(--ink-3); }
  .bad { color: var(--negative); }
  .src { color: var(--ink-3); }
  .err { display: flex; align-items: center; gap: 6px; color: var(--ink-2); min-width: 0; }
  .err :global(.icon) { color: var(--negative); flex: none; }
  .err bdi { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
</style>
