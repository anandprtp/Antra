<script module lang="ts">
  export interface MenuItem { id: string; label: string; hint?: string; checked?: boolean }
</script>

<script lang="ts">
  // Menu button (WAI-ARIA menu pattern). The trigger shows `label`; items are menuitemradio when one is `checked`
  // (a choice, like a select) or plain menuitem (actions). Keys: Enter/Space/ArrowDown open on the checked item,
  // Up/Down/Home/End move, Enter/Space pick, Esc/Tab close; focus returns to the trigger. Click outside closes.
  import Icon from './Icon.svelte';
  let { label, ariaLabel, items, onselect, align = 'start' }:
    { label: string; ariaLabel?: string; items: MenuItem[]; onselect: (id: string) => void; align?: 'start' | 'end' } = $props();
  const uid = $props.id();
  let open = $state(false);
  let btn = $state<HTMLButtonElement>();
  let list = $state<HTMLUListElement>();
  const radio = $derived(items.some((i) => i.checked !== undefined));

  const itemsEl = () => [...(list?.querySelectorAll<HTMLElement>('[role^="menuitem"]') ?? [])];
  function show(at: 'checked' | 'first' | 'last' = 'checked') {
    open = true;
    queueMicrotask(() => {
      const els = itemsEl();
      const i = at === 'last' ? els.length - 1 : at === 'first' ? 0 : Math.max(0, items.findIndex((x) => x.checked));
      els[i]?.focus();
    });
  }
  function hide(focus = true) { open = false; if (focus) btn?.focus(); }
  function pick(id: string) { hide(); onselect(id); }
  function onkey(e: KeyboardEvent) {
    const els = itemsEl(), i = els.indexOf(document.activeElement as HTMLElement);
    const to = (n: number) => { e.preventDefault(); els[(n + els.length) % els.length]?.focus(); };
    if (e.key === 'ArrowDown') to(i + 1);
    else if (e.key === 'ArrowUp') to(i - 1);
    else if (e.key === 'Home') to(0);
    else if (e.key === 'End') to(els.length - 1);
    else if (e.key === 'Escape') { e.preventDefault(); hide(); }
    else if (e.key === 'Tab') hide(false);
  }
  $effect(() => {
    if (!open) return;
    const away = (e: PointerEvent) => { if (!btn?.contains(e.target as Node) && !list?.contains(e.target as Node)) hide(false); };
    window.addEventListener('pointerdown', away, true);
    return () => window.removeEventListener('pointerdown', away, true);
  });
</script>

<div class="menu">
  <button bind:this={btn} class="trigger t-14" type="button" aria-haspopup="menu" aria-expanded={open} aria-controls="{uid}-m"
    aria-label={ariaLabel ? `${ariaLabel}: ${label}` : undefined}
    onclick={() => (open ? hide() : show())}
    onkeydown={(e) => { if (e.key === 'ArrowDown') { e.preventDefault(); show(); } else if (e.key === 'ArrowUp') { e.preventDefault(); show('last'); } }}>
    <span class="cur">{label}</span><Icon name="chevron-down" size={16} />
  </button>
  {#if open}
    <ul bind:this={list} id="{uid}-m" class="pop" class:end={align === 'end'} role="menu" aria-label={ariaLabel} tabindex="-1" onkeydown={onkey}>
      {#each items as it (it.id)}
        <li role="none">
          <button type="button" role={radio ? 'menuitemradio' : 'menuitem'} aria-checked={radio ? !!it.checked : undefined} tabindex="-1" onclick={() => pick(it.id)}>
            <span class="tick" aria-hidden="true">{#if it.checked}<Icon name="check" size={16} />{/if}</span>
            <span class="txt"><span class="t-14">{it.label}</span>{#if it.hint}<span class="t-12 ink-3">{it.hint}</span>{/if}</span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .menu { position: relative; display: inline-block; }
  .trigger {
    display: inline-flex; align-items: center; gap: 8px; height: 36px; padding: 0 10px 0 14px; border-radius: var(--r-input);
    background: var(--raised); color: var(--ink);
  }
  .trigger :global(.icon) { color: var(--ink-3); }
  .pop {
    position: absolute; z-index: 30; top: calc(100% + 6px); left: 0; min-width: 100%; width: max-content; max-width: 360px;
    list-style: none; margin: 0; padding: 6px; border-radius: 14px; background: var(--raised);
    animation: pop var(--t-2, 200ms) var(--ease-out, ease); transform-origin: top left;
  }
  .pop.end { left: auto; right: 0; transform-origin: top right; }
  .pop button { width: 100%; display: flex; align-items: flex-start; gap: 8px; padding: 8px 12px 8px 6px; border-radius: 8px; text-align: left; }
  .pop button:hover, .pop button:focus-visible { background: var(--control); outline: none; }
  .tick { width: 16px; height: 20px; display: grid; place-items: center; flex: none; }
  .txt { display: flex; flex-direction: column; gap: 2px; }
  @keyframes pop { from { opacity: 0; transform: scale(.97); } }
  :global(:root[data-motion='still']) .pop { animation: none; }
</style>
