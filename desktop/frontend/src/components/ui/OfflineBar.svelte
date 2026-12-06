<script lang="ts">
  // Offline bar (HANDOFF_ui §7.9): a quiet line at the top of the content while the computer is offline. Never blocks:
  // what is cached keeps working. navigator.onLine can claim online without a network, never the reverse.
  import { onMount } from 'svelte';
  let online = $state(typeof navigator === 'undefined' ? true : navigator.onLine);
  onMount(() => {
    const up = () => (online = true), down = () => (online = false);
    window.addEventListener('online', up);
    window.addEventListener('offline', down);
    return () => { window.removeEventListener('online', up); window.removeEventListener('offline', down); };
  });
</script>

{#if !online}
  <div class="off t-14" role="status">
    <span class="dot" aria-hidden="true"></span>
    <span>You are offline. Antra picks up again by itself when the connection is back.</span>
  </div>
{/if}

<style>
  .off { display: flex; align-items: center; gap: 10px; padding: 10px var(--gutter); background: var(--surface); color: var(--ink-2); border-radius: 14px 14px 0 0; }
  .dot { width: 6px; height: 6px; border-radius: 50%; background: var(--ink-3); flex: none; }
</style>
