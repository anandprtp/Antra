<script lang="ts">
  // Toast host (mount once): bottom-right, newest at the bottom, one polite live region.
  // Hovering or focusing a toast holds it (its clock stops); it leaves downward and the stack closes up (FLIP).
  import { toasts, dismiss, hold, release } from '../../lib/toast';
  import { fly } from 'svelte/transition';
  import { flip } from 'svelte/animate';
  import { durations } from '../../lib/motion';
  const still = () => document.documentElement.dataset.motion === 'still';
  const cubic = (t: number) => 1 - Math.pow(1 - t, 3);
  import Icon from './Icon.svelte';
</script>

<div class="host" role="region" aria-label="Notifications">
  <ol aria-live="polite" aria-relevant="additions">
    {#each $toasts as t (t.id)}
      <li class="toast t-14" class:err={t.tone === 'error'} animate:flip={{ duration: still() ? 0 : durations.t3, easing: cubic }}
        out:fly={{ y: still() ? 0 : 10, duration: durations.t2, easing: cubic }}
        onpointerenter={() => hold(t.id)} onpointerleave={() => release(t.id)} onfocusin={() => hold(t.id)} onfocusout={() => release(t.id)}>
        <span class="text">{t.text}</span>
        {#if t.action}
          <button class="act" onclick={() => { t.action?.run(); dismiss(t.id); }}>{t.action.label}</button>
        {/if}
        <button class="x icon-btn" aria-label="Dismiss" onclick={() => dismiss(t.id)}><Icon name="x" size={16} /></button>
      </li>
    {/each}
  </ol>
</div>

<style>
  .host { position: fixed; right: 16px; bottom: 16px; z-index: 60; pointer-events: none; }
  ol { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; align-items: flex-end; gap: 8px; }
  .toast {
    pointer-events: auto; display: flex; align-items: center; gap: 4px; max-width: min(440px, calc(100vw - 32px));
    padding: 6px 6px 6px 16px; min-height: 44px; border-radius: 14px; background: var(--raised); color: var(--ink);
    animation: in var(--t-3, 320ms) var(--ease-out, ease);
  }
  .text { flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; padding-right: 8px; }
  .err .text::before { content: ''; display: inline-block; width: 6px; height: 6px; border-radius: 50%; background: var(--negative); margin: 0 10px 2px 0; }
  .act { height: 32px; padding: 0 12px; border-radius: var(--r-pill); font-weight: 600; color: var(--ink); }
  .act:hover { background: var(--control); }
  .x { width: 32px; height: 32px; }
  @keyframes in { from { opacity: 0; transform: translateY(12px); } }
  :global(:root[data-motion='still']) .toast { animation-name: fadein; }
  @keyframes fadein { from { opacity: 0; } }
</style>
