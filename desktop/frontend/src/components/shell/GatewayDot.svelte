<script lang="ts">
  // The download service dot in the title strip (C6-R7): Go's GatewayStatus, asked at most every 30 s and only while the
  // window is visible. green under 2 s, amber slow or one miss, red two misses, grey not known yet.
  import { onMount } from 'svelte';
  import { GatewayStatus } from '../../lib/api';
  import { t } from '../../lib/i18n';

  let level = $state<'ok' | 'slow' | 'down' | 'unknown'>('unknown');
  let last = 0;
  async function ask() {
    if (document.visibilityState !== 'visible' || Date.now() - last < 29_000) return; // 29 s so the 30 s timer's drift never skips a tick
    last = Date.now();
    try { level = (await GatewayStatus()).level as typeof level; } catch { /* keep the last answer */ }
  }
  onMount(() => {
    void ask();
    const id = setInterval(ask, 30_000);
    const vis = () => void ask(); // coming back into view asks once (still no more than every 30 s)
    document.addEventListener('visibilitychange', vis);
    return () => { clearInterval(id); document.removeEventListener('visibilitychange', vis); };
  });
  const label = $derived(t('shell.gateway.' + level));
</script>

<span class="gw {level}" role="img" aria-label={label} title={label}></span>

<style>
  .gw { width: 8px; height: 8px; margin: 0 10px; border-radius: 50%; background: var(--ink-3); }
  .ok { background: var(--positive); }
  .slow { background: var(--caution); }
  .down { background: var(--negative); }
</style>
