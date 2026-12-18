<script lang="ts">
  // On/off switch (role="switch"): the whole row is the hit target; Space/Enter toggle (it is a button).
  // On = inversion (the primary control's colours), never the accent.
  // `name` leads the accessible name when the visible label is only the state ("On"/"Off" beside a settings row that already names it);
  // the state stays in the name too, so voice control can say what is shown (WCAG 2.5.3)
  let { checked = $bindable(false), label, name = '', hint = '', disabled = false, onchange }:
    { checked?: boolean; label: string; name?: string; hint?: string; disabled?: boolean; onchange?: (v: boolean) => void } = $props();
  const uid = $props.id();
  let moved = $state(false); // the stretch plays on a flip, never when the page opens
  function flip() { moved = true; checked = !checked; onchange?.(checked); }
</script>

<button class="sw" class:moved type="button" role="switch" aria-checked={checked} aria-label={name ? `${name}, ${label}` : undefined} aria-describedby={hint ? `${uid}-h` : undefined} {disabled} onclick={flip}>
  <span class="text">
    <span class="t-14">{label}</span>
    {#if hint}<span id="{uid}-h" class="t-12 ink-3">{hint}</span>{/if}
  </span>
  <span class="track" aria-hidden="true"><span class="knob"></span></span>
</button>

<style>
  .sw { width: 100%; display: flex; align-items: center; justify-content: space-between; gap: 24px; padding: 6px 8px; margin: 0 -8px; width: calc(100% + 16px); text-align: left; border-radius: 10px; }
  .text { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .track { position: relative; flex: none; width: 36px; height: 20px; border-radius: var(--r-pill); background: var(--control); transition: background-color var(--t-2, 200ms); }
  .knob {
    position: absolute; top: 3px; left: 3px; width: 14px; height: 14px; border-radius: 50%; background: var(--ink);
    transition: transform var(--t-3, 320ms) var(--ease-press, ease), background-color var(--t-2, 200ms);
  }
  /* the knob travels on the press spring and stretches mid-way (scale, separate from the travel's transform) */
  .moved .knob { animation: s-off var(--t-3, 320ms) var(--ease-out, ease); }
  .moved[aria-checked='true'] .knob { animation-name: s-on; }
  @keyframes s-on { 40% { scale: 1.45 .9; } }
  @keyframes s-off { 40% { scale: 1.45 .9; } }
  :global(:root[data-motion='still']) .knob { animation: none !important; transition-duration: 0s; }
  .sw[aria-checked='true'] .track { background: var(--invert-bg); }
  .sw[aria-checked='true'] .knob { transform: translateX(16px); background: var(--invert-ink); }
  .sw:disabled { opacity: .45; cursor: default; }
</style>
