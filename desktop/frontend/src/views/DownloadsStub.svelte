<script lang="ts">
  // Placeholder for the Downloads view (Task 6 replaces it in place): the existing Download view meanwhile.
  import Download from './Download.svelte';
  let { onfinished = () => {} }: { onfinished?: () => void } = $props();
</script>

<div class="legacy"><Download {onfinished} /></div>
