<script lang="ts">
  // PF1: the lazy settings chunk renders the real view (Task 9 may drop this indirection); the area is the route id.
  import Settings from './Settings/Settings.svelte';
  let { area = undefined, onsignout = () => {} }: { area?: string; onsignout?: () => void } = $props();
</script>

<Settings {area} {onsignout} />
