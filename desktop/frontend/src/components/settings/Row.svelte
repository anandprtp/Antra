<script lang="ts">
  // One setting: label + one line of help on the left, its controls on a --surface panel on the right (radius 20,
  // no border). `saved` (a counter the view bumps after each successful save) shows a quiet "Saved" stamp for 2 s.
  import type { Snippet } from 'svelte';
  import Icon from '../ui/Icon.svelte';

  let { label, help = "", saved = 0, children }: { label: string; help?: string; saved?: number; children: Snippet } = $props();
  const id = $props.id();
  let stamp = $state(false);
  $effect(() => {
    if (!saved) return;
    stamp = true;
    const t = setTimeout(() => (stamp = false), 2000);
    return () => clearTimeout(t);
  });
</script>

<section class="row" aria-labelledby={id}>
  <div class="side">
    <h3 {id} class="t-14">{label}</h3>
    {#if help}<p class="t-12 ink-3">{help}</p>{/if}
    <p class="stamp t-12" class:on={stamp} aria-live="polite">{#if stamp}<Icon name="check" size={14} /> Saved{/if}</p>
  </div>
  <div class="panel">{@render children()}</div>
</section>

<style>
  .row { display: grid; grid-template-columns: minmax(180px, 260px) minmax(0, 1fr); gap: 16px 40px; align-items: start; }
  .side { display: flex; flex-direction: column; gap: 4px; padding-top: 18px; }
  h3 { font-weight: 500; }
  .side p { max-width: 34ch; }
  .stamp { min-height: 16px; display: flex; align-items: center; gap: 4px; color: var(--ink-3); opacity: 0; transition: opacity var(--t-2, 200ms); }
  .stamp.on { opacity: 1; }
  .panel { background: var(--surface); border-radius: 20px; padding: 18px 20px; display: flex; flex-direction: column; gap: 14px; min-width: 0; }
  @container (max-width: 720px) {
    .row { grid-template-columns: minmax(0, 1fr); gap: 10px; }
    .side { padding-top: 0; }
    .side p { max-width: none; }
    .stamp { display: none; }
    .stamp.on { display: flex; }
  }
</style>
