<script lang="ts">
  // Placeholder for the command palette (Task 8 replaces it in place). Ctrl/Cmd+K opens it, Esc closes it.
  import Dialog from '../ui/Dialog.svelte';
  let { onclose }: { onclose: () => void } = $props();
  let open = $state(true);
</script>

<Dialog bind:open title="Command palette" {onclose}>The command palette arrives here.</Dialog>
