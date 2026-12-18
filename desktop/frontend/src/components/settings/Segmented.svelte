<script lang="ts">
  // A small choice of 2-4 (radiogroup): one Tab stop, arrows move and choose (roving tabindex). Chosen = inversion.
  let { value, options, label, onchange }:
    { value: string; options: { id: string; label: string; dot?: { state: string; tip: string } | null }[]; label: string; onchange: (id: string) => void } = $props();
  let el = $state<HTMLDivElement>();
  // the chosen pill slides between options: one layer under the labels, moved by clip-path (never layout)
  function measure() {
    const b = el?.querySelector<HTMLElement>('[aria-checked="true"]');
    if (b && el) { el.style.setProperty('--x', b.offsetLeft + 'px'); el.style.setProperty('--w', b.offsetWidth + 'px'); }
    else el?.style.setProperty('--w', '0px'); // nothing chosen here (Theme while a colour theme is on): no pill
  }
  $effect(() => { void value; void options.length; measure(); });
  // an option added later (Apple once its health answers: six options get the dense padding) or the font arriving
  // changes the buttons' widths without a new value: measure again whenever the group resizes
  $effect(() => {
    if (!el || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  });
  function key(e: KeyboardEvent, i: number) {
    const d = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0;
    if (!d) return;
    e.preventDefault();
    const n = (i + d + options.length) % options.length;
    onchange(options[n].id);
    el?.querySelectorAll<HTMLElement>('[role=radio]')[n]?.focus();
  }
</script>

<div bind:this={el} class="seg" class:dense={options.length > 5} role="radiogroup" aria-label={label}>
  {#each options as o, i (o.id)}
    <button type="button" role="radio" class="t-14" aria-checked={value === o.id} tabindex={value === o.id || (i === 0 && !options.some((x) => x.id === value)) ? 0 : -1}
      onclick={() => onchange(o.id)} onkeydown={(e) => key(e, i)}>{o.label}{#if o.dot}<span class="hdot" data-h={o.dot.state} data-tip={o.dot.tip} role="img" aria-label={o.dot.tip}></span>{/if}</button>
  {/each}
</div>

<style>
  .seg { position: relative; isolation: isolate; display: inline-flex; padding: 3px; gap: 2px; border-radius: var(--r-pill); background: var(--raised); align-self: flex-start; max-width: 100%; }
  .dense button { padding: 0 6px; } /* six choices (Play from with Apple) still fit a 960 px window */
  button { height: 30px; padding: 0 14px; border-radius: var(--r-pill); color: var(--ink-2); font-weight: 500; white-space: nowrap; transition: color var(--t-1, 120ms), background-color var(--t-2, 200ms); }
  button:hover { color: var(--ink); }
  button[aria-checked='true'] { color: var(--invert-ink); }
  .seg::before {
    content: ''; position: absolute; inset: 0; z-index: -1; border-radius: var(--r-pill); background: var(--invert-bg);
    clip-path: inset(3px calc(100% - var(--x, 3px) - var(--w, 0px)) 3px var(--x, 3px) round 999px);
    transition: clip-path var(--t-3, 320ms) var(--ease-out, ease);
  }
</style>
