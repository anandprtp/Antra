<script lang="ts">
  // The playing song's lyrics, read from its own file (LocalLyrics). Synced lines follow the time and a click seeks there;
  // plain lyrics show as text; untrusted text stays text.
  import { lyricIndex, type Lyrics } from '../../lib/local';
  import { t } from '../../lib/i18n';

  let { lyrics, status, ms, onseek }: { lyrics: Lyrics | null; status: 'loading' | 'ok' | 'error' | 'none'; ms: number; onseek: (sec: number) => void } = $props();

  const lines = $derived(lyrics?.synced ?? []);
  const at = $derived(lyricIndex(lines, ms));
  let box = $state<HTMLElement>();
  $effect(() => {
    const i = at, el = box;
    if (!el || i < 0) return;
    const li = el.querySelector<HTMLElement>(`[data-i="${i}"]`);
    if (!li) return;
    const still = matchMedia('(prefers-reduced-motion: reduce)').matches || document.documentElement.dataset.motion === 'still';
    el.scrollTo({ top: li.offsetTop - el.clientHeight / 2 + li.clientHeight / 2, behavior: still ? 'auto' : 'smooth' });
  });
</script>

<section class="lyr scroll" bind:this={box} aria-label={t('local.lyrics')} tabindex="-1">
  {#if status === 'loading'}
    <div class="skel" aria-hidden="true">{#each [62, 48, 70, 40, 55] as w, i (i)}<span style:width="{w}%"></span>{/each}</div>
  {:else if status === 'error'}
    <p class="t-14 ink-2 note" role="alert">{t('local.lyrics_error')}</p>
  {:else if lines.length}
    <ol>
      {#each lines as l, i (i)}
        <li data-i={i}><button class="line" class:on={i === at} class:past={i < at} aria-current={i === at ? 'true' : undefined} onclick={() => onseek(l.ms / 1000)}>{l.text || '♪'}</button></li>
      {/each}
    </ol>
  {:else if lyrics?.plain}
    <p class="plain t-16">{lyrics.plain}</p>
  {:else}
    <p class="t-14 ink-2 note">{t('local.no_lyrics')}</p>
  {/if}
</section>

<style>
  .lyr { position: relative; max-height: min(38vh, 340px); overflow-y: auto; padding: 18px 20px; overscroll-behavior: contain; }
  ol { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
  .line {
    display: block; width: 100%; text-align: left; padding: 6px 10px; border-radius: 10px; font-size: var(--fs-16); line-height: 1.5; font-weight: 600;
    color: var(--ink-3); transition: color var(--t-2, 200ms) var(--ease-out, ease);
  }
  .line.past { color: var(--ink-2); }
  .line.on { color: var(--ink); }
  .line:hover { background: var(--hover); color: var(--ink); }
  .line:focus-visible { outline: 2px solid var(--light); outline-offset: -2px; }
  :global(:root[data-motion='still']) .line { transition: none; }
  .plain { white-space: pre-wrap; line-height: 1.6; color: var(--ink); max-width: 60ch; }
  .note { padding: 4px 10px; }
  .skel { display: flex; flex-direction: column; gap: 14px; padding: 8px 10px; }
  .skel span { height: 16px; border-radius: 8px; background: var(--raised); }
</style>
