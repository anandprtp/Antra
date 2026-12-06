<script lang="ts">
  // Task 6 (PF1): the Download screen. Task 9 may drop this indirection.
  import Downloads from './Downloads/Downloads.svelte';
  let { onfinished = () => {} }: { onfinished?: () => void } = $props();
</script>

<Downloads {onfinished} />
