<script lang="ts">
  // PF1: this file now only renders the real palette (Task 9 may drop the indirection).
  import Palette from './Palette.svelte';
  let { onclose, onsignout }: { onclose: () => void; onsignout?: () => void } = $props();
</script>

<Palette {onclose} {onsignout} />
