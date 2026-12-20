<script lang="ts">
  // The title strip's notification bell (lib/notify): a dot while something arrived since the panel was last opened;
  // the panel lists new releases and finished downloads, each opening its screen. Esc or a press outside closes it.
  import Icon from '../ui/Icon.svelte';
  import { notes, seenAt, unread, markSeen, clearNotes, type Note } from '../../lib/notify';
  import { go } from '../../lib/route';
  import { t } from '../../lib/i18n';

  const uid = $props.id();
  let open = $state(false);
  let btn = $state<HTMLButtonElement>();
  let panel = $state<HTMLDivElement>();
  const fresh = $derived(unread($notes, $seenAt));
  const label = $derived(fresh ? t('shell.bell.label_new', { count: fresh }) : t('shell.bell.label'));

  function toggle() { open = !open; if (open) markSeen(); }
  function hide(focus = true) { open = false; if (focus) btn?.focus(); }
  function pick(n: Note) { hide(false); if (n.go) go(n.go); }
  const when = (ms: number) => new Date(ms).toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
  $effect(() => {
    if (!open) return;
    const away = (e: PointerEvent) => { if (!btn?.contains(e.target as Node) && !panel?.contains(e.target as Node)) hide(false); };
    window.addEventListener('pointerdown', away, true);
    return () => window.removeEventListener('pointerdown', away, true);
  });
</script>

<div class="bell">
  <button bind:this={btn} class="icon-btn sm" type="button" aria-label={label} title={label} aria-expanded={open} aria-controls="{uid}-p"
    onclick={toggle}>
    <Icon name="bell" size={16} />
    {#if fresh}<span class="dot" aria-hidden="true"></span>{/if}
  </button>
  {#if open}
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <div bind:this={panel} id="{uid}-p" class="pop" role="dialog" aria-label={t('shell.bell.title')} tabindex="-1"
      onkeydown={(e) => { if (e.key === 'Escape') { e.preventDefault(); hide(); } }}>
      <div class="head">
        <span class="t-14 strong">{t('shell.bell.title')}</span>
        {#if $notes.length}<button type="button" class="clear t-12" onclick={() => clearNotes()}>{t('shell.bell.clear')}</button>{/if}
      </div>
      {#if $notes.length}
        <ul>
          {#each $notes as n (n.id)}
            <li><button type="button" onclick={() => pick(n)}>
              <Icon name={n.key === 'shell.bell.update' ? 'download' : 'check'} size={16} />
              <span class="txt"><span class="t-14">{t(n.key, n.vars)}</span><span class="t-12 ink-3">{when(n.at)}</span></span>
            </button></li>
          {/each}
        </ul>
      {:else}<p class="t-14 ink-3 empty">{t('shell.bell.empty')}</p>{/if}
    </div>
  {/if}
</div>

<style>
  .bell { position: relative; display: flex; }
  .icon-btn.sm { width: 28px; height: 28px; position: relative; }
  .bell > button :global(.icon) { color: var(--ink-3); }
  .bell > button:hover :global(.icon) { color: var(--ink); }
  .dot { position: absolute; top: 5px; right: 5px; width: 7px; height: 7px; border-radius: 50%; background: var(--light); box-shadow: 0 0 0 2px var(--ground); }
  .pop {
    position: absolute; z-index: 40; top: calc(100% + 6px); right: 0; width: 340px; max-height: 420px; overflow: auto;
    padding: 6px; border-radius: 14px; background: var(--raised);
    animation: pop var(--t-2, 200ms) var(--ease-out, ease); transform-origin: top right;
  }
  .head { display: flex; align-items: center; justify-content: space-between; padding: 6px 8px 8px; }
  .strong { font-weight: 600; }
  .clear { color: var(--ink-3); padding: 2px 6px; border-radius: 6px; }
  .clear:hover { color: var(--ink); background: var(--control); }
  ul { list-style: none; margin: 0; padding: 0; }
  li button { width: 100%; display: flex; align-items: flex-start; gap: 10px; padding: 8px; border-radius: 8px; text-align: left; color: var(--ink); }
  li button :global(.icon) { color: var(--ink-3); margin-top: 2px; }
  li button:hover, li button:focus-visible { background: var(--control); outline: none; }
  .txt { display: flex; flex-direction: column; gap: 2px; min-width: 0; overflow-wrap: anywhere; }
  .empty { padding: 4px 8px 10px; margin: 0; }
  @keyframes pop { from { opacity: 0; transform: scale(.97); } }
  :global(:root[data-motion='still']) .pop { animation: none; }
</style>
